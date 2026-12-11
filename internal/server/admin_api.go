package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/network"
	"owncore.ping/internal/store"
)

// --- Auth Handlers ---

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	user, err := s.store.AuthenticateAdmin(r.Context(), req.Username, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}

	token, err := s.store.SignSessionToken(user.Username, 7*24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "签发会话令牌失败")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   7 * 86400,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPSRequest(r),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      user.Username,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPSRequest(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": false,
	})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	settings, _ := s.store.GetSettings(r.Context())
	username, authed := s.authenticateRequest(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":    authed,
		"username":         username,
		"requireLogin":     settings.RequireLogin,
		"guestPrivacyMode": settings.GuestPrivacyMode,
		"privacyEnforced":  !authed && settings.GuestPrivacyMode,
	})
}

func (s *Server) handleAdminChangePassword(w http.ResponseWriter, r *http.Request) {
	username, _ := adminUserFromContext(r.Context())
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.store.ChangeAdminPassword(r.Context(), username, req.OldPassword, req.NewPassword); err != nil {
		if errors.Is(err, store.ErrInvalidCredentials) {
			writeError(w, http.StatusBadRequest, "当前密码不正确")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Settings & Monitoring Control ---

func (s *Server) handleAdminGetSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取系统配置失败")
		return
	}
	dbStats, err := s.store.GetDBStats(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取数据库统计失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": settings,
		"dbStats":  dbStats,
	})
}

func (s *Server) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req model.SystemSettings
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "配置格式无效")
		return
	}
	saved, err := s.store.SaveSettings(ctx, req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存系统配置失败")
		return
	}
	if s.alertEngine != nil {
		s.alertEngine.SetSiteName(saved.SiteName)
	}
	if s.hub != nil {
		_ = s.hub.BroadcastConfig(ctx)
		s.hub.BroadcastSettings(saved)
	}
	if s.scheduler != nil {
		s.scheduler.NotifyConfigChanged()
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": saved})
}

func (s *Server) handleAdminToggleMonitoring(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取配置失败")
		return
	}
	settings.MonitoringEnabled = req.Enabled
	saved, err := s.store.SaveSettings(ctx, settings)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新运行状态失败")
		return
	}
	if s.hub != nil {
		_ = s.hub.BroadcastConfig(ctx)
		s.hub.BroadcastSettings(saved)
	}
	if s.scheduler != nil {
		s.scheduler.NotifyConfigChanged()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"monitoringEnabled": saved.MonitoringEnabled,
		"settings":          saved,
	})
}

// --- Servers CRUD + Batch + On-Demand Trace ---

func (s *Server) handleAdminListServers(w http.ResponseWriter, r *http.Request) {
	servers, err := s.store.ListServers(r.Context(), false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取服务器列表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": servers})
}

func (s *Server) handleAdminCreateServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req model.ServerTarget
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "服务器参数格式错误")
		return
	}
	created, err := s.store.CreateServer(ctx, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyConfigUpdated(ctx)
	writeJSON(w, http.StatusCreated, map[string]any{"server": created})
}

func (s *Server) handleAdminUpdateServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	var req model.ServerTarget
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "服务器参数格式错误")
		return
	}
	req.ID = id
	updated, err := s.store.UpdateServer(ctx, req)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到目标服务器")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyConfigUpdated(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"server": updated})
}

