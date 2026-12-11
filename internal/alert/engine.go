package alert

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"owncore.ping/internal/model"
	"owncore.ping/internal/protocol"
	"owncore.ping/internal/store"
)

type stateKey struct {
	RuleID      string
	TargetID    string
	ProbeNodeID string
}

type ruleState struct {
	Hits             int
	Firing           bool
	LastNotifiedUnix int64
}

type pathKey struct {
	ServerID    string
	ProbeNodeID string
}

// Engine evaluates incoming network probe samples, traceroutes, host metrics, and node status
// transitions against configured AlertRules with consecutive-hit debounce, cooldown, recovery
// notification, and historical replay suppression.
type Engine struct {
	store        *store.Store
	notifier     *Notifier
	onEvent      func(model.AlertEvent)
	syncDispatch bool
	nowFunc      func() time.Time

	mu        sync.Mutex
	states    map[stateKey]*ruleState
	lastPaths map[pathKey]string
}

// NewEngine constructs an alert evaluation engine backed by store.
func NewEngine(st *store.Store, onEvent func(model.AlertEvent)) *Engine {
	siteName := "OwnCore.Ping"
	if st != nil {
		if settings, err := st.GetSettings(context.Background()); err == nil && settings.SiteName != "" {
			siteName = settings.SiteName
		}
	}
	return &Engine{
		store:     st,
		notifier:  NewNotifier(nil, siteName),
		onEvent:   onEvent,
		nowFunc:   func() time.Time { return time.Now().UTC() },
		states:    make(map[stateKey]*ruleState),
		lastPaths: make(map[pathKey]string),
	}
}

// SetHTTPClient overrides the HTTP client used by channel notifiers (useful in tests).
func (e *Engine) SetHTTPClient(c *http.Client) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.notifier.client = c
}

// SetSyncDispatch controls whether channel notifications run synchronously (for tests) or async.
func (e *Engine) SetSyncDispatch(syncMode bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.syncDispatch = syncMode
}

// SetNowFunc overrides wall-clock time for deterministic unit testing.
func (e *Engine) SetNowFunc(fn func() time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if fn != nil {
		e.nowFunc = fn
	}
}

// SetSiteName updates the display site name included in outbound alert notifications.
func (e *Engine) SetSiteName(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.notifier.SetSiteName(name)
}

// ClearRuleState drops stateful debounce counters when a rule is deleted or edited.
func (e *Engine) ClearRuleState(ruleID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k := range e.states {
		if k.RuleID == ruleID {
			delete(e.states, k)
		}
	}
}

// ClearTargetStates drops stateful debounce counters and cached route signatures for deleted targets.
func (e *Engine) ClearTargetStates(targetIDs ...string) {
	if e == nil || len(targetIDs) == 0 {
		return
	}
	dropSet := make(map[string]struct{}, len(targetIDs))
	for _, id := range targetIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			dropSet[id] = struct{}{}
		}
	}
	if len(dropSet) == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for k := range e.states {
		if _, ok := dropSet[k.TargetID]; ok {
			delete(e.states, k)
		}
	}
	for k := range e.lastPaths {
		if _, ok := dropSet[k.ServerID]; ok {
			delete(e.lastPaths, k)
		}
	}
}

// ResetAllStates clears all in-memory alert debounce counters and cached route signatures,
// used when historical alert or monitoring data is cleared.
func (e *Engine) ResetAllStates() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.states = make(map[stateKey]*ruleState)
	e.lastPaths = make(map[pathKey]string)
}

// TestChannel sends a zero-emoji test alert through ch synchronously.
func (e *Engine) TestChannel(ctx context.Context, ch model.AlertChannel) error {
	now := e.nowFunc().UTC()
	ev := model.AlertEvent{
		RuleName:      "渠道连通性测试",
		TargetName:    "OwnCore.Ping 主控中心",
		ProbeNodeName: "主控本机",
		EventType:     "test",
		Severity:      model.SeverityInfo,
		Title:         fmt.Sprintf("告警渠道测试通知 (%s)", ch.Name),
		Detail:        "这是一条来自 OwnCore.Ping 管理后台的测试消息，用于验证通知渠道配置是否生效。",
		TsUnix:        now.Unix(),
		Timestamp:     now.Format(time.RFC3339),
	}
	return e.notifier.Send(ctx, ch, ev)
}

