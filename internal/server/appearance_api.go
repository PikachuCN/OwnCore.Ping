package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"owncore.ping/internal/model"
	"owncore.ping/internal/skin"
)

const (
	maxWallpaperUploadBytes = 26 << 20 // 26 MiB multipart wrapper cap (25 MiB image max)
	maxSkinZipUploadBytes   = 60 << 20 // 60 MiB multipart wrapper cap for .zip skin archive
)

func (s *Server) resolveAppearanceState(ctx context.Context, includeLocalPaths bool) model.ResolvedAppearanceState {
	settings := model.DefaultAppearanceSettings()
	if s.store != nil {
		if loaded, err := s.store.GetAppearanceSettings(ctx); err == nil {
			settings = loaded
		}
	}
	return s.skins.ResolveAppearance(settings, includeLocalPaths)
}

func (s *Server) persistAndBroadcastAppearance(ctx context.Context, settings model.AppearanceSettings) (model.ResolvedAppearanceState, error) {
	saved, err := s.store.SaveAppearanceSettings(ctx, settings)
	if err != nil {
		return model.ResolvedAppearanceState{}, err
	}
	if s.hub != nil {
		s.hub.BroadcastAppearance(s.skins.ResolveAppearance(saved, false))
	}
	return s.skins.ResolveAppearance(saved, true), nil
}

func (s *Server) broadcastCurrentAppearance(settings model.AppearanceSettings) {
	if s.hub != nil {
		s.hub.BroadcastAppearance(s.skins.ResolveAppearance(settings, false))
	}
}

func (s *Server) pruneUnusedWallpapers(slot model.WallpaperSlotConfig) {
	refs := make([]string, 0, 3)
	if slot.Shared != "" {
		refs = append(refs, slot.Shared)
	}
	if slot.Dark != "" {
		refs = append(refs, slot.Dark)
	}
	if slot.Light != "" {
		refs = append(refs, slot.Light)
	}
	s.skins.PruneUnusedWallpapers(refs)
}

func normalizeWallpaperSlot(slot string) string {
	switch strings.ToLower(strings.TrimSpace(slot)) {
	case "dark":
		return "dark"
	case "light":
		return "light"
	default:
		return "shared"
	}
}

// --- Public Appearance Asset Handlers ---

func (s *Server) handleServeWallpaper(w http.ResponseWriter, r *http.Request) {
	s.skins.ServeWallpaper(w, r, r.PathValue("filename"))
}

func (s *Server) handleServeSkinAsset(w http.ResponseWriter, r *http.Request) {
	s.skins.ServeSkinAsset(w, r, r.PathValue("skinId"), r.PathValue("path"))
}

// --- Admin Appearance & Skin Management Handlers ---

func (s *Server) handleAdminGetAppearance(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.resolveAppearanceState(r.Context(), true))
}