func (s *Server) handleAdminDeleteServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.store.DeleteServer(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "未找到目标服务器")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除服务器失败")
		return
	}
	if s.alertEngine != nil {
		s.alertEngine.ClearTargetStates(id)
	}
	s.notifyConfigUpdated(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleAdminBatchUpdateServers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		IDs   []string               `json:"ids"`
		Patch model.ServerBatchPatch `json:"patch"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "批量更新参数格式错误")
		return
	}

	ids := normalizeStringIDs(req.IDs)
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "请选择至少一台目标服务器")
		return
	}
	if !req.Patch.HasChanges() {
		writeError(w, http.StatusBadRequest, "请至少选择一项需要批量修改的配置")
		return
	}
	if req.Patch.TCPPort != nil && (*req.Patch.TCPPort < 1 || *req.Patch.TCPPort > 65535) {
		writeError(w, http.StatusBadRequest, "TCPing 端口必须在 1 到 65535 之间")
		return
	}
	tagsMode := strings.ToLower(strings.TrimSpace(req.Patch.TagsMode))
	switch tagsMode {
	case "", "replace", "add", "remove":
	default:
		writeError(w, http.StatusBadRequest, "无效的标签更新模式")
		return
	}

	updated, err := s.store.UpdateServersBatch(ctx, ids, req.Patch)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到可更新的目标服务器")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyConfigUpdated(ctx)
	writeJSON(w, http.StatusOK, map[string]any{
		"updated": updated,
		"count":   len(updated),
	})
}

func (s *Server) handleAdminBatchDeleteServers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "批量删除参数格式错误")
		return
	}

	ids := normalizeStringIDs(req.IDs)
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "请选择至少一台要删除的服务器")
		return
	}

	deletedIDs, err := s.store.DeleteServersBatch(ctx, ids)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到可删除的目标服务器")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "批量删除服务器失败")
		return
	}
	if s.alertEngine != nil {
		s.alertEngine.ClearTargetStates(deletedIDs...)
	}
	s.notifyConfigUpdated(ctx)
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":    true,
		"deletedIds": deletedIDs,
		"count":      len(deletedIDs),
	})
}

func (s *Server) handleAdminBatchTriggerTrace(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		IDs         []string `json:"ids"`
		ProbeNodeID string   `json:"probeNodeId"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "批量追踪参数格式错误")
		return
	}

	ids := normalizeStringIDs(req.IDs)
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "请选择至少一台要执行路由追踪的服务器")
		return
	}
	targetProbe := strings.TrimSpace(req.ProbeNodeID)

	matchedServers := 0
	totalDispatched := 0
	seenProbes := make(map[string]struct{})
	uniqueProbes := make([]string, 0)
	for _, id := range ids {
		srv, err := s.store.GetServer(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "查询服务器失败")
			return
		}
		matchedServers++
		_, dispatched := s.dispatchTraceForServer(ctx, *srv, targetProbe)
		totalDispatched += len(dispatched)
		for _, pid := range dispatched {
			if _, ok := seenProbes[pid]; !ok {
				seenProbes[pid] = struct{}{}
				uniqueProbes = append(uniqueProbes, pid)
			}
		}
	}

	if matchedServers == 0 {
		writeError(w, http.StatusNotFound, "未找到目标服务器")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"serverCount":  matchedServers,
		"dispatched":   totalDispatched,
		"probeNodeIds": uniqueProbes,
	})
}