// SendCustomNotification sends a custom event (such as a scheduled window report) synchronously
// to every enabled alert channel matching channelIDs. It attempts all matched channels and
// returns the number of successful deliveries together with any joined errors.
func (e *Engine) SendCustomNotification(ctx context.Context, channelIDs []string, ev model.AlertEvent) (sentCount int, err error) {
	if e == nil || e.store == nil || e.notifier == nil {
		return 0, errors.New("alert engine is not initialized")
	}
	if len(channelIDs) == 0 {
		return 0, nil
	}

	e.mu.Lock()
	nowFn := e.nowFunc
	e.mu.Unlock()
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	if ev.TsUnix == 0 {
		ev.TsUnix = nowFn().UTC().Unix()
	}
	if ev.Timestamp == "" {
		ev.Timestamp = time.Unix(ev.TsUnix, 0).UTC().Format(time.RFC3339)
	}

	enabledChannels, err := e.store.ListAlertChannels(ctx, true)
	if err != nil {
		return 0, err
	}
	chMap := make(map[string]model.AlertChannel, len(enabledChannels))
	for _, ch := range enabledChannels {
		if ch.Enabled {
			chMap[ch.ID] = ch
		}
	}

	seen := make(map[string]struct{}, len(channelIDs))
	var errs []error
	for _, rawID := range channelIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}

		ch, ok := chMap[id]
		if !ok || !ch.Enabled {
			continue
		}
		if sendErr := e.notifier.Send(ctx, ch, ev); sendErr != nil {
			errs = append(errs, fmt.Errorf("%s (%s): %w", ch.Name, ch.ChannelType, sendErr))
			continue
		}
		sentCount++
	}
	return sentCount, errors.Join(errs...)
}

// EvaluateProbeBatch evaluates all realtime samples and traces in a ProbeBatch.
// Historical replayed batches (batch.Historical == true) are strictly suppressed to prevent alert storms.
func (e *Engine) EvaluateProbeBatch(ctx context.Context, probe model.MonitorNode, batch protocol.ProbeBatch) {
	if batch.Historical || e.store == nil {
		return
	}
	rules, channels, err := e.loadRulesAndChannels(ctx)
	if err != nil || len(rules) == 0 {
		return
	}

	servers, err := e.store.ListServers(ctx, false)
	if err != nil {
		return
	}
	serverMap := make(map[string]model.ServerTarget, len(servers))
	for _, srv := range servers {
		serverMap[srv.ID] = srv
	}

	for _, smp := range batch.Samples {
		srv, ok := serverMap[smp.ServerID]
		if !ok {
			continue
		}
		e.evalSampleWithRules(ctx, srv, probe, smp, rules, channels)
	}
	for _, tr := range batch.Traces {
		srv, ok := serverMap[tr.ServerID]
		if !ok {
			continue
		}
		e.evalTraceWithRules(ctx, srv, probe, tr, rules, channels)
	}
}

// EvaluateSample evaluates a single realtime probe sample (no-op when historical == true).
func (e *Engine) EvaluateSample(ctx context.Context, srv model.ServerTarget, probe model.MonitorNode, sample model.ProbeSample, historical bool) {
	if historical || e.store == nil {
		return
	}
	rules, channels, err := e.loadRulesAndChannels(ctx)
	if err != nil || len(rules) == 0 {
		return
	}
	e.evalSampleWithRules(ctx, srv, probe, sample, rules, channels)
}

// EvaluateTrace evaluates a single realtime traceroute snapshot (no-op when historical == true).
func (e *Engine) EvaluateTrace(ctx context.Context, srv model.ServerTarget, probe model.MonitorNode, snap model.TracerouteSnapshot, historical bool) {
	if historical || e.store == nil {
		return
	}
	rules, channels, err := e.loadRulesAndChannels(ctx)
	if err != nil || len(rules) == 0 {
		return
	}
	e.evalTraceWithRules(ctx, srv, probe, snap, rules, channels)
}

