package alert

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"owncore.ping/internal/model"
	"owncore.ping/internal/protocol"
	"owncore.ping/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestAlertDebounceCooldownRecoveryAndHistoricalSuppression(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "Tokyo-01",
		GroupName: "Prod",
		Host:      "jp1.example.com",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}

	var mu sync.Mutex
	var delivered []string
	mockClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			delivered = append(delivered, string(b))
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	ch, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name:        "Primary Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://hooks.example.test/alert"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}

	_, err = st.CreateAlertRule(ctx, model.AlertRule{
		Name:           "Outage 3-hit",
		RuleType:       model.AlertRuleOutage,
		Scope:          model.AlertScope{ServerIDs: []string{srv.ID}},
		Consecutive:    3,
		CooldownSec:    300,
		ChannelIDs:     []string{ch.ID},
		NotifyRecovery: true,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}

	var events []model.AlertEvent
	eng := NewEngine(st, func(ev model.AlertEvent) {
		events = append(events, ev)
	})
	eng.SetHTTPClient(mockClient)
	eng.SetSyncDispatch(true)

	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	eng.SetNowFunc(func() time.Time { return now })

	probe := model.MonitorNode{ID: "probe-hk", Name: "HongKong-Probe", Role: model.RoleProbe}

	// 1. Historical replay batch with unreachable samples must NEVER fire alerts.
	eng.EvaluateProbeBatch(ctx, probe, protocol.ProbeBatch{
		BatchID:    "hist-1",
		NodeID:     probe.ID,
		Historical: true,
		Samples: []model.ProbeSample{
			{ServerID: srv.ID, ProbeNodeID: probe.ID, Reachable: false, EffectiveLossPct: 100},
			{ServerID: srv.ID, ProbeNodeID: probe.ID, Reachable: false, EffectiveLossPct: 100},
			{ServerID: srv.ID, ProbeNodeID: probe.ID, Reachable: false, EffectiveLossPct: 100},
		},
	})
	if len(events) != 0 {
		t.Fatalf("expected 0 events for historical replay, got %d", len(events))
	}

	// 2. Two consecutive realtime failures -> below threshold (3), no alert yet.
	downSample := model.ProbeSample{ServerID: srv.ID, ProbeNodeID: probe.ID, Reachable: false, EffectiveLossPct: 100, ErrorMsg: "timeout"}
	eng.EvaluateSample(ctx, srv, probe, downSample, false)
	eng.EvaluateSample(ctx, srv, probe, downSample, false)
	if len(events) != 0 {
		t.Fatalf("expected 0 events after 2 failures, got %d", len(events))
	}

	// 3. Third consecutive failure -> fires critical outage alert.
	eng.EvaluateSample(ctx, srv, probe, downSample, false)
	if len(events) != 1 || events[0].Severity != model.SeverityCritical {
		t.Fatalf("expected 1 critical event on 3rd failure, got %+v", events)
	}

	// 4. Fourth failure within cooldown (60s < 300s) -> suppressed.
	now = now.Add(60 * time.Second)
	eng.EvaluateSample(ctx, srv, probe, downSample, false)
	if len(events) != 1 {
		t.Fatalf("expected cooldown suppression, got %d events", len(events))
	}

	// 5. Failure after cooldown (310s >= 300s) -> re-notifies.
	now = now.Add(250 * time.Second)
	eng.EvaluateSample(ctx, srv, probe, downSample, false)
	if len(events) != 2 {
		t.Fatalf("expected re-notification after cooldown, got %d events", len(events))
	}

	// 6. Recovery -> emits resolved event.
	now = now.Add(15 * time.Second)
	okSample := model.ProbeSample{ServerID: srv.ID, ProbeNodeID: probe.ID, Reachable: true, EffectiveMs: 32.5}
	eng.EvaluateSample(ctx, srv, probe, okSample, false)
	if len(events) != 3 || events[2].Severity != model.SeverityResolved {
		t.Fatalf("expected resolved event on recovery, got %+v", events)
	}

	// 7. Subsequent healthy sample does NOT emit duplicate resolved events.
	eng.EvaluateSample(ctx, srv, probe, okSample, false)
	if len(events) != 3 {
		t.Fatalf("expected no duplicate resolved event, got %d", len(events))
	}

	mu.Lock()
	defer mu.Unlock()
	if len(delivered) != 3 {
		t.Fatalf("expected 3 webhook deliveries, got %d", len(delivered))
	}
}

