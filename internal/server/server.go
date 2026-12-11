package server

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/scheduler"
	"owncore.ping/internal/skin"
	"owncore.ping/internal/store"
	"owncore.ping/internal/version"
)

// Options holds dependencies and runtime configuration for the HTTP Server.
type Options struct {
	Store               *store.Store
	Hub                 *hub.Hub
	AlertEngine         *alert.Engine
	Geo                 *geo.Resolver
	Scheduler           *scheduler.Scheduler
	Skins               *skin.Manager
	WebFS               fs.FS
	DownloadsDir        string
	AgentReleaseBaseURL string
	Version             string
}

// Server exposes OwnCore.Ping's public dashboard API, SSE stream, /ws/node hub endpoint,
// authenticated /admin API, install script renderers, and embedded React SPA.
type Server struct {
	store               *store.Store
	hub                 *hub.Hub
	alertEngine         *alert.Engine
	geo                 *geo.Resolver
	scheduler           *scheduler.Scheduler
	skins               *skin.Manager
	webFS               fs.FS
	downloadsDir        string
	agentReleaseBaseURL string
	version             string
	mux                 *http.ServeMux
}

// New builds the HTTP handler tree using Go 1.22+ ServeMux routing.
func New(opts Options) *Server {
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = version.Default
	}
	skinMgr := opts.Skins
	if skinMgr == nil {
		skinMgr = skin.NewManager(
			filepath.Join(os.TempDir(), "owncore-ping-skins"),
			filepath.Join(os.TempDir(), "owncore-ping-wallpapers"),
		)
	}
	s := &Server{
		store:               opts.Store,
		hub:                 opts.Hub,
		alertEngine:         opts.AlertEngine,
		geo:                 opts.Geo,
		scheduler:           opts.Scheduler,
		skins:               skinMgr,
		webFS:               opts.WebFS,
		downloadsDir:        strings.TrimSpace(opts.DownloadsDir),
		agentReleaseBaseURL: normalizeAgentReleaseBaseURL(opts.AgentReleaseBaseURL),
		version:             ver,
		mux:                 http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

// Handler returns the root http.Handler for use with http.Server.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) registerRoutes() {
	// Node WebSocket Hub
	if s.hub != nil {
		s.mux.HandleFunc("GET /ws/node", s.hub.ServeWS)
	}

	// Health check
	s.mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": s.version})
	})

	// Public & Dashboard API
	s.mux.HandleFunc("GET /api/bootstrap", s.handleBootstrap)
	s.mux.HandleFunc("GET /api/appearance/wallpapers/{filename}", s.handleServeWallpaper)
	s.mux.HandleFunc("GET /api/appearance/skins/{skinId}/{path...}", s.handleServeSkinAsset)
	s.mux.HandleFunc("GET /api/dashboard/overview", s.requireDashboardAccess(s.handleDashboardOverview))
	s.mux.HandleFunc("GET /api/dashboard/server/{id}/detail", s.requireDashboardAccess(s.handleDashboardServerDetail))
	s.mux.HandleFunc("GET /api/dashboard/monitor", s.requireDashboardAccess(s.handleDashboardMonitor))
	s.mux.HandleFunc("GET /api/dashboard/agents", s.requireDashboardAccess(s.handleDashboardAgents))
	s.mux.HandleFunc("GET /api/dashboard/agents/{id}/history", s.requireDashboardAccess(s.handleDashboardAgentHistory))
	s.mux.HandleFunc("GET /api/dashboard/report", s.requireDashboardAccess(s.handleDashboardReport))
	s.mux.HandleFunc("GET /api/dashboard/report/export", s.requireDashboardAccess(s.handleDashboardReportExport))
	s.mux.HandleFunc("GET /api/dashboard/reports/windows", s.requireDashboardAccess(s.handleDashboardListReportWindows))
	s.mux.HandleFunc("GET /api/dashboard/reports/windows/analysis", s.requireDashboardAccess(s.handleDashboardWindowAnalysis))
	s.mux.HandleFunc("GET /api/dashboard/reports/windows/analysis/export", s.requireDashboardAccess(s.handleDashboardWindowAnalysisExport))
	s.mux.HandleFunc("GET /api/dashboard/reports/windows/archives", s.requireDashboardAccess(s.handleDashboardListWindowArchives))
	s.mux.HandleFunc("GET /api/dashboard/reports/windows/archives/{id}", s.requireDashboardAccess(s.handleDashboardGetWindowArchive))
	s.mux.HandleFunc("GET /api/dashboard/reports/windows/archives/{id}/export", s.requireDashboardAccess(s.handleDashboardExportWindowArchive))
	s.mux.HandleFunc("GET /api/stream", s.requireDashboardAccess(s.handleStream))

	// Install & uninstall scripts
	s.mux.HandleFunc("GET /api/install/agent.sh", s.handleInstallAgentSh)
	s.mux.HandleFunc("GET /api/install/agent.ps1", s.handleInstallAgentPs1)
	s.mux.HandleFunc("GET /api/uninstall/agent.sh", s.handleUninstallAgentSh)
	s.mux.HandleFunc("GET /api/uninstall/agent.ps1", s.handleUninstallAgentPs1)

	// Optional agent binary downloads directory
	s.mux.HandleFunc("GET /downloads/{filename}", s.handleDownloadBinary)

	// Auth API
	s.mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("GET /api/auth/me", s.handleAuthMe)
	s.mux.HandleFunc("POST /api/admin/password", s.requireAdmin(s.handleAdminChangePassword))

	// Admin Settings & Control
	s.mux.HandleFunc("GET /api/admin/settings", s.requireAdmin(s.handleAdminGetSettings))
	s.mux.HandleFunc("PUT /api/admin/settings", s.requireAdmin(s.handleAdminUpdateSettings))
	s.mux.HandleFunc("POST /api/admin/monitoring/toggle", s.requireAdmin(s.handleAdminToggleMonitoring))

	// Admin Appearance & Skins
	s.mux.HandleFunc("GET /api/admin/appearance", s.requireAdmin(s.handleAdminGetAppearance))
	s.mux.HandleFunc("PUT /api/admin/appearance/material", s.requireAdmin(s.handleAdminUpdateMaterial))
	s.mux.HandleFunc("PUT /api/admin/appearance/glass", s.requireAdmin(s.handleAdminUpdateGlass))
	s.mux.HandleFunc("POST /api/admin/appearance/skin/select", s.requireAdmin(s.handleAdminSelectSkin))
	s.mux.HandleFunc("POST /api/admin/appearance/wallpaper", s.requireAdmin(s.handleAdminUploadWallpaper))
	s.mux.HandleFunc("DELETE /api/admin/appearance/wallpaper", s.requireAdmin(s.handleAdminClearWallpaper))
	s.mux.HandleFunc("PUT /api/admin/appearance/wallpaper/separate", s.requireAdmin(s.handleAdminSetSeparateWallpapers))
	s.mux.HandleFunc("POST /api/admin/appearance/skins/reload", s.requireAdmin(s.handleAdminReloadSkins))
	s.mux.HandleFunc("POST /api/admin/appearance/skins/import", s.requireAdmin(s.handleAdminImportSkin))
	s.mux.HandleFunc("POST /api/admin/appearance/skins/export", s.requireAdmin(s.handleAdminExportSkin))
	s.mux.HandleFunc("POST /api/admin/appearance/skins/sample", s.requireAdmin(s.handleAdminCreateSampleSkin))
	s.mux.HandleFunc("DELETE /api/admin/appearance/skins/{id}", s.requireAdmin(s.handleAdminDeleteSkin))

	// Admin Servers
	s.mux.HandleFunc("GET /api/admin/servers", s.requireAdmin(s.handleAdminListServers))
	s.mux.HandleFunc("POST /api/admin/servers", s.requireAdmin(s.handleAdminCreateServer))
	s.mux.HandleFunc("POST /api/admin/servers/batch", s.requireAdmin(s.handleAdminBatchServers))
	s.mux.HandleFunc("POST /api/admin/servers/batch/update", s.requireAdmin(s.handleAdminBatchUpdateServers))
	s.mux.HandleFunc("POST /api/admin/servers/batch/delete", s.requireAdmin(s.handleAdminBatchDeleteServers))
	s.mux.HandleFunc("POST /api/admin/servers/batch/trace", s.requireAdmin(s.handleAdminBatchTriggerTrace))
	s.mux.HandleFunc("PUT /api/admin/servers/{id}", s.requireAdmin(s.handleAdminUpdateServer))
	s.mux.HandleFunc("DELETE /api/admin/servers/{id}", s.requireAdmin(s.handleAdminDeleteServer))
	s.mux.HandleFunc("POST /api/admin/servers/{id}/trace", s.requireAdmin(s.handleAdminTriggerTrace))

	// Admin Nodes
	s.mux.HandleFunc("GET /api/admin/nodes", s.requireAdmin(s.handleAdminListNodes))
	s.mux.HandleFunc("POST /api/admin/nodes", s.requireAdmin(s.handleAdminCreateNode))
	s.mux.HandleFunc("PUT /api/admin/nodes/{id}", s.requireAdmin(s.handleAdminUpdateNode))
	s.mux.HandleFunc("DELETE /api/admin/nodes/{id}", s.requireAdmin(s.handleAdminDeleteNode))
	s.mux.HandleFunc("POST /api/admin/nodes/{id}/rotate-token", s.requireAdmin(s.handleAdminRotateNodeToken))
	s.mux.HandleFunc("POST /api/admin/nodes/{id}/uninstall", s.requireAdmin(s.handleAdminUninstallNode))

	// Admin Alerts
	s.mux.HandleFunc("GET /api/admin/alerts/rules", s.requireAdmin(s.handleAdminListAlertRules))
	s.mux.HandleFunc("POST /api/admin/alerts/rules", s.requireAdmin(s.handleAdminCreateAlertRule))
	s.mux.HandleFunc("PUT /api/admin/alerts/rules/{id}", s.requireAdmin(s.handleAdminUpdateAlertRule))
	s.mux.HandleFunc("DELETE /api/admin/alerts/rules/{id}", s.requireAdmin(s.handleAdminDeleteAlertRule))
	s.mux.HandleFunc("GET /api/admin/alerts/channels", s.requireAdmin(s.handleAdminListAlertChannels))
	s.mux.HandleFunc("POST /api/admin/alerts/channels", s.requireAdmin(s.handleAdminCreateAlertChannel))
	s.mux.HandleFunc("PUT /api/admin/alerts/channels/{id}", s.requireAdmin(s.handleAdminUpdateAlertChannel))
	s.mux.HandleFunc("DELETE /api/admin/alerts/channels/{id}", s.requireAdmin(s.handleAdminDeleteAlertChannel))
	s.mux.HandleFunc("POST /api/admin/alerts/channels/{id}/test", s.requireAdmin(s.handleAdminTestAlertChannel))
	s.mux.HandleFunc("GET /api/admin/alerts/events", s.requireAdmin(s.handleAdminListAlertEvents))

	// Admin Window Reports & Time-Window Rules
	s.mux.HandleFunc("GET /api/admin/reports/windows", s.requireAdmin(s.handleAdminListReportWindows))
	s.mux.HandleFunc("POST /api/admin/reports/windows", s.requireAdmin(s.handleAdminCreateReportWindow))
	s.mux.HandleFunc("PUT /api/admin/reports/windows/config", s.requireAdmin(s.handleAdminUpdateWindowReportConfig))
	s.mux.HandleFunc("PUT /api/admin/reports/windows/{id}", s.requireAdmin(s.handleAdminUpdateReportWindow))
	s.mux.HandleFunc("DELETE /api/admin/reports/windows/{id}", s.requireAdmin(s.handleAdminDeleteReportWindow))
	s.mux.HandleFunc("GET /api/admin/reports/windows/archives", s.requireAdmin(s.handleAdminListWindowArchives))
	s.mux.HandleFunc("POST /api/admin/reports/windows/generate", s.requireAdmin(s.handleAdminGenerateWindowReports))
	s.mux.HandleFunc("POST /api/admin/reports/windows/archives/{id}/notify", s.requireAdmin(s.handleAdminNotifyWindowArchive))
	s.mux.HandleFunc("DELETE /api/admin/reports/windows/archives/{id}", s.requireAdmin(s.handleAdminDeleteWindowArchive))

	// Admin GeoIP
	s.mux.HandleFunc("GET /api/admin/geo/status", s.requireAdmin(s.handleAdminGeoStatus))
	s.mux.HandleFunc("POST /api/admin/geo/download", s.requireAdmin(s.handleAdminGeoDownload))
	s.mux.HandleFunc("POST /api/admin/geo/upload", s.requireAdmin(s.handleAdminGeoUpload))

	// Admin Maintenance & Force Refresh
	s.mux.HandleFunc("POST /api/admin/maintenance/clear-history", s.requireAdmin(s.handleAdminClearHistory))
	s.mux.HandleFunc("POST /api/admin/maintenance/compact", s.requireAdmin(s.handleAdminCompactDB))
	s.mux.HandleFunc("POST /api/admin/maintenance/refresh-topology", s.requireAdmin(s.handleAdminRefreshTopology))
	s.mux.HandleFunc("POST /api/admin/maintenance/refresh-geo", s.requireAdmin(s.handleAdminRefreshGeo))

	// Admin Data Backup & Restore
	s.mux.HandleFunc("GET /api/admin/backups", s.requireAdmin(s.handleAdminListBackups))
	s.mux.HandleFunc("POST /api/admin/backups", s.requireAdmin(s.handleAdminCreateBackup))
	s.mux.HandleFunc("GET /api/admin/backups/export", s.requireAdmin(s.handleAdminExportBackup))
	s.mux.HandleFunc("POST /api/admin/backups/inspect", s.requireAdmin(s.handleAdminInspectBackup))
	s.mux.HandleFunc("POST /api/admin/backups/restore", s.requireAdmin(s.handleAdminRestoreBackup))
	s.mux.HandleFunc("GET /api/admin/backups/{id}/download", s.requireAdmin(s.handleAdminDownloadBackup))
	s.mux.HandleFunc("DELETE /api/admin/backups/{id}", s.requireAdmin(s.handleAdminDeleteBackup))

	// Embedded SPA Static Handler & Fallback
	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) handleDownloadBinary(w http.ResponseWriter, r *http.Request) {
	if s.downloadsDir == "" {
		writeError(w, http.StatusNotFound, "未配置二进制下载目录")
		return
	}
	name := filepath.Base(strings.TrimSpace(r.PathValue("filename")))
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		writeError(w, http.StatusBadRequest, "非法文件名")
		return
	}
	fullPath := filepath.Join(s.downloadsDir, name)
	fi, err := os.Stat(fullPath)
	if err != nil || fi.IsDir() {
		// Support filename alias between Windows release naming and local build naming.
		var alias string
		switch name {
		case "owncore-agent-windows-amd64.exe":
			alias = "owncore-agent.exe"
		case "owncore-agent.exe":
			alias = "owncore-agent-windows-amd64.exe"
		}
		if alias != "" {
			aliasPath := filepath.Join(s.downloadsDir, alias)
			if afi, aerr := os.Stat(aliasPath); aerr == nil && !afi.IsDir() {
				http.ServeFile(w, r, aliasPath)
				return
			}
		}
		writeError(w, http.StatusNotFound, "未找到对应的 Agent 二进制文件")
		return
	}
	http.ServeFile(w, r, fullPath)
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	reqPath := r.URL.Path
	if strings.HasPrefix(reqPath, "/api/") || reqPath == "/api" || strings.HasPrefix(reqPath, "/ws/") {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	if s.webFS == nil {
		writeError(w, http.StatusNotFound, "前端静态资源未嵌入")
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+reqPath), "/")
	if cleaned == "" || cleaned == "." {
		s.serveIndexHTML(w, r)
		return
	}

	// Serve exact static asset if it exists and is not a directory.
	if f, err := s.webFS.Open(cleaned); err == nil {
		defer f.Close()
		if fi, statErr := f.Stat(); statErr == nil && !fi.IsDir() {
			if strings.HasPrefix(cleaned, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			if rs, ok := f.(io.ReadSeeker); ok {
				http.ServeContent(w, r, fi.Name(), fi.ModTime(), rs)
				return
			}
			data, _ := io.ReadAll(f)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}

	// SPA client-side route fallback to index.html.
	s.serveIndexHTML(w, r)
}

func (s *Server) serveIndexHTML(w http.ResponseWriter, r *http.Request) {
	f, err := s.webFS.Open("index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, "未找到前端入口文件 index.html")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取前端入口失败")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func newShortContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}