// EvaluateHostMetric evaluates CPU, memory, and disk usage rules for a target Agent node.
func (e *Engine) EvaluateHostMetric(ctx context.Context, node model.MonitorNode, metric model.HostMetric) {
	if e.store == nil {
		return
	}
	rules, channels, err := e.loadRulesAndChannels(ctx)
	if err != nil || len(rules) == 0 {
		return
	}

	memPct := 0.0
	if metric.MemTotal > 0 {
		memPct = (float64(metric.MemUsed) / float64(metric.MemTotal)) * 100.0
	}
	diskPct := 0.0
	if metric.DiskTotal > 0 {
		diskPct = (float64(metric.DiskUsed) / float64(metric.DiskTotal)) * 100.0
	}

	for _, rule := range rules {
		switch rule.RuleType {
		case model.AlertRuleCPU:
			if !matchNodeScope(rule.Scope, node.ID, false) {
				continue
			}
			triggered := metric.CPUPct >= rule.Threshold
			e.processCondition(ctx, rule, channels, condEval{
				targetID:       node.ID,
				targetName:     node.Name,
				probeID:        node.ID,
				probeName:      node.Name,
				triggered:      triggered,
				severity:       model.SeverityWarn,
				title:          fmt.Sprintf("主机 %s CPU 使用率超限", node.Name),
				detail:         fmt.Sprintf("当前 CPU 使用率 %.1f%%，超过阈值 %.1f%%（Load: %.2f / %.2f / %.2f）。", metric.CPUPct, rule.Threshold, metric.Load1, metric.Load5, metric.Load15),
				recoveryTitle:  fmt.Sprintf("主机 %s CPU 使用率已恢复正常", node.Name),
				recoveryDetail: fmt.Sprintf("当前 CPU 使用率已降至 %.1f%%（阈值 %.1f%%）。", metric.CPUPct, rule.Threshold),
				metricValue:    metric.CPUPct,
			})

		case model.AlertRuleMem:
			if !matchNodeScope(rule.Scope, node.ID, false) {
				continue
			}
			triggered := metric.MemTotal > 0 && memPct >= rule.Threshold
			e.processCondition(ctx, rule, channels, condEval{
				targetID:       node.ID,
				targetName:     node.Name,
				probeID:        node.ID,
				probeName:      node.Name,
				triggered:      triggered,
				severity:       model.SeverityWarn,
				title:          fmt.Sprintf("主机 %s 内存使用率超限", node.Name),
				detail:         fmt.Sprintf("当前内存使用率 %.1f%%，超过阈值 %.1f%%。", memPct, rule.Threshold),
				recoveryTitle:  fmt.Sprintf("主机 %s 内存使用率已恢复正常", node.Name),
				recoveryDetail: fmt.Sprintf("当前内存使用率已降至 %.1f%%（阈值 %.1f%%）。", memPct, rule.Threshold),
				metricValue:    memPct,
			})

		case model.AlertRuleDisk:
			if !matchNodeScope(rule.Scope, node.ID, false) {
				continue
			}
			triggered := metric.DiskTotal > 0 && diskPct >= rule.Threshold
			e.processCondition(ctx, rule, channels, condEval{
				targetID:       node.ID,
				targetName:     node.Name,
				probeID:        node.ID,
				probeName:      node.Name,
				triggered:      triggered,
				severity:       model.SeverityWarn,
				title:          fmt.Sprintf("主机 %s 磁盘使用率超限", node.Name),
				detail:         fmt.Sprintf("当前磁盘使用率 %.1f%%，超过阈值 %.1f%%。", diskPct, rule.Threshold),
				recoveryTitle:  fmt.Sprintf("主机 %s 磁盘使用率已恢复正常", node.Name),
				recoveryDetail: fmt.Sprintf("当前磁盘使用率已降至 %.1f%%（阈值 %.1f%%）。", diskPct, rule.Threshold),
				metricValue:    diskPct,
			})
		}
	}
}

