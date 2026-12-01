package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"owncore.ping/internal/store"
)

func (s *Server) handleAdminListBackups(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	backups, totalSizeBytes, err := s.store.ListLocalBackups(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取本地备份列表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backups":        backups,
		"totalSizeBytes": totalSizeBytes,
		"backupDir":      s.store.BackupDir(),
	})
}

func (s *Server) handleAdminCreateBackup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Scope string `json:"scope"`
		Note  string `json:"note"`
	}
	if r.Body != nil {
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "请求参数格式错误")
			return
		}
	}

	scope, err := store.NormalizeBackupScope(req.Scope)
	if err != nil {
		writeError(w, http.StatusBadRequest, "scope 参数必须为 full 或 config")
		return
	}

	rec, err := s.store.CreateLocalBackup(ctx, store.CreateBackupOptions{
		Scope:      scope,
		Note:       req.Note,
		AppVersion: s.version,
	})
	if err != nil {
		if errors.Is(err, store.ErrBackupDirUnset) {
			writeError(w, http.StatusBadRequest, "当前内存数据库模式不支持服务器本地快照，请使用导出下载")
			return
		}
		writeError(w, http.StatusInternalServerError, "创建本地备份快照失败: "+err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":     true,
		"backup": rec,
	})
}

func (s *Server) handleAdminExportBackup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scopeParam := r.URL.Query().Get("scope")
	scope, err := store.NormalizeBackupScope(scopeParam)
	if err != nil {
		writeError(w, http.StatusBadRequest, "scope 参数必须为 full 或 config")
		return
	}

	tmpDir, err := os.MkdirTemp("", "owncore-http-export-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建临时导出目录失败")
		return
	}
	defer os.RemoveAll(tmpDir)

	tmpFilePath := filepath.Join(tmpDir, "export.db.gz")
	tmpFile, err := os.Create(tmpFilePath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建临时导出文件失败")
		return
	}

	rec, err := s.store.ExportBackupToWriter(ctx, tmpFile, store.CreateBackupOptions{
		Scope:      scope,
		Note:       r.URL.Query().Get("note"),
		AppVersion: s.version,
	})
	_ = tmpFile.Close()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "导出数据备份失败: "+err.Error())
		return
	}

	f, err := os.Open(tmpFilePath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取导出备份文件失败")
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, rec.Filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Backup-Scope", rec.Scope)
	w.Header().Set("X-Backup-SHA256", rec.SHA256)
	if rec.SizeBytes > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(rec.SizeBytes, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

func (s *Server) handleAdminDownloadBackup(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	fullPath, err := s.store.LocalBackupPath(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "未找到对应的本地备份文件")
		return
	}

	filename := filepath.Base(fullPath)
	contentType := "application/octet-stream"
	if strings.HasSuffix(strings.ToLower(filename), ".gz") {
		contentType = "application/gzip"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, fullPath)
}

func (s *Server) handleAdminDeleteBackup(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.store.DeleteLocalBackup(id); err != nil {
		if errors.Is(err, store.ErrBackupNotFound) {
			writeError(w, http.StatusNotFound, "未找到对应的本地备份文件")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除本地备份失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleAdminInspectBackup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxBackupUploadBytes+(2<<20))
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "解析上传备份文件失败: "+err.Error())
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "请选择需要校验的备份文件 (file)")
		return
	}
	defer file.Close()

	res, err := store.InspectBackupReader(ctx, file)
	if err != nil {
		if errors.Is(err, store.ErrInvalidBackupFile) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "校验备份文件失败: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminRestoreBackup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))

	var (
		res store.RestoreResult
		err error
	)

	if strings.HasPrefix(contentType, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, store.MaxBackupUploadBytes+(2<<20))
		if pErr := r.ParseMultipartForm(16 << 20); pErr != nil {
			writeError(w, http.StatusBadRequest, "解析恢复表单失败: "+pErr.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		file, _, fErr := r.FormFile("file")
		if fErr != nil {
			writeError(w, http.StatusBadRequest, "请选择需要恢复的备份文件 (file)")
			return
		}
		defer file.Close()

		opts := store.RestoreOptions{
			Mode:               r.FormValue("mode"),
			PreserveAdminAuth:  parseBoolFormDefault(r.FormValue("preserveAdminAuth"), true),
			CreateSafetyBackup: parseBoolFormDefault(r.FormValue("createSafetyBackup"), true),
			AppVersion:         s.version,
		}
		res, err = s.store.RestoreFromReader(ctx, file, opts)
	} else {
		var req struct {
			BackupID           string `json:"backupId"`
			Mode               string `json:"mode"`
			PreserveAdminAuth  *bool  `json:"preserveAdminAuth"`
			CreateSafetyBackup *bool  `json:"createSafetyBackup"`
		}
		if dErr := decodeJSONBody(r, &req); dErr != nil {
			writeError(w, http.StatusBadRequest, "请求参数格式错误")
			return
		}
		if strings.TrimSpace(req.BackupID) == "" {
			writeError(w, http.StatusBadRequest, "请指定需要恢复的本地快照 backupId")
			return
		}
		preserveAdmin := true
		if req.PreserveAdminAuth != nil {
			preserveAdmin = *req.PreserveAdminAuth
		}
		createSafety := true
		if req.CreateSafetyBackup != nil {
			createSafety = *req.CreateSafetyBackup
		}
		opts := store.RestoreOptions{
			Mode:               req.Mode,
			PreserveAdminAuth:  preserveAdmin,
			CreateSafetyBackup: createSafety,
			AppVersion:         s.version,
		}
		res, err = s.store.RestoreFromLocalBackup(ctx, req.BackupID, opts)
	}

	if err != nil {
		switch {
		case errors.Is(err, store.ErrBackupNotFound):
			writeError(w, http.StatusNotFound, "未找到对应的本地备份文件")
		case errors.Is(err, store.ErrInvalidRestoreMode):
			writeError(w, http.StatusBadRequest, "mode 参数必须为 full 或 config_only")
		case errors.Is(err, store.ErrInvalidBackupFile):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "恢复数据失败: "+err.Error())
		}
		return
	}

	// Post-restore runtime hot synchronization (no server restart required).
	if s.alertEngine != nil {
		s.alertEngine.ResetAllStates()
	}

	settings, _ := s.store.GetSettings(ctx)
	dbStats, _ := s.store.GetDBStats(ctx)

	if s.hub != nil {
		s.hub.BroadcastSettings(settings)
		_ = s.hub.BroadcastConfig(ctx)
		s.hub.BroadcastSSE("probe_update", map[string]any{
			"reason": "backup_restored",
			"mode":   res.Mode,
			"tsUnix": time.Now().UTC().Unix(),
		})
	}

	if res.ReloginRequired {
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   isHTTPSRequest(r),
			MaxAge:   -1,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"mode":              res.Mode,
		"preserveAdminAuth": res.PreserveAdminAuth,
		"reloginRequired":   res.ReloginRequired,
		"summary":           res.Summary,
		"safetyBackup":      res.SafetyBackup,
		"settings":          settings,
		"dbStats":           dbStats,
	})
}

func parseBoolFormDefault(raw string, def bool) bool {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return def
	}
	switch s {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}