func TestAlertAllRuleTypes(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "US-West",
		GroupName: "Edge",
		Host:      "usw.example.com",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}

	rulesToCreate := []model.AlertRule{
		{Name: "High Latency", RuleType: model.AlertRuleLatency, Threshold: 150, Consecutive: 1, CooldownSec: 60, NotifyRecovery: true, Enabled: true},
		{Name: "High Loss", RuleType: model.AlertRuleLoss, Threshold: 10, Consecutive: 1, CooldownSec: 60, NotifyRecovery: true, Enabled: true},
		{Name: "Route Drift", RuleType: model.AlertRuleRouteDrift, Consecutive: 1, CooldownSec: 60, Enabled: true},
		{Name: "Detour", RuleType: model.AlertRuleDetour, Consecutive: 1, CooldownSec: 60, NotifyRecovery: true, Enabled: true},
		{Name: "Node Offline", RuleType: model.AlertRuleNodeOffline, Consecutive: 1, CooldownSec: 60, NotifyRecovery: true, Enabled: true},
		{Name: "High CPU", RuleType: model.AlertRuleCPU, Threshold: 85, Consecutive: 1, CooldownSec: 60, NotifyRecovery: true, Enabled: true},
		{Name: "High Mem", RuleType: model.AlertRuleMem, Threshold: 80, Consecutive: 1, CooldownSec: 60, NotifyRecovery: true, Enabled: true},
		{Name: "High Disk", RuleType: model.AlertRuleDisk, Threshold: 90, Consecutive: 1, CooldownSec: 60, NotifyRecovery: true, Enabled: true},
	}
	for _, r := range rulesToCreate {
		if _, err := st.CreateAlertRule(ctx, r); err != nil {
			t.Fatalf("create rule %s: %v", r.Name, err)
		}
	}

	var events []model.AlertEvent
	eng := NewEngine(st, func(ev model.AlertEvent) {
		events = append(events, ev)
	})
	eng.SetSyncDispatch(true)

	probe := model.MonitorNode{ID: "probe-1", Name: "Shanghai-CT", Role: model.RoleProbe, RegionCode: "CN", RegionName: "中国"}
	agent := model.MonitorNode{ID: "agent-1", Name: "US-Host-01", Role: model.RoleAgent, RegionCode: "US", RegionName: "美国"}

	// Latency + Loss
	eng.EvaluateSample(ctx, srv, probe, model.ProbeSample{
		ServerID:         srv.ID,
		ProbeNodeID:      probe.ID,
		Reachable:        true,
		EffectiveMs:      220,
		EffectiveLossPct: 25,
	}, false)

	// Trace 1 baseline + Trace 2 drift & detour
	eng.EvaluateTrace(ctx, srv, probe, model.TracerouteSnapshot{
		ServerID:      srv.ID,
		ProbeNodeID:   probe.ID,
		CountryPath:   []string{"CN", "US"},
		PathSignature: "CN->US|CN2 GIA",
		IsDetour:      false,
	}, false)
	eng.EvaluateTrace(ctx, srv, probe, model.TracerouteSnapshot{
		ServerID:      srv.ID,
		ProbeNodeID:   probe.ID,
		CountryPath:   []string{"CN", "DE", "US"},
		PathSignature: "CN->DE->US|163",
		IsDetour:      true,
		DetourReason:  "经欧洲绕行北美",
	}, false)

	// Host metrics (CPU 91%, Mem 85%, Disk 95%)
	eng.EvaluateHostMetric(ctx, agent, model.HostMetric{
		NodeID:    agent.ID,
		CPUPct:    91.5,
		MemUsed:   850,
		MemTotal:  1000,
		DiskUsed:  950,
		DiskTotal: 1000,
	})

	// Node offline + online recovery
	eng.EvaluateNodeStatus(ctx, agent, false)
	eng.EvaluateNodeStatus(ctx, agent, true)

	seenTypes := make(map[string]int)
	for _, ev := range events {
		seenTypes[ev.EventType+":"+ev.Severity]++
	}
	expected := []string{
		"latency:warn",
		"loss:warn",
		"route_drift:warn",
		"detour:warn",
		"cpu:warn",
		"mem:warn",
		"disk:warn",
		"node_offline:critical",
		"node_offline:resolved",
	}
	for _, key := range expected {
		if seenTypes[key] != 1 {
			t.Errorf("expected event %q once, got map=%v", key, seenTypes)
		}
	}
}