// EvaluateNodeStatus evaluates node_offline rules when a Probe/Agent connects or goes stale offline.
func (e *Engine) EvaluateNodeStatus(ctx context.Context, node model.MonitorNode, online bool) {
	if e.store == nil || node.ID == model.DefaultCenterNodeID {
		return
	}
	rules, channels, err := e.loadRulesAndChannels(ctx)
	if err != nil || len(rules) == 0 {
		return
	}

	for _, rule := range rules {
		if rule.RuleType != model.AlertRuleNodeOffline {
			continue
		}
		if !matchNodeScope(rule.Scope, node.ID, true) {
			continue
		}
		val := 0.0
		if !online {
			val = 1.0
		}
		e.processCondition(ctx, rule, channels, condEval{
			targetID:       node.ID,
			targetName:     node.Name,
			probeID:        node.ID,
			probeName:      node.Name,
			triggered:      !online,
			severity:       model.SeverityCritical,
			title:          fmt.Sprintf("节点 %s 已离线", node.Name),
			detail:         fmt.Sprintf("节点 %s（角色: %s，地区: %s）心跳超时或连接断开。", node.Name, node.Role, firstNonEmpty(node.RegionName, node.RegionCode, "未知")),
			recoveryTitle:  fmt.Sprintf("节点 %s 已重新上线", node.Name),
			recoveryDetail: fmt.Sprintf("节点 %s（角色: %s）已恢复与主控中心的连接。", node.Name, node.Role),
			metricValue:    val,
		})
	}
}

func (e *Engine) evalSampleWithRules(
	ctx context.Context,
	srv model.ServerTarget,
	probe model.MonitorNode,
	sample model.ProbeSample,
	rules []model.AlertRule,
	channels map[string]model.AlertChannel,
) {
	for _, rule := range rules {
		switch rule.RuleType {
		case model.AlertRuleOutage:
			if !matchServerScope(rule.Scope, srv, probe.ID) {
				continue
			}
			triggered := !sample.Reachable
			errSuffix := ""
			if sample.ErrorMsg != "" {
				errSuffix = "；原因: " + sample.ErrorMsg
			}
			e.processCondition(ctx, rule, channels, condEval{
				targetID:       srv.ID,
				targetName:     srv.Name,
				probeID:        probe.ID,
				probeName:      probe.Name,
				triggered:      triggered,
				severity:       model.SeverityCritical,
				title:          fmt.Sprintf("服务器 %s 探测不可达", srv.Name),
				detail:         fmt.Sprintf("探针 %s 探测目标 %s 连续不可达%s。", probe.Name, srv.Name, errSuffix),
				recoveryTitle:  fmt.Sprintf("服务器 %s 已恢复可达", srv.Name),
				recoveryDetail: fmt.Sprintf("探针 %s 探测目标 %s 已恢复正常，当前延迟 %.1f ms。", probe.Name, srv.Name, sample.EffectiveMs),
				metricValue:    sample.EffectiveLossPct,
			})

		case model.AlertRuleLatency:
			if !matchServerScope(rule.Scope, srv, probe.ID) {
				continue
			}
			triggered := sample.Reachable && sample.EffectiveMs >= rule.Threshold && rule.Threshold > 0
			e.processCondition(ctx, rule, channels, condEval{
				targetID:       srv.ID,
				targetName:     srv.Name,
				probeID:        probe.ID,
				probeName:      probe.Name,
				triggered:      triggered,
				severity:       model.SeverityWarn,
				title:          fmt.Sprintf("服务器 %s 延迟过高", srv.Name),
				detail:         fmt.Sprintf("探针 %s 测得目标 %s 延迟 %.1f ms，超过阈值 %.1f ms。", probe.Name, srv.Name, sample.EffectiveMs, rule.Threshold),
				recoveryTitle:  fmt.Sprintf("服务器 %s 延迟已恢复正常", srv.Name),
				recoveryDetail: fmt.Sprintf("探针 %s 测得目标 %s 当前延迟 %.1f ms，已回落至阈值 %.1f ms 以下。", probe.Name, srv.Name, sample.EffectiveMs, rule.Threshold),
				metricValue:    sample.EffectiveMs,
			})

		case model.AlertRuleLoss:
			if !matchServerScope(rule.Scope, srv, probe.ID) {
				continue
			}
			triggered := sample.EffectiveLossPct >= rule.Threshold && rule.Threshold > 0
			e.processCondition(ctx, rule, channels, condEval{
				targetID:       srv.ID,
				targetName:     srv.Name,
				probeID:        probe.ID,
				probeName:      probe.Name,
				triggered:      triggered,
				severity:       model.SeverityWarn,
				title:          fmt.Sprintf("服务器 %s 丢包率过高", srv.Name),
				detail:         fmt.Sprintf("探针 %s 测得目标 %s 丢包率 %.1f%%，超过阈值 %.1f%%。", probe.Name, srv.Name, sample.EffectiveLossPct, rule.Threshold),
				recoveryTitle:  fmt.Sprintf("服务器 %s 丢包率已恢复正常", srv.Name),
				recoveryDetail: fmt.Sprintf("探针 %s 测得目标 %s 当前丢包率 %.1f%%（阈值 %.1f%%）。", probe.Name, srv.Name, sample.EffectiveLossPct, rule.Threshold),
				metricValue:    sample.EffectiveLossPct,
			})
		}
	}
}

