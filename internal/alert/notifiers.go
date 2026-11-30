package alert

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"text/template"
	"time"

	"owncore.ping/internal/model"
)

// Notifier dispatches alert events to the 6 built-in channel types.
type Notifier struct {
	client   *http.Client
	dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)
	siteName string
}

// NewNotifier creates a channel dispatcher with bounded HTTP timeout.
func NewNotifier(client *http.Client, siteName string) *Notifier {
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	if strings.TrimSpace(siteName) == "" {
		siteName = "OwnCore.Ping"
	}
	return &Notifier{
		client:   client,
		siteName: siteName,
	}
}

// SetSiteName updates the site label rendered in outbound alert messages.
func (n *Notifier) SetSiteName(name string) {
	if strings.TrimSpace(name) != "" {
		n.siteName = strings.TrimSpace(name)
	}
}

// Send delivers an AlertEvent via the specified AlertChannel.
func (n *Notifier) Send(ctx context.Context, ch model.AlertChannel, ev model.AlertEvent) error {
	switch strings.ToLower(strings.TrimSpace(ch.ChannelType)) {
	case model.AlertChannelWebhook:
		return n.sendWebhook(ctx, ch.Config, ev)
	case model.AlertChannelTelegram:
		return n.sendTelegram(ctx, ch.Config, ev)
	case model.AlertChannelFeishu:
		return n.sendFeishu(ctx, ch.Config, ev)
	case model.AlertChannelDingTalk:
		return n.sendDingTalk(ctx, ch.Config, ev)
	case model.AlertChannelWeCom:
		return n.sendWeCom(ctx, ch.Config, ev)
	case model.AlertChannelSMTP:
		return n.sendSMTP(ctx, ch.Config, ev)
	default:
		return fmt.Errorf("unsupported alert channel type: %s", ch.ChannelType)
	}
}

func severityLabelZh(sev string) string {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case model.SeverityCritical:
		return "严重告警"
	case model.SeverityWarn:
		return "警告"
	case model.SeverityResolved:
		return "已恢复"
	default:
		return "通知"
	}
}

func eventTimeString(ev model.AlertEvent) string {
	if ev.Timestamp != "" {
		return ev.Timestamp
	}
	if ev.TsUnix > 0 {
		return time.Unix(ev.TsUnix, 0).UTC().Format(time.RFC3339)
	}
	return time.Now().UTC().Format(time.RFC3339)
}

func (n *Notifier) sendWebhook(ctx context.Context, cfg map[string]any, ev model.AlertEvent) error {
	targetURL := cfgString(cfg, "url")
	if targetURL == "" {
		return errors.New("webhook url is required")
	}
	method := strings.ToUpper(cfgString(cfg, "method"))
	if method == "" {
		method = http.MethodPost
	}

	var body []byte
	var err error
	bodyTpl := cfgString(cfg, "bodyTemplate")
	if bodyTpl != "" {
		body, err = renderWebhookTemplate(bodyTpl, n.siteName, ev)
		if err != nil {
			return fmt.Errorf("render webhook body template: %w", err)
		}
	} else {
		payload := map[string]any{
			"siteName":      n.siteName,
			"ruleId":        ev.RuleID,
			"ruleName":      ev.RuleName,
			"targetId":      ev.TargetID,
			"targetName":    ev.TargetName,
			"probeNodeId":   ev.ProbeNodeID,
			"probeNodeName": ev.ProbeNodeName,
			"eventType":     ev.EventType,
			"severity":      ev.Severity,
			"severityLabel": severityLabelZh(ev.Severity),
			"title":         ev.Title,
			"detail":        ev.Detail,
			"metricValue":   ev.MetricValue,
			"tsUnix":        ev.TsUnix,
			"timestamp":     eventTimeString(ev),
		}
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "OwnCore.Ping-Alert/1.0")

	if rawHeaders, ok := cfg["headers"]; ok && rawHeaders != nil {
		switch h := rawHeaders.(type) {
		case map[string]any:
			for k, v := range h {
				if strings.TrimSpace(k) != "" {
					req.Header.Set(strings.TrimSpace(k), fmt.Sprint(v))
				}
			}
		case map[string]string:
			for k, v := range h {
				if strings.TrimSpace(k) != "" {
					req.Header.Set(strings.TrimSpace(k), v)
				}
			}
		}
	}

	return n.doHTTPCheck(req)
}