func (s *Server) handleAdminUpdateMaterial(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SurfaceMaterial string `json:"surfaceMaterial"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	mat := strings.ToLower(strings.TrimSpace(req.SurfaceMaterial))
	switch mat {
	case model.SurfaceMaterialSolid, model.SurfaceMaterialGlass, model.SurfaceMaterialMica:
	default:
		writeError(w, http.StatusBadRequest, "无效的表面材质，仅支持 solid、glass 或 mica")
		return
	}

	ctx := r.Context()
	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取外观配置失败")
		return
	}
	cur.SurfaceMaterial = mat

	state, err := s.persistAndBroadcastAppearance(ctx, cur)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存外观材质失败")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAdminUpdateGlass(w http.ResponseWriter, r *http.Request) {
	var tuning model.GlassTuning
	if err := decodeJSONBody(r, &tuning); err != nil {
		writeError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	model.NormalizeGlassTuning(&tuning)

	ctx := r.Context()
	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取外观配置失败")
		return
	}
	cur.Glass = tuning

	state, err := s.persistAndBroadcastAppearance(ctx, cur)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存液态玻璃参数失败")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) applySkinSelection(ctx context.Context, skinID string, clearCustomWallpaper bool) (model.ResolvedAppearanceState, int, error) {
	id := strings.TrimSpace(skinID)
	if id == "" {
		id = skin.DefaultSkinID
	}
	pkg, ok := s.skins.GetSkin(id)
	if !ok {
		return model.ResolvedAppearanceState{}, http.StatusNotFound, fmt.Errorf("未找到指定皮肤 %q", id)
	}

	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		return model.ResolvedAppearanceState{}, http.StatusInternalServerError, errors.New("读取外观配置失败")
	}

	cur.ActiveSkinID = pkg.Manifest.ID
	if clearCustomWallpaper {
		cur.UseCustomWallpaper = false
	}

	// Adopt the skin's default glass tuning when not overridden by a custom wallpaper.
	if !cur.UseCustomWallpaper {
		if pkg.Manifest.Dark.Glass != nil {
			g := *pkg.Manifest.Dark.Glass
			model.NormalizeGlassTuning(&g)
			cur.Glass = g
		} else if pkg.Manifest.Light.Glass != nil {
			g := *pkg.Manifest.Light.Glass
			model.NormalizeGlassTuning(&g)
			cur.Glass = g
		}
	}

	// Automatically upgrade from opaque solid to preferred optical material when activating a non-default skin.
	if pkg.Manifest.ID != skin.DefaultSkinID && model.NormalizeSurfaceMaterial(cur.SurfaceMaterial) == model.SurfaceMaterialSolid {
		preferred := model.NormalizeSurfaceMaterial(pkg.Manifest.PreferredMaterial)
		if preferred != model.SurfaceMaterialSolid {
			cur.SurfaceMaterial = preferred
		} else {
			cur.SurfaceMaterial = model.SurfaceMaterialGlass
		}
	}

	state, err := s.persistAndBroadcastAppearance(ctx, cur)
	if err != nil {
		return model.ResolvedAppearanceState{}, http.StatusInternalServerError, errors.New("保存皮肤配置失败")
	}
	return state, http.StatusOK, nil
}

func (s *Server) handleAdminSelectSkin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SkinID               string `json:"skinId"`
		ClearCustomWallpaper bool   `json:"clearCustomWallpaper"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	state, status, err := s.applySkinSelection(r.Context(), req.SkinID, req.ClearCustomWallpaper)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAdminUploadWallpaper(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxWallpaperUploadBytes)
	if err := r.ParseMultipartForm(maxWallpaperUploadBytes); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "壁纸文件超过上传体积上限 (25 MB)")
			return
		}
		writeError(w, http.StatusBadRequest, "解析壁纸上传表单失败")
		return
	}

	slot := normalizeWallpaperSlot(r.FormValue("slot"))
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "请上传壁纸图片文件 (file)")
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, skin.MaxWallpaperFileBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取壁纸文件失败")
		return
	}
	if len(raw) > skin.MaxWallpaperFileBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "壁纸文件体积超过上限 (25 MB)")
		return
	}

	origName := ""
	if header != nil {
		origName = header.Filename
	}
	filename, err := s.skins.ImportWallpaperBytes(raw, origName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取外观配置失败")
		return
	}

	switch slot {
	case "dark":
		cur.CustomWallpaper.Dark = filename
		cur.CustomWallpaper.SeparateByTheme = true
	case "light":
		cur.CustomWallpaper.Light = filename
		cur.CustomWallpaper.SeparateByTheme = true
	default:
		cur.CustomWallpaper.Shared = filename
		cur.CustomWallpaper.SeparateByTheme = false
	}
	cur.UseCustomWallpaper = true

	// Auto-upgrade from solid to glass so custom wallpaper refracts immediately.
	if model.NormalizeSurfaceMaterial(cur.SurfaceMaterial) == model.SurfaceMaterialSolid {
		cur.SurfaceMaterial = model.SurfaceMaterialGlass
	}

	state, err := s.persistAndBroadcastAppearance(ctx, cur)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存自定义壁纸配置失败")
		return
	}
	s.pruneUnusedWallpapers(state.Settings.CustomWallpaper)
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAdminClearWallpaper(w http.ResponseWriter, r *http.Request) {
	slot := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("slot")))

	ctx := r.Context()
	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取外观配置失败")
		return
	}

	switch slot {
	case "shared":
		cur.CustomWallpaper.Shared = ""
	case "dark":
		cur.CustomWallpaper.Dark = ""
	case "light":
		cur.CustomWallpaper.Light = ""
	default:
		cur.CustomWallpaper = model.WallpaperSlotConfig{
			SeparateByTheme: cur.CustomWallpaper.SeparateByTheme,
		}
		cur.UseCustomWallpaper = false
	}

	if cur.CustomWallpaper.Shared == "" &&
		cur.CustomWallpaper.Dark == "" &&
		cur.CustomWallpaper.Light == "" {
		cur.UseCustomWallpaper = false
	}

	state, err := s.persistAndBroadcastAppearance(ctx, cur)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "清除自定义壁纸失败")
		return
	}
	s.pruneUnusedWallpapers(state.Settings.CustomWallpaper)
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAdminSetSeparateWallpapers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SeparateByTheme bool `json:"separateByTheme"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}

	ctx := r.Context()
	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取外观配置失败")
		return
	}

	cur.CustomWallpaper.SeparateByTheme = req.SeparateByTheme
	if req.SeparateByTheme && cur.CustomWallpaper.Shared != "" {
		if cur.CustomWallpaper.Dark == "" {
			cur.CustomWallpaper.Dark = cur.CustomWallpaper.Shared
		}
		if cur.CustomWallpaper.Light == "" {
			cur.CustomWallpaper.Light = cur.CustomWallpaper.Shared
		}
	}
	if !req.SeparateByTheme && cur.CustomWallpaper.Shared == "" {
		if cur.CustomWallpaper.Dark != "" {
			cur.CustomWallpaper.Shared = cur.CustomWallpaper.Dark
		} else if cur.CustomWallpaper.Light != "" {
			cur.CustomWallpaper.Shared = cur.CustomWallpaper.Light
		}
	}

	state, err := s.persistAndBroadcastAppearance(ctx, cur)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新主题独立壁纸配置失败")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAdminReloadSkins(w http.ResponseWriter, r *http.Request) {
	if _, err := s.skins.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "重新扫描皮肤目录失败: "+err.Error())
		return
	}

	ctx := r.Context()
	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取外观配置失败")
		return
	}
	state := s.skins.ResolveAppearance(cur, true)
	if cur.ActiveSkinID != state.Settings.ActiveSkinID {
		cur.ActiveSkinID = state.Settings.ActiveSkinID
		if saved, saveErr := s.store.SaveAppearanceSettings(ctx, cur); saveErr == nil {
			state = s.skins.ResolveAppearance(saved, true)
			cur = saved
		}
	}
	s.broadcastCurrentAppearance(cur)
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAdminImportSkin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSkinZipUploadBytes)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "皮肤包体积超过上传上限 (60 MB)")
			return
		}
		writeError(w, http.StatusBadRequest, "解析皮肤包上传表单失败")
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "请上传 .zip 皮肤包文件 (file)")
		return
	}
	defer file.Close()

	var (
		ra   io.ReaderAt
		size int64
	)
	if seeker, ok := file.(io.Seeker); ok {
		if end, seekErr := seeker.Seek(0, io.SeekEnd); seekErr == nil {
			if _, resetErr := seeker.Seek(0, io.SeekStart); resetErr == nil {
				if rAt, okAt := file.(io.ReaderAt); okAt {
					ra = rAt
					size = end
				}
			}
		}
	}
	if ra == nil {
		data, readErr := io.ReadAll(io.LimitReader(file, maxSkinZipUploadBytes+1))
		if readErr != nil {
			writeError(w, http.StatusBadRequest, "读取皮肤包文件失败")
			return
		}
		if int64(len(data)) > maxSkinZipUploadBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "皮肤包体积超过上传上限 (60 MB)")
			return
		}
		ra = bytes.NewReader(data)
		size = int64(len(data))
	}

	pkg, err := s.skins.ImportZipReader(ra, size)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	state, status, err := s.applySkinSelection(r.Context(), pkg.Manifest.ID, true)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAdminExportSkin(w http.ResponseWriter, r *http.Request) {
	var req model.SkinExportRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "请先填写皮肤名称")
		return
	}

	cur, err := s.store.GetAppearanceSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取外观配置失败")
		return
	}

	filename := skin.SuggestedExportFilename(req)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	if err := s.skins.ExportZipToWriter(w, req, cur); err != nil {
		log.Printf("[appearance] export skin zip failed: %v", err)
	}
}

func (s *Server) handleAdminCreateSampleSkin(w http.ResponseWriter, r *http.Request) {
	if _, err := s.skins.CreateSampleTemplate(); err != nil {
		writeError(w, http.StatusInternalServerError, "生成示例皮肤模板失败: "+err.Error())
		return
	}
	ctx := r.Context()
	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		cur = model.DefaultAppearanceSettings()
	}
	s.broadcastCurrentAppearance(cur)
	writeJSON(w, http.StatusOK, s.skins.ResolveAppearance(cur, true))
}

func (s *Server) handleAdminDeleteSkin(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.skins.DeleteSkin(id); err != nil {
		switch {
		case errors.Is(err, skin.ErrSkinNotFound):
			writeError(w, http.StatusNotFound, "未找到已安装的外部皮肤")
		case errors.Is(err, skin.ErrBuiltinSkin):
			writeError(w, http.StatusBadRequest, "内置皮肤不可卸载")
		case errors.Is(err, skin.ErrInvalidSkinID):
			writeError(w, http.StatusBadRequest, "无效的皮肤 ID")
		default:
			writeError(w, http.StatusInternalServerError, "卸载外部皮肤失败: "+err.Error())
		}
		return
	}

	ctx := r.Context()
	cur, err := s.store.GetAppearanceSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取外观配置失败")
		return
	}
	if cur.ActiveSkinID == id {
		cur.ActiveSkinID = skin.DefaultSkinID
		if saved, saveErr := s.store.SaveAppearanceSettings(ctx, cur); saveErr == nil {
			cur = saved
		}
	}
	s.broadcastCurrentAppearance(cur)
	writeJSON(w, http.StatusOK, s.skins.ResolveAppearance(cur, true))
}