func (e *Engine) evalTraceWithRules(
	ctx context.Context,
	srv model.ServerTarget,
	probe model.MonitorNode,
	snap model.TracerouteSnapshot,
	rules []model.AlertRule,
	channels map[string]model.AlertChannel,
) {
	pk := pathKey{ServerID: srv.ID, ProbeNodeID: probe.ID}
	e.mu.Lock()
	prevSig := e.lastPaths[pk]
	if snap.PathSignature != "" {
		e.lastPaths[pk] = snap.PathSignature
	}
	e.mu.Unlock()

	drifted := prevSig != "" && snap.PathSignature != "" && prevSig != snap.PathSignature

	for _, rule := range rules {
		switch rule.RuleType {
		case model.AlertRuleRouteDrift:
			if !matchServerScope(rule.Scope, srv, probe.ID) {
				continue
			}
			e.processCondition(ctx, rule, channels, condEval{
				targetID:    srv.ID,
				targetName:  srv.Name,
				probeID:     probe.ID,
				probeName:   probe.Name,
				triggered:   drifted,
				oneShot:     true,
				severity:    model.SeverityWarn,
				title:       fmt.Sprintf("服务器 %s 发生路由路径漂移", srv.Name),
				detail:      fmt.Sprintf("探针 %s 检测到目标 %s 路由签名由 [%s] 变更为 [%s]。", probe.Name, srv.Name, prevSig, snap.PathSignature),
				metricValue: float64(snap.HopCount),
			})

		case model.AlertRuleDetour:
			if !matchServerScope(rule.Scope, srv, probe.ID) {
				continue
			}
			reason := firstNonEmpty(snap.DetourReason, "检测到跨洲绕路")
			e.processCondition(ctx, rule, channels, condEval{
				targetID:       srv.ID,
				targetName:     srv.Name,
				probeID:        probe.ID,
				probeName:      probe.Name,
				triggered:      snap.IsDetour,
				severity:       model.SeverityWarn,
				title:          fmt.Sprintf("服务器 %s 触发绕路告警", srv.Name),
				detail:         fmt.Sprintf("探针 %s 检测到目标 %s 存在路由绕行：%s（路径: %s）。", probe.Name, srv.Name, reason, strings.Join(snap.CountryPath, " -> ")),
				recoveryTitle:  fmt.Sprintf("服务器 %s 绕路状态已解除", srv.Name),
				recoveryDetail: fmt.Sprintf("探针 %s 检测到目标 %s 路由已恢复直连（路径: %s）。", probe.Name, srv.Name, strings.Join(snap.CountryPath, " -> ")),
				metricValue:    float64(snap.HopCount),
			})
		}
	}
}

type condEval struct {
	targetID       string
	targetName     string
	probeID        string
	probeName      string
	triggered      bool
	oneShot        bool
	severity       string
	title          string
	detail         string
	recoveryTitle  string
	recoveryDetail string
	metricValue    float64
}