func renderWebhookTemplate(tplStr, siteName string, ev model.AlertEvent) ([]byte, error) {
	funcMap := template.FuncMap{
		"json": func(v any) (string, error) {
			b, err := json.Marshal(v)
			if err != nil {
				return "", err
			}
			return string(b), nil
		},
	}
	tpl, err := template.New("webhook").Funcs(funcMap).Parse(tplStr)
	if err != nil {
		return nil, err
	}
	data := map[string]any{
		"SiteName":      siteName,
		"Event":         ev,
		"RuleID":        ev.RuleID,
		"RuleName":      ev.RuleName,
		"TargetID":      ev.TargetID,
		"TargetName":    ev.TargetName,
		"ProbeNodeID":   ev.ProbeNodeID,
		"ProbeNodeName": ev.ProbeNodeName,
		"EventType":     ev.EventType,
		"Severity":      ev.Severity,
		"SeverityLabel": severityLabelZh(ev.Severity),
		"Title":         ev.Title,
		"Detail":        ev.Detail,
		"MetricValue":   ev.MetricValue,
		"TsUnix":        ev.TsUnix,
		"Timestamp":     eventTimeString(ev),
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (n *Notifier) sendTelegram(ctx context.Context, cfg map[string]any, ev model.AlertEvent) error {
	botToken := cfgString(cfg, "botToken")
	chatID := cfgString(cfg, "chatId")
	if botToken == "" || chatID == "" {
		return errors.New("telegram botToken and chatId are required")
	}
	apiBase := strings.TrimRight(cfgString(cfg, "apiBase"), "/")
	if apiBase == "" {
		apiBase = "https://api.telegram.org"
	}

	var lines []string
	lines = append(lines, fmt.Sprintf("*\\[%s\\] %s*", escapeTelegramMDV2(severityLabelZh(ev.Severity)), escapeTelegramMDV2(ev.Title)))
	lines = append(lines, fmt.Sprintf("平台: `%s`", escapeTelegramCode(n.siteName)))
	if ev.RuleName != "" {
		lines = append(lines, fmt.Sprintf("规则: %s", escapeTelegramMDV2(ev.RuleName)))
	}
	if ev.TargetName != "" {
		lines = append(lines, fmt.Sprintf("目标: %s", escapeTelegramMDV2(ev.TargetName)))
	}
	if ev.ProbeNodeName != "" {
		lines = append(lines, fmt.Sprintf("探针: %s", escapeTelegramMDV2(ev.ProbeNodeName)))
	}
	if ev.Detail != "" {
		lines = append(lines, fmt.Sprintf("详情: %s", escapeTelegramMDV2(ev.Detail)))
	}
	lines = append(lines, fmt.Sprintf("时间: `%s`", escapeTelegramCode(eventTimeString(ev))))

	payload := map[string]any{
		"chat_id":                  chatID,
		"text":                     strings.Join(lines, "\n"),
		"parse_mode":               "MarkdownV2",
		"disable_web_page_preview": true,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", apiBase, botToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	return n.doHTTPCheck(req)
}

func escapeTelegramMDV2(s string) string {
	const special = `_*[]()~` + "`" + `>#+-=|{}.!`
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		if strings.ContainsRune(special, r) || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func escapeTelegramCode(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, "`", "\\`")
}

func (n *Notifier) sendFeishu(ctx context.Context, cfg map[string]any, ev model.AlertEvent) error {
	webhookURL := cfgString(cfg, "webhookUrl")
	if webhookURL == "" {
		return errors.New("feishu webhookUrl is required")
	}
	secret := cfgString(cfg, "secret")

	templateColor := "blue"
	switch ev.Severity {
	case model.SeverityCritical:
		templateColor = "red"
	case model.SeverityWarn:
		templateColor = "orange"
	case model.SeverityResolved:
		templateColor = "green"
	}

	var mdLines []string
	mdLines = append(mdLines, fmt.Sprintf("**平台**: %s", n.siteName))
	if ev.RuleName != "" {
		mdLines = append(mdLines, fmt.Sprintf("**规则**: %s", ev.RuleName))
	}
	if ev.TargetName != "" {
		mdLines = append(mdLines, fmt.Sprintf("**目标**: %s", ev.TargetName))
	}
	if ev.ProbeNodeName != "" {
		mdLines = append(mdLines, fmt.Sprintf("**探针**: %s", ev.ProbeNodeName))
	}
	if ev.Detail != "" {
		mdLines = append(mdLines, fmt.Sprintf("**详情**: %s", ev.Detail))
	}
	mdLines = append(mdLines, fmt.Sprintf("**时间**: %s", eventTimeString(ev)))

	payload := map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"config": map[string]any{"wide_screen_mode": true},
			"header": map[string]any{
				"template": templateColor,
				"title": map[string]any{
					"tag":     "plain_text",
					"content": fmt.Sprintf("[%s] %s", severityLabelZh(ev.Severity), ev.Title),
				},
			},
			"elements": []any{
				map[string]any{
					"tag":     "markdown",
					"content": strings.Join(mdLines, "\n"),
				},
			},
		},
	}

	if secret != "" {
		ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
		payload["timestamp"] = ts
		payload["sign"] = computeFeishuSign(ts, secret)
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	return n.doHTTPCheck(req)
}

func computeFeishuSign(timestampSec, secret string) string {
	key := timestampSec + "\n" + secret
	mac := hmac.New(sha256.New, []byte(key))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (n *Notifier) sendDingTalk(ctx context.Context, cfg map[string]any, ev model.AlertEvent) error {
	webhookURL := cfgString(cfg, "webhookUrl")
	if webhookURL == "" {
		return errors.New("dingtalk webhookUrl is required")
	}
	secret := cfgString(cfg, "secret")

	endpoint := webhookURL
	if secret != "" {
		tsMs := strconv.FormatInt(time.Now().UTC().UnixMilli(), 10)
		sign := computeDingTalkSign(tsMs, secret)
		sep := "?"
		if strings.Contains(endpoint, "?") {
			sep = "&"
		}
		endpoint = fmt.Sprintf("%s%stimestamp=%s&sign=%s", endpoint, sep, tsMs, url.QueryEscape(sign))
	}

	title := fmt.Sprintf("[%s] %s", severityLabelZh(ev.Severity), ev.Title)
	var mdLines []string
	mdLines = append(mdLines, fmt.Sprintf("### %s", title))
	mdLines = append(mdLines, fmt.Sprintf("- 平台: %s", n.siteName))
	if ev.RuleName != "" {
		mdLines = append(mdLines, fmt.Sprintf("- 规则: %s", ev.RuleName))
	}
	if ev.TargetName != "" {
		mdLines = append(mdLines, fmt.Sprintf("- 目标: %s", ev.TargetName))
	}
	if ev.ProbeNodeName != "" {
		mdLines = append(mdLines, fmt.Sprintf("- 探针: %s", ev.ProbeNodeName))
	}
	if ev.Detail != "" {
		mdLines = append(mdLines, fmt.Sprintf("- 详情: %s", ev.Detail))
	}
	mdLines = append(mdLines, fmt.Sprintf("- 时间: %s", eventTimeString(ev)))

	payload := map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]any{
			"title": title,
			"text":  strings.Join(mdLines, "\n"),
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	return n.doHTTPCheck(req)
}

func computeDingTalkSign(timestampMs, secret string) string {
	stringToSign := timestampMs + "\n" + secret
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (n *Notifier) sendWeCom(ctx context.Context, cfg map[string]any, ev model.AlertEvent) error {
	webhookURL := cfgString(cfg, "webhookUrl")
	if webhookURL == "" {
		return errors.New("wecom webhookUrl is required")
	}

	color := "info"
	switch ev.Severity {
	case model.SeverityCritical, model.SeverityWarn:
		color = "warning"
	case model.SeverityResolved:
		color = "info"
	}

	var mdLines []string
	mdLines = append(mdLines, fmt.Sprintf("## <font color=\"%s\">[%s]</font> %s", color, severityLabelZh(ev.Severity), ev.Title))
	mdLines = append(mdLines, fmt.Sprintf("> 平台: %s", n.siteName))
	if ev.RuleName != "" {
		mdLines = append(mdLines, fmt.Sprintf("> 规则: %s", ev.RuleName))
	}
	if ev.TargetName != "" {
		mdLines = append(mdLines, fmt.Sprintf("> 目标: %s", ev.TargetName))
	}
	if ev.ProbeNodeName != "" {
		mdLines = append(mdLines, fmt.Sprintf("> 探针: %s", ev.ProbeNodeName))
	}
	if ev.Detail != "" {
		mdLines = append(mdLines, fmt.Sprintf("> 详情: %s", ev.Detail))
	}
	mdLines = append(mdLines, fmt.Sprintf("> 时间: %s", eventTimeString(ev)))

	payload := map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]any{
			"content": strings.Join(mdLines, "\n"),
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	return n.doHTTPCheck(req)
}

func (n *Notifier) sendSMTP(ctx context.Context, cfg map[string]any, ev model.AlertEvent) error {
	host := cfgString(cfg, "host")
	if host == "" {
		return errors.New("smtp host is required")
	}
	port := cfgInt(cfg, "port", 587)
	username := cfgString(cfg, "username")
	password := cfgString(cfg, "password")
	from := cfgString(cfg, "from")
	if from == "" {
		from = username
	}
	recipients := cfgStringSlice(cfg, "to")
	if from == "" || len(recipients) == 0 {
		return errors.New("smtp from and to addresses are required")
	}

	useTLS := cfgBool(cfg, "useTls", port == 465)
	startTLS := cfgBool(cfg, "startTls", !useTLS && port == 587)
	insecure := cfgBool(cfg, "insecureSkipVerify", false)

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	tlsCfg := &tls.Config{
		ServerName:         host,
		InsecureSkipVerify: insecure,
		MinVersion:         tls.VersionTLS12,
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if n.dialFunc != nil {
		conn, err = n.dialFunc(ctx, "tcp", addr)
		if err == nil && useTLS {
			tlsConn := tls.Client(conn, tlsCfg)
			if hsErr := tlsConn.HandshakeContext(ctx); hsErr != nil {
				_ = conn.Close()
				return fmt.Errorf("smtp tls handshake: %w", hsErr)
			}
			conn = tlsConn
		}
	} else if useTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("dial smtp %s: %w", addr, err)
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("create smtp client: %w", err)
	}
	defer func() {
		_ = client.Quit()
		_ = conn.Close()
	}()

	if !useTLS && startTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}

	if username != "" || password != "" {
		auth := smtp.PlainAuth("", username, password, host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.Mail(from); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("smtp RCPT TO %s: %w", rcpt, err)
		}
	}

	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}

	subject := fmt.Sprintf("[%s][%s] %s", n.siteName, severityLabelZh(ev.Severity), ev.Title)
	encodedSubject := "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(subject)) + "?="
	var msg strings.Builder
	msg.WriteString("From: " + from + "\r\n")
	msg.WriteString("To: " + strings.Join(recipients, ", ") + "\r\n")
	msg.WriteString("Subject: " + encodedSubject + "\r\n")
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	msg.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(fmt.Sprintf("平台: %s\r\n", n.siteName))
	msg.WriteString(fmt.Sprintf("级别: %s\r\n", severityLabelZh(ev.Severity)))
	msg.WriteString(fmt.Sprintf("标题: %s\r\n", ev.Title))
	if ev.RuleName != "" {
		msg.WriteString(fmt.Sprintf("规则: %s\r\n", ev.RuleName))
	}
	if ev.TargetName != "" {
		msg.WriteString(fmt.Sprintf("目标: %s\r\n", ev.TargetName))
	}
	if ev.ProbeNodeName != "" {
		msg.WriteString(fmt.Sprintf("探针: %s\r\n", ev.ProbeNodeName))
	}
	if ev.Detail != "" {
		msg.WriteString(fmt.Sprintf("详情: %s\r\n", ev.Detail))
	}
	msg.WriteString(fmt.Sprintf("时间: %s\r\n", eventTimeString(ev)))

	if _, err := io.WriteString(wc, msg.String()); err != nil {
		_ = wc.Close()
		return fmt.Errorf("write smtp message: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("close smtp data: %w", err)
	}
	return nil
}

func (n *Notifier) doHTTPCheck(req *http.Request) error {
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("channel http status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	// Check common JSON error codes returned with HTTP 200 by Feishu/DingTalk/WeCom/Telegram.
	var apiResp struct {
		OK      *bool  `json:"ok"`
		Code    *int   `json:"code"`
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		Msg     string `json:"msg"`
		Desc    string `json:"description"`
	}
	if len(body) > 0 && json.Unmarshal(body, &apiResp) == nil {
		if apiResp.OK != nil && !*apiResp.OK {
			return fmt.Errorf("channel rejected payload: %s", firstNonEmpty(apiResp.Desc, apiResp.Msg, string(body)))
		}
		if apiResp.Code != nil && *apiResp.Code != 0 {
			return fmt.Errorf("channel error code %d: %s", *apiResp.Code, firstNonEmpty(apiResp.Msg, apiResp.ErrMsg, string(body)))
		}
		if apiResp.ErrCode != nil && *apiResp.ErrCode != 0 {
			return fmt.Errorf("channel errcode %d: %s", *apiResp.ErrCode, firstNonEmpty(apiResp.ErrMsg, apiResp.Msg, string(body)))
		}
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func cfgString(cfg map[string]any, key string) string {
	if cfg == nil {
		return ""
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return strings.TrimSpace(s)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func cfgInt(cfg map[string]any, key string, def int) int {
	if cfg == nil {
		return def
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return def
	}
	switch num := v.(type) {
	case int:
		return num
	case int64:
		return int(num)
	case float64:
		return int(num)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(num)); err == nil {
			return parsed
		}
	}
	return def
}

func cfgBool(cfg map[string]any, key string, def bool) bool {
	if cfg == nil {
		return def
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return def
	}
	switch b := v.(type) {
	case bool:
		return b
	case string:
		if parsed, err := strconv.ParseBool(strings.TrimSpace(b)); err == nil {
			return parsed
		}
	case float64:
		return b != 0
	case int:
		return b != 0
	}
	return def
}

func cfgStringSlice(cfg map[string]any, key string) []string {
	if cfg == nil {
		return nil
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return nil
	}
	var out []string
	addSplit := func(raw string) {
		raw = strings.ReplaceAll(raw, ";", ",")
		for _, part := range strings.Split(raw, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				out = append(out, p)
			}
		}
	}
	switch typed := v.(type) {
	case string:
		addSplit(typed)
	case []string:
		for _, item := range typed {
			addSplit(item)
		}
	case []any:
		for _, item := range typed {
			if item != nil {
				addSplit(fmt.Sprint(item))
			}
		}
	}
	return out
}