func normalizeStringIDs(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		if _, exists := seen[clean]; exists {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func (s *Server) handleAdminBatchServers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Lines   string               `json:"lines"`
		Servers []model.ServerTarget `json:"servers"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "批量导入参数格式错误")
		return
	}

	items := make([]model.ServerTarget, 0, len(req.Servers))
	items = append(items, req.Servers...)
	if strings.TrimSpace(req.Lines) != "" {
		items = append(items, parseServerBatchLines(req.Lines)...)
	}
	if len(items) == 0 {
		writeError(w, http.StatusBadRequest, "未解析到有效的服务器记录")
		return
	}

	created, err := s.store.CreateServersBatch(ctx, items)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyConfigUpdated(ctx)
	writeJSON(w, http.StatusCreated, map[string]any{
		"created": created,
		"count":   len(created),
	})
}

func parseServerBatchLines(raw string) []model.ServerTarget {
	lines := strings.Split(raw, "\n")
	out := make([]model.ServerTarget, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		srv := model.ServerTarget{
			TCPPort:     443,
			EnableTCP:   true,
			EnableICMP:  true,
			EnableTrace: true,
			Enabled:     true,
		}
		// Support CSV/TSV format: name,host,port,group OR host:port OR bare host
		sep := ""
		if strings.Contains(line, ",") {
			sep = ","
		} else if strings.Contains(line, "\t") {
			sep = "\t"
		}
		if sep != "" {
			parts := strings.Split(line, sep)
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			if len(parts) >= 2 {
				srv.Name = parts[0]
				hostPart := parts[1]
				if h, p, ok := splitHostPortLoose(hostPart); ok {
					srv.Host = h
					srv.TCPPort = p
				} else {
					srv.Host = hostPart
				}
				if len(parts) >= 3 && parts[2] != "" {
					if p, err := strconv.Atoi(parts[2]); err == nil && p > 0 && p <= 65535 {
						srv.TCPPort = p
					}
				}
				if len(parts) >= 4 {
					srv.GroupName = parts[3]
				}
			}
		} else {
			if h, p, ok := splitHostPortLoose(line); ok {
				srv.Host = h
				srv.TCPPort = p
			} else {
				srv.Host = line
			}
			srv.Name = srv.Host
		}
		if srv.Host != "" {
			if srv.Name == "" {
				srv.Name = srv.Host
			}
			out = append(out, srv)
		}
	}
	return out
}

func splitHostPortLoose(s string) (string, int, bool) {
	s = strings.TrimSpace(s)
	// Handle [ipv6]:port
	if strings.HasPrefix(s, "[") {
		idx := strings.LastIndex(s, "]:")
		if idx > 0 {
			p, err := strconv.Atoi(s[idx+2:])
			if err == nil && p > 0 && p <= 65535 {
				return s[1:idx], p, true
			}
		}
		return "", 0, false
	}
	// Bare IPv6 has multiple colons; skip splitting if > 1 colon.
	if strings.Count(s, ":") != 1 {
		return "", 0, false
	}
	idx := strings.IndexByte(s, ':')
	p, err := strconv.Atoi(s[idx+1:])
	if err != nil || p <= 0 || p > 65535 {
		return "", 0, false
	}
	return strings.TrimSpace(s[:idx]), p, true
}

func (s *Server) handleAdminTriggerTrace(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	srv, err := s.store.GetServer(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到目标服务器")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询服务器失败")
		return
	}

	var req struct {
		ProbeNodeID string `json:"probeNodeId"`
	}
	if r.Body != nil {
		_ = decodeJSONBody(r, &req)
	}
	targetProbe := strings.TrimSpace(req.ProbeNodeID)

	cmdID, dispatched := s.dispatchTraceForServer(ctx, *srv, targetProbe)
	writeJSON(w, http.StatusOK, map[string]any{
		"dispatched":   len(dispatched),
		"probeNodeIds": dispatched,
		"commandId":    cmdID,
	})
}

func (s *Server) dispatchTraceForServer(ctx context.Context, srv model.ServerTarget, targetProbe string) (string, []string) {
	var cmdID string
	var dispatched []string
	if s.hub != nil && targetProbe != model.DefaultCenterNodeID {
		cmdID, dispatched = s.hub.DispatchRunTrace(ctx, srv, targetProbe)
	}

	// Trigger local center traceroute if requested (or when "all"/empty and center is assigned).
	wantCenter := targetProbe == "" || targetProbe == "all" || targetProbe == model.DefaultCenterNodeID
	if wantCenter && len(srv.ProbeNodeIDs) > 0 && targetProbe != model.DefaultCenterNodeID {
		wantCenter = false
		for _, pid := range srv.ProbeNodeIDs {
			if pid == model.DefaultCenterNodeID {
				wantCenter = true
				break
			}
		}
	}
	if wantCenter && s.scheduler != nil {
		if s.scheduler.TriggerLocalTrace(ctx, srv) {
			dispatched = append(dispatched, model.DefaultCenterNodeID)
			if cmdID == "" {
				cmdID = "local-trace-" + strconv.FormatInt(time.Now().UTC().UnixMilli(), 10)
			}
		}
	}

	if dispatched == nil {
		dispatched = []string{}
	}
	return cmdID, dispatched
}

// --- Nodes CRUD + Token Rotation ---

func (s *Server) handleAdminListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.store.ListNodes(r.Context(), "all")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取节点列表失败")
		return
	}
	s.enrichMonitorNodesGeo(nodes)
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func fillNodeFuzzyCoordFromLabel(n *model.MonitorNode) {
	if n == nil {
		return
	}
	// If coordinates are unset (0,0) and the admin specified a city/region label (not empty/auto),
	// automatically resolve fuzzy coordinates offline.
	if n.Latitude == 0 && n.Longitude == 0 && (strings.TrimSpace(n.RegionName) != "" || strings.TrimSpace(n.RegionCode) != "") {
		name := strings.TrimSpace(n.RegionName)
		if name != "自动定位" {
			if fc := geo.ResolveFuzzyCoord(n.RegionCode, "", name); fc.OK {
				if strings.TrimSpace(n.RegionCode) == "" {
					n.RegionCode = fc.RegionCode
				}
				if name == "" {
					n.RegionName = fc.RegionName
				}
				n.Latitude = fc.Latitude
				n.Longitude = fc.Longitude
			}
		}
	}
}

func (s *Server) handleAdminCreateNode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req model.MonitorNode
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "节点参数格式错误")
		return
	}
	fillNodeFuzzyCoordFromLabel(&req)
	node, plainToken, err := s.store.CreateNode(ctx, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"node":  node,
		"token": plainToken,
	})
}

func (s *Server) handleAdminUpdateNode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	var req model.MonitorNode
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "节点参数格式错误")
		return
	}
	req.ID = id
	fillNodeFuzzyCoordFromLabel(&req)
	updated, err := s.store.UpdateNode(ctx, req)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到监控节点")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.enrichMonitorNodeGeo(&updated)
	s.notifyConfigUpdated(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"node": updated})
}

func (s *Server) handleAdminDeleteNode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	if id == model.DefaultCenterNodeID {
		writeError(w, http.StatusBadRequest, "主控本机节点不可删除")
		return
	}
	if s.hub != nil {
		s.hub.DisconnectNode(id)
	}
	if err := s.store.DeleteNode(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "未找到监控节点")
			return
		}
		if errors.Is(err, store.ErrProtectedNode) {
			writeError(w, http.StatusBadRequest, "主控本机节点不可删除")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除节点失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleAdminRotateNodeToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	plainToken, err := s.store.RotateNodeToken(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到监控节点")
		return
	}
	if errors.Is(err, store.ErrProtectedNode) {
		writeError(w, http.StatusBadRequest, "主控本机节点无需令牌")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "重置节点令牌失败")
		return
	}
	if s.hub != nil {
		s.hub.DisconnectNode(id)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":    id,
		"token": plainToken,
	})
}

func (s *Server) handleAdminUninstallNode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	if id == model.DefaultCenterNodeID {
		writeError(w, http.StatusBadRequest, "主控本机节点不可卸载")
		return
	}

	node, err := s.store.GetNode(ctx, id)
	if errors.Is(err, store.ErrNotFound) || node == nil {
		writeError(w, http.StatusNotFound, "未找到监控节点")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询监控节点失败")
		return
	}

	var req struct {
		KeepData   bool `json:"keepData"`
		DeleteNode bool `json:"deleteNode"`
	}
	if r.Body != nil {
		_ = decodeJSONBody(r, &req)
	}

	if s.hub == nil || !s.hub.IsNodeConnected(id) {
		writeError(w, http.StatusConflict, "节点当前处于离线状态，无法下发远程卸载指令，请复制一键卸载代码在被控机执行")
		return
	}

	ack, err := s.hub.DispatchUninstall(ctx, id, req.KeepData)
	if errors.Is(err, hub.ErrNodeNotConnected) {
		writeError(w, http.StatusConflict, "节点当前处于离线状态，无法下发远程卸载指令，请复制一键卸载代码在被控机执行")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "下发远程卸载指令失败: "+err.Error())
		return
	}

	deleted := false
	if ack.Accepted && req.DeleteNode {
		if delErr := s.store.DeleteNode(ctx, id); delErr == nil {
			deleted = true
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"nodeId":      id,
		"commandId":   ack.CommandID,
		"accepted":    ack.Accepted,
		"deleted":     deleted,
		"installType": ack.InstallType,
		"message":     ack.Message,
		"error":       ack.Error,
	})
}

// --- Alerts Rules, Channels & Events ---

func (s *Server) handleAdminListAlertRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListAlertRules(r.Context(), false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取告警规则失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

func (s *Server) handleAdminCreateAlertRule(w http.ResponseWriter, r *http.Request) {
	var req model.AlertRule
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "告警规则参数错误")
		return
	}
	created, err := s.store.CreateAlertRule(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"rule": created})
}

func (s *Server) handleAdminUpdateAlertRule(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req model.AlertRule
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "告警规则参数错误")
		return
	}
	req.ID = id
	updated, err := s.store.UpdateAlertRule(r.Context(), req)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到告警规则")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.alertEngine != nil {
		s.alertEngine.ClearRuleState(id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rule": updated})
}

func (s *Server) handleAdminDeleteAlertRule(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.store.DeleteAlertRule(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "未找到告警规则")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除告警规则失败")
		return
	}
	if s.alertEngine != nil {
		s.alertEngine.ClearRuleState(id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleAdminListAlertChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := s.store.ListAlertChannels(r.Context(), false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取告警渠道失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": channels})
}

func (s *Server) handleAdminCreateAlertChannel(w http.ResponseWriter, r *http.Request) {
	var req model.AlertChannel
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "告警渠道参数错误")
		return
	}
	created, err := s.store.CreateAlertChannel(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"channel": created})
}

func (s *Server) handleAdminUpdateAlertChannel(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req model.AlertChannel
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "告警渠道参数错误")
		return
	}
	req.ID = id
	updated, err := s.store.UpdateAlertChannel(r.Context(), req)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到告警渠道")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channel": updated})
}

func (s *Server) handleAdminDeleteAlertChannel(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.store.DeleteAlertChannel(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "未找到告警渠道")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除告警渠道失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleAdminTestAlertChannel(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	ch, err := s.store.GetAlertChannel(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到告警渠道")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取告警渠道失败")
		return
	}
	if s.alertEngine == nil {
		writeError(w, http.StatusServiceUnavailable, "告警引擎未初始化")
		return
	}
	if err := s.alertEngine.TestChannel(r.Context(), *ch); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "测试通知发送成功",
	})
}

func (s *Server) handleAdminListAlertEvents(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	targetID := strings.TrimSpace(r.URL.Query().Get("targetId"))
	var fromUnix int64
	if rangeStr := strings.TrimSpace(r.URL.Query().Get("range")); rangeStr != "" {
		dur, _ := store.ParseRangeDuration(rangeStr)
		fromUnix = time.Now().UTC().Add(-dur).Unix()
	}

	events, err := s.store.ListAlertEvents(r.Context(), limit, targetID, fromUnix)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询告警历史失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// --- GeoIP Admin ---

func (s *Server) handleAdminGeoStatus(w http.ResponseWriter, r *http.Request) {
	if s.geo == nil {
		writeJSON(w, http.StatusOK, model.GeoDBStatus{
			UsingFallback: true,
			Message:       "GeoIP 引擎未启用",
		})
		return
	}
	writeJSON(w, http.StatusOK, s.geo.Status())
}

func (s *Server) handleAdminGeoDownload(w http.ResponseWriter, r *http.Request) {
	if s.geo == nil {
		writeError(w, http.StatusServiceUnavailable, "GeoIP 引擎未启用")
		return
	}
	var req struct {
		Target string `json:"target"`
	}
	if r.Body != nil {
		_ = decodeJSONBody(r, &req)
	}
	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = "all"
	}
	switch target {
	case "all", "country", "asn", "qqwry":
	default:
		writeError(w, http.StatusBadRequest, "target 参数必须为 all、country、asn 或 qqwry")
		return
	}
	status, err := s.geo.DownloadDatabase(r.Context(), target, nil)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":     false,
			"status": status,
			"error":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": status,
	})
}

func (s *Server) handleAdminGeoUpload(w http.ResponseWriter, r *http.Request) {
	if s.geo == nil {
		writeError(w, http.StatusServiceUnavailable, "GeoIP 引擎未启用")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 210<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "解析上传表单失败: "+err.Error())
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	kind := strings.ToLower(strings.TrimSpace(r.FormValue("kind")))
	if kind != "country" && kind != "asn" && kind != "qqwry" {
		writeError(w, http.StatusBadRequest, "kind 参数必须为 country、asn 或 qqwry")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "缺少上传的数据库文件")
		return
	}
	defer file.Close()

	status, err := s.geo.ImportDatabaseReader(kind, file)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":     false,
			"status": status,
			"error":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": status,
	})
}

// --- Admin Maintenance & Force Refresh ---

func (s *Server) handleAdminClearHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Scope string `json:"scope"`
	}
	if r.Body != nil {
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "请求参数格式错误")
			return
		}
	}

	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = "all"
	}
	switch scope {
	case "all", "metrics", "traces", "alerts", "reports", "host_metrics":
	default:
		writeError(w, http.StatusBadRequest, "scope 参数必须为 all、metrics、traces、host_metrics、alerts 或 reports")
		return
	}

	deleted, err := s.store.ClearHistoricalData(ctx, scope)
	if err != nil {
		if errors.Is(err, store.ErrInvalidHistoryScope) {
			writeError(w, http.StatusBadRequest, "无效的清理范围参数")
			return
		}
		writeError(w, http.StatusInternalServerError, "清理历史监控数据失败")
		return
	}

	if s.alertEngine != nil && (scope == "all" || scope == "alerts") {
		s.alertEngine.ResetAllStates()
	}

	dbStats, _ := s.store.GetDBStats(ctx)
	if s.hub != nil {
		s.hub.BroadcastSSE("probe_update", map[string]any{
			"reason": "history_cleared",
			"scope":  scope,
			"tsUnix": time.Now().UTC().Unix(),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"scope":   scope,
		"deleted": deleted,
		"dbStats": dbStats,
	})
}

func (s *Server) handleAdminCompactDB(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Mode string `json:"mode"`
	}
	if r.Body != nil {
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "请求参数格式错误")
			return
		}
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "incremental"
	}
	if mode != "incremental" && mode != "full" {
		writeError(w, http.StatusBadRequest, "mode 参数必须为 incremental 或 full")
		return
	}

	res, err := s.store.CompactAndCheckpoint(ctx, mode)
	if err != nil {
		if errors.Is(err, store.ErrInvalidCompactMode) {
			writeError(w, http.StatusBadRequest, "无效的数据库整理模式")
			return
		}
		writeError(w, http.StatusInternalServerError, "执行数据库整理与检查点失败")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                   true,
		"mode":                 res.Mode,
		"durationMs":           res.DurationMs,
		"beforeSizeBytes":      res.BeforeSizeBytes,
		"afterSizeBytes":       res.AfterSizeBytes,
		"beforeWalBytes":       res.BeforeWALBytes,
		"afterWalBytes":        res.AfterWALBytes,
		"reclaimedPages":       res.ReclaimedPages,
		"checkpointLogFrames":  res.CheckpointLogFrames,
		"checkpointDoneFrames": res.CheckpointDoneFrames,
		"dbStats":              res.DBStats,
	})
}

func (s *Server) handleAdminRefreshTopology(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	servers, err := s.store.ListServers(ctx, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取服务器列表失败")
		return
	}

	seenProbes := make(map[string]struct{})
	uniqueProbeIDs := make([]string, 0)
	totalRemoteDispatches := 0

	if s.hub != nil {
		for _, srv := range servers {
			_, dispatched := s.hub.DispatchRunTrace(ctx, srv, "all")
			totalRemoteDispatches += len(dispatched)
			for _, pid := range dispatched {
				if _, exists := seenProbes[pid]; !exists {
					seenProbes[pid] = struct{}{}
					uniqueProbeIDs = append(uniqueProbeIDs, pid)
				}
			}
		}
	}

	localTriggered := false
	if s.scheduler != nil {
		_, localTriggered = s.scheduler.ForceRefreshTopology(ctx)
		if localTriggered {
			if _, exists := seenProbes[model.DefaultCenterNodeID]; !exists {
				seenProbes[model.DefaultCenterNodeID] = struct{}{}
				uniqueProbeIDs = append(uniqueProbeIDs, model.DefaultCenterNodeID)
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"serverCount":      len(servers),
		"localTriggered":   localTriggered,
		"remoteDispatched": totalRemoteDispatches,
		"probeNodeIds":     uniqueProbeIDs,
	})
}

func (s *Server) handleAdminRefreshGeo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.geo == nil {
		writeError(w, http.StatusServiceUnavailable, "GeoIP 引擎未启用")
		return
	}

	var req struct {
		Redownload bool `json:"redownload"`
	}
	if r.Body != nil {
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "请求参数格式错误")
			return
		}
	}

	if req.Redownload {
		if _, err := s.geo.DownloadDatabase(ctx, "all", nil); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"ok":        false,
				"error":     err.Error(),
				"geoStatus": s.geo.Status(),
			})
			return
		}
	} else {
		_ = s.geo.Reload()
	}

	centerPublicIP := ""
	if s.scheduler != nil {
		centerPublicIP = s.scheduler.RefreshCenterPublicIP(ctx)
	}

	nodes, err := s.store.ListNodes(ctx, "all")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取监控节点列表失败")
		return
	}
	nodeRegionByID := make(map[string]string, len(nodes))
	publicNodeCount := 0
	for _, n := range nodes {
		regionCode := n.RegionCode
		if network.IsPublicIP(n.PublicIP) {
			publicNodeCount++
			info := s.geo.LookupIP(n.PublicIP)
			if !info.IsPrivate {
				if fc := geo.ResolveFuzzyCoord(info.CountryCode, info.CountryName, info.City); fc.OK {
					if updated, uErr := s.store.UpdateNodeAutoGeo(
						ctx,
						n.ID,
						fc.RegionCode,
						fc.RegionName,
						fc.Latitude,
						fc.Longitude,
						false,
						geo.IsCoarseOrDefaultNodeGeo,
					); uErr == nil && updated {
						regionCode = fc.RegionCode
					}
				}
			}
		}
		nodeRegionByID[n.ID] = regionCode
	}

	updatedTraces, err := s.store.ReenrichTracerouteSnapshots(ctx, s.geo, nodeRegionByID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "回刷历史路由归属数据失败")
		return
	}

	if s.hub != nil {
		s.hub.BroadcastSSE("probe_update", map[string]any{
			"reason": "geo_refreshed",
			"tsUnix": time.Now().UTC().Unix(),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"redownloaded":   req.Redownload,
		"updatedTraces":  updatedTraces,
		"updatedNodes":   publicNodeCount,
		"centerPublicIp": centerPublicIP,
		"geoStatus":      s.geo.Status(),
	})
}

func (s *Server) notifyConfigUpdated(ctx interface{ Done() <-chan struct{} }) {
	bgCtx, cancel := newShortContext()
	defer cancel()
	if s.hub != nil {
		_ = s.hub.BroadcastConfig(bgCtx)
		s.hub.BroadcastSSE("probe_update", map[string]any{
			"reason": "config_updated",
			"tsUnix": time.Now().UTC().Unix(),
		})
	}
	if s.scheduler != nil {
		s.scheduler.NotifyConfigChanged()
	}
}