func (e *Engine) processCondition(
	ctx context.Context,
	rule model.AlertRule,
	channels map[string]model.AlertChannel,
	ev condEval,
) {
	now := e.nowFunc().UTC()
	nowUnix := now.Unix()
	needed := rule.Consecutive
	if needed < 1 {
		needed = 1
	}

	key := stateKey{
		RuleID:      rule.ID,
		TargetID:    ev.targetID,
		ProbeNodeID: ev.probeID,
	}

	var toEmit *model.AlertEvent

	e.mu.Lock()
	st := e.states[key]
	if st == nil {
		st = &ruleState{}
		e.states[key] = st
	}

	if ev.triggered {
		st.Hits++
		if st.Hits >= needed {
			canNotify := false
			if !st.Firing {
				if st.LastNotifiedUnix == 0 || rule.CooldownSec <= 0 || nowUnix-st.LastNotifiedUnix >= int64(rule.CooldownSec) {
					canNotify = true
				}
			} else if rule.CooldownSec > 0 && nowUnix-st.LastNotifiedUnix >= int64(rule.CooldownSec) {
				canNotify = true
			}

			if canNotify {
				st.LastNotifiedUnix = nowUnix
				if ev.oneShot {
					st.Hits = 0
					st.Firing = false
				} else {
					st.Firing = true
				}
				toEmit = &model.AlertEvent{
					RuleID:        rule.ID,
					RuleName:      rule.Name,
					TargetID:      ev.targetID,
					TargetName:    ev.targetName,
					ProbeNodeID:   ev.probeID,
					ProbeNodeName: ev.probeName,
					EventType:     rule.RuleType,
					Severity:      ev.severity,
					Title:         ev.title,
					Detail:        ev.detail,
					MetricValue:   ev.metricValue,
					TsUnix:        nowUnix,
					Timestamp:     now.Format(time.RFC3339),
				}
			} else if !ev.oneShot {
				st.Firing = true
			}
		}
	} else {
		wasFiring := st.Firing
		st.Hits = 0
		st.Firing = false
		if wasFiring && rule.NotifyRecovery && ev.recoveryTitle != "" {
			toEmit = &model.AlertEvent{
				RuleID:        rule.ID,
				RuleName:      rule.Name,
				TargetID:      ev.targetID,
				TargetName:    ev.targetName,
				ProbeNodeID:   ev.probeID,
				ProbeNodeName: ev.probeName,
				EventType:     rule.RuleType,
				Severity:      model.SeverityResolved,
				Title:         ev.recoveryTitle,
				Detail:        ev.recoveryDetail,
				MetricValue:   ev.metricValue,
				TsUnix:        nowUnix,
				Timestamp:     now.Format(time.RFC3339),
			}
		}
	}
	syncMode := e.syncDispatch
	e.mu.Unlock()

	if toEmit == nil {
		return
	}

	saved, err := e.store.InsertAlertEvent(ctx, *toEmit)
	if err != nil {
		log.Printf("[alert] persist alert event failed: %v", err)
		saved = *toEmit
	}
	if e.onEvent != nil {
		e.onEvent(saved)
	}

	var targets []model.AlertChannel
	for _, chID := range rule.ChannelIDs {
		if ch, ok := channels[chID]; ok && ch.Enabled {
			targets = append(targets, ch)
		}
	}
	if len(targets) == 0 {
		return
	}

	sendAll := func() {
		sendCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		for _, ch := range targets {
			if err := e.notifier.Send(sendCtx, ch, saved); err != nil {
				log.Printf("[alert] channel %s (%s) delivery failed: %v", ch.Name, ch.ChannelType, err)
			}
		}
	}

	if syncMode {
		sendAll()
	} else {
		go sendAll()
	}
}

func (e *Engine) loadRulesAndChannels(ctx context.Context) ([]model.AlertRule, map[string]model.AlertChannel, error) {
	rules, err := e.store.ListAlertRules(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	if len(rules) == 0 {
		return nil, nil, nil
	}
	chList, err := e.store.ListAlertChannels(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	chMap := make(map[string]model.AlertChannel, len(chList))
	for _, ch := range chList {
		chMap[ch.ID] = ch
	}
	return rules, chMap, nil
}

func matchServerScope(scope model.AlertScope, srv model.ServerTarget, probeID string) bool {
	if len(scope.ServerIDs) > 0 && !containsStr(scope.ServerIDs, srv.ID) {
		return false
	}
	if len(scope.Groups) > 0 && !containsStrFold(scope.Groups, srv.GroupName) {
		return false
	}
	if len(scope.ProbeNodeIDs) > 0 && !containsStr(scope.ProbeNodeIDs, probeID) {
		return false
	}
	return true
}

func matchNodeScope(scope model.AlertScope, nodeID string, includeProbeIDs bool) bool {
	hasAgent := len(scope.AgentNodeIDs) > 0
	hasProbe := includeProbeIDs && len(scope.ProbeNodeIDs) > 0
	if !hasAgent && !hasProbe {
		return true
	}
	if hasAgent && containsStr(scope.AgentNodeIDs, nodeID) {
		return true
	}
	if hasProbe && containsStr(scope.ProbeNodeIDs, nodeID) {
		return true
	}
	return false
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func containsStrFold(list []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, s := range list {
		if strings.EqualFold(strings.TrimSpace(s), target) {
			return true
		}
	}
	return false
}