func TestAllSixNotifiers(t *testing.T) {
	ctx := context.Background()

	type capturedReq struct {
		URL     string
		Headers http.Header
		Body    string
	}
	var mu sync.Mutex
	var captured []capturedReq

	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			captured = append(captured, capturedReq{
				URL:     req.URL.String(),
				Headers: req.Header.Clone(),
				Body:    string(b),
			})
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"code":0,"errcode":0}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	notifier := NewNotifier(client, "OwnCore.Ping")
	ev := model.AlertEvent{
		RuleName:      "高延迟告警",
		TargetName:    "SG-Node-01",
		ProbeNodeName: "上海电信",
		EventType:     model.AlertRuleLatency,
		Severity:      model.SeverityWarn,
		Title:         "服务器 SG-Node-01 延迟过高",
		Detail:        "当前延迟 215.4 ms (阈值 150.0 ms)",
		MetricValue:   215.4,
		TsUnix:        1764500000,
	}

	// 1. Webhook with custom template and custom header
	err := notifier.Send(ctx, model.AlertChannel{
		Name:        "Custom Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config: map[string]any{
			"url":          "https://webhook.example.test/notify",
			"headers":      map[string]any{"X-Auth-Key": "secret-header-val"},
			"bodyTemplate": `{"msg":{{json .Title}},"site":{{json .SiteName}}}`,
		},
	}, ev)
	if err != nil {
		t.Fatalf("webhook send failed: %v", err)
	}

	// 2. Telegram with custom apiBase
	err = notifier.Send(ctx, model.AlertChannel{
		Name:        "TG Bot",
		ChannelType: model.AlertChannelTelegram,
		Config: map[string]any{
			"botToken": "123456:ABC",
			"chatId":   "-100999",
			"apiBase":  "https://tg-proxy.example.test",
		},
	}, ev)
	if err != nil {
		t.Fatalf("telegram send failed: %v", err)
	}

	// 3. Feishu with HMAC sign
	err = notifier.Send(ctx, model.AlertChannel{
		Name:        "Feishu",
		ChannelType: model.AlertChannelFeishu,
		Config: map[string]any{
			"webhookUrl": "https://open.feishu.example.test/hook/abc",
			"secret":     "feishu-sec",
		},
	}, ev)
	if err != nil {
		t.Fatalf("feishu send failed: %v", err)
	}

	// 4. DingTalk with HMAC sign
	err = notifier.Send(ctx, model.AlertChannel{
		Name:        "DingTalk",
		ChannelType: model.AlertChannelDingTalk,
		Config: map[string]any{
			"webhookUrl": "https://oapi.dingtalk.example.test/robot/send?access_token=tok",
			"secret":     "SEC123456",
		},
	}, ev)
	if err != nil {
		t.Fatalf("dingtalk send failed: %v", err)
	}

	// 5. WeCom
	err = notifier.Send(ctx, model.AlertChannel{
		Name:        "WeCom",
		ChannelType: model.AlertChannelWeCom,
		Config: map[string]any{
			"webhookUrl": "https://qyapi.weixin.example.test/cgi-bin/webhook/send?key=abc",
		},
	}, ev)
	if err != nil {
		t.Fatalf("wecom send failed: %v", err)
	}

	mu.Lock()
	if len(captured) != 5 {
		t.Fatalf("expected 5 HTTP requests, got %d", len(captured))
	}
	// Verify Webhook
	if captured[0].Headers.Get("X-Auth-Key") != "secret-header-val" {
		t.Errorf("webhook missing custom header")
	}
	var whPayload map[string]string
	if err := json.Unmarshal([]byte(captured[0].Body), &whPayload); err != nil || whPayload["site"] != "OwnCore.Ping" {
		t.Errorf("webhook template mismatch: %s", captured[0].Body)
	}

	// Verify Telegram URL and MarkdownV2
	if captured[1].URL != "https://tg-proxy.example.test/bot123456:ABC/sendMessage" {
		t.Errorf("unexpected telegram url: %s", captured[1].URL)
	}
	if !strings.Contains(captured[1].Body, `"parse_mode":"MarkdownV2"`) {
		t.Errorf("expected MarkdownV2 in telegram payload: %s", captured[1].Body)
	}

	// Verify Feishu signature
	var fsPayload map[string]any
	if err := json.Unmarshal([]byte(captured[2].Body), &fsPayload); err != nil {
		t.Fatalf("feishu json invalid: %v", err)
	}
	tsStr, _ := fsPayload["timestamp"].(string)
	signStr, _ := fsPayload["sign"].(string)
	if signStr != computeFeishuSign(tsStr, "feishu-sec") {
		t.Errorf("feishu sign mismatch")
	}

	// Verify DingTalk signed URL
	parsedDT, err := url.Parse(captured[3].URL)
	if err != nil {
		t.Fatalf("parse dingtalk url: %v", err)
	}
	dtTS := parsedDT.Query().Get("timestamp")
	dtSign := parsedDT.Query().Get("sign")
	if dtTS == "" || dtSign != computeDingTalkSign(dtTS, "SEC123456") {
		t.Errorf("dingtalk sign mismatch: ts=%q sign=%q", dtTS, dtSign)
	}

	// Verify WeCom markdown
	if !strings.Contains(captured[4].Body, `"msgtype":"markdown"`) {
		t.Errorf("wecom payload unexpected: %s", captured[4].Body)
	}
	mu.Unlock()

	// 6. SMTP channel test using in-memory net.Pipe() mock SMTP server (zero OS sockets).
	var smtpData bytes.Buffer
	var smtpWg sync.WaitGroup
	notifier.dialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		clientConn, serverConn := net.Pipe()
		smtpWg.Add(1)
		go func() {
			defer smtpWg.Done()
			defer serverConn.Close()
			rw := bufio.NewReadWriter(bufio.NewReader(serverConn), bufio.NewWriter(serverConn))
			writeLine := func(s string) {
				_, _ = rw.WriteString(s + "\r\n")
				_ = rw.Flush()
			}
			writeLine("220 mock.smtp ESMTP")
			inData := false
			for {
				line, readErr := rw.ReadString('\n')
				if readErr != nil {
					return
				}
				trim := strings.TrimRight(line, "\r\n")
				if inData {
					if trim == "." {
						inData = false
						writeLine("250 OK")
						continue
					}
					smtpData.WriteString(line)
					continue
				}
				upper := strings.ToUpper(trim)
				switch {
				case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
					writeLine("250-mock.smtp")
					writeLine("250 OK")
				case strings.HasPrefix(upper, "MAIL FROM:"):
					writeLine("250 OK")
				case strings.HasPrefix(upper, "RCPT TO:"):
					writeLine("250 OK")
				case upper == "DATA":
					inData = true
					writeLine("354 End data with <CR><LF>.<CR><LF>")
				case upper == "QUIT":
					writeLine("221 Bye")
					return
				default:
					writeLine("250 OK")
				}
			}
		}()
		return clientConn, nil
	}

	err = notifier.Send(ctx, model.AlertChannel{
		Name:        "Mock SMTP",
		ChannelType: model.AlertChannelSMTP,
		Config: map[string]any{
			"host":     "smtp.example.test",
			"port":     25,
			"from":     "alerts@owncore.test",
			"to":       "ops@owncore.test, dev@owncore.test",
			"useTls":   false,
			"startTls": false,
		},
	}, ev)
	if err != nil {
		t.Fatalf("smtp send failed: %v", err)
	}
	smtpWg.Wait()
	if !strings.Contains(smtpData.String(), "Subject: =?UTF-8?B?") || !strings.Contains(smtpData.String(), "SG-Node-01") {
		t.Errorf("unexpected smtp payload: %s", smtpData.String())
	}
}
