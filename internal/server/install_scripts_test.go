package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"owncore.ping/internal/model"
	"owncore.ping/internal/protocol"
)

func TestInstallScriptsGitHubDefaultAndOptions(t *testing.T) {
	srv, _, _, _ := newTestServer(t)
	h := srv.Handler()

	// 1. Default Linux script uses GitHub Releases (latest) with SHA256 verification and armv7 support.
	shDefault := doReq(t, h, http.MethodGet, "/api/install/agent.sh?server=https://ping.example.com&token=ocp_tok1&mode=both", nil)
	if shDefault.Code != http.StatusOK {
		t.Fatalf("expected 200 for agent.sh, got %d", shDefault.Code)
	}
	shBody := shDefault.Body.String()
	for _, want := range []string{
		"DEFAULT_DOWNLOAD_SOURCE='github'",
		"DEFAULT_AGENT_VERSION='latest'",
		"DEFAULT_GITHUB_RELEASE_BASE='https://github.com/PikachuCN/OwnCore.Ping/releases'",
		"DEFAULT_GITHUB_PROXY=''",
		"armv7l|armv7|armhf) ARCH=\"armv7\"",
		"REL_DL_BASE=\"${REL_BASE}/latest/download\"",
		"SHA256SUMS.txt",
		"wss://ping.example.com/ws/node",
		"ocp_tok1",
	} {
		if !strings.Contains(shBody, want) {
			t.Errorf("agent.sh missing %q\nbody:\n%s", want, shBody)
		}
	}

	// 2. Default Windows script uses GitHub Releases (latest), TLS 1.2, arch detection, and SHA256SUMS.txt.
	psDefault := doReq(t, h, http.MethodGet, "/api/install/agent.ps1?server=https://ping.example.com&token=ocp_win1&mode=agent", nil)
	if psDefault.Code != http.StatusOK {
		t.Fatalf("expected 200 for agent.ps1, got %d", psDefault.Code)
	}
	psBody := psDefault.Body.String()
	for _, want := range []string{
		"[string]$Source = 'github'",
		"[string]$Version = 'latest'",
		"[string]$ReleaseBase = 'https://github.com/PikachuCN/OwnCore.Ping/releases'",
		"[string]$GitHubProxy = ''",
		"[Net.SecurityProtocolType]::Tls12",
		`$AssetName = "owncore-agent-windows-$Arch.exe"`,
		`$RelDlBase = "$RelBase/latest/download"`,
		"SHA256SUMS.txt",
		"ws",
		"ocp_win1",
	} {
		if !strings.Contains(psBody, want) {
			t.Errorf("agent.ps1 missing %q\nbody:\n%s", want, psBody)
		}
	}

	// 3. Explicit version and GitHub proxy normalization.
	shPinned := doReq(t, h, http.MethodGet, "/api/install/agent.sh?server=https://ping.example.com&token=ocp_tok2&mode=probe&source=github&version=1.0.13&gh_proxy=https://ghfast.top/", nil)
	if shPinned.Code != http.StatusOK {
		t.Fatalf("expected 200 for pinned agent.sh, got %d", shPinned.Code)
	}
	shPinnedBody := shPinned.Body.String()
	for _, want := range []string{
		"DEFAULT_DOWNLOAD_SOURCE='github'",
		"DEFAULT_AGENT_VERSION='v1.0.13'",
		"DEFAULT_GITHUB_PROXY='https://ghfast.top'",
	} {
		if !strings.Contains(shPinnedBody, want) {
			t.Errorf("pinned agent.sh missing %q", want)
		}
	}

	psPinned := doReq(t, h, http.MethodGet, "/api/install/agent.ps1?server=https://ping.example.com&token=ocp_win2&mode=probe&source=github&version=v1.0.13-rc.1&gh_proxy=https://gh-proxy.com///", nil)
	if psPinned.Code != http.StatusOK {
		t.Fatalf("expected 200 for pinned agent.ps1, got %d", psPinned.Code)
	}
	psPinnedBody := psPinned.Body.String()
	for _, want := range []string{
		"[string]$Source = 'github'",
		"[string]$Version = 'v1.0.13-rc.1'",
		"[string]$GitHubProxy = 'https://gh-proxy.com'",
	} {
		if !strings.Contains(psPinnedBody, want) {
			t.Errorf("pinned agent.ps1 missing %q", want)
		}
	}

	// 4. Local center source opt-in.
	shLocal := doReq(t, h, http.MethodGet, "/api/install/agent.sh?server=http://10.0.0.5:8080&token=ocp_loc&source=local", nil)
	if shLocal.Code != http.StatusOK || !strings.Contains(shLocal.Body.String(), "DEFAULT_DOWNLOAD_SOURCE='local'") {
		t.Fatalf("expected local source in agent.sh, status=%d body=%s", shLocal.Code, shLocal.Body.String())
	}
	psLocal := doReq(t, h, http.MethodGet, "/api/install/agent.ps1?server=http://10.0.0.5:8080&token=ocp_loc&source=center", nil)
	if psLocal.Code != http.StatusOK || !strings.Contains(psLocal.Body.String(), "[string]$Source = 'local'") {
		t.Fatalf("expected local source in agent.ps1, status=%d body=%s", psLocal.Code, psLocal.Body.String())
	}

	// 5. Security validation rejects malicious version and gh_proxy parameters.
	shBad := doReq(t, h, http.MethodGet, "/api/install/agent.sh?server=https://ping.example.com&token=ocp_sec&version=v1.0.0;id&gh_proxy=https://evil.test/$(whoami)", nil)
	if shBad.Code != http.StatusOK {
		t.Fatalf("expected 200 for sanitized agent.sh, got %d", shBad.Code)
	}
	shBadBody := shBad.Body.String()
	if !strings.Contains(shBadBody, "DEFAULT_AGENT_VERSION='latest'") || !strings.Contains(shBadBody, "DEFAULT_GITHUB_PROXY=''") {
		t.Errorf("malicious params were not sanitized in agent.sh")
	}
	if strings.Contains(shBadBody, "whoami") || strings.Contains(shBadBody, ";id") {
		t.Errorf("malicious payload leaked into agent.sh")
	}
}

func TestInstallScriptCustomReleaseBaseURLAndDownloadAliases(t *testing.T) {
	dlDir := t.TempDir()
	winBin := filepath.Join(dlDir, "owncore-agent.exe")
	if err := os.WriteFile(winBin, []byte("MZ-dummy-binary"), 0o644); err != nil {
		t.Fatalf("write dummy windows binary: %v", err)
	}

	srv := New(Options{
		DownloadsDir:        dlDir,
		AgentReleaseBaseURL: "https://mirror.example.org/OwnCore.Ping/releases/",
		Version:             "1.0.13-test",
	})
	h := srv.Handler()

	shRec := doReq(t, h, http.MethodGet, "/api/install/agent.sh?server=https://ping.example.com&token=ocp_t", nil)
	if shRec.Code != http.StatusOK || !strings.Contains(shRec.Body.String(), "DEFAULT_GITHUB_RELEASE_BASE='https://mirror.example.org/OwnCore.Ping/releases'") {
		t.Fatalf("expected custom release base URL in agent.sh, status=%d", shRec.Code)
	}

	// Alias lookup: /downloads/owncore-agent-windows-amd64.exe falls back to owncore-agent.exe.
	dlRec := doReq(t, h, http.MethodGet, "/downloads/owncore-agent-windows-amd64.exe", nil)
	if dlRec.Code != http.StatusOK || dlRec.Body.String() != "MZ-dummy-binary" {
		t.Fatalf("expected windows alias fallback to serve owncore-agent.exe, status=%d body=%q", dlRec.Code, dlRec.Body.String())
	}

	// Invalid custom AgentReleaseBaseURL falls back to DefaultAgentReleaseBaseURL.
	srvBad := New(Options{
		AgentReleaseBaseURL: "ftp://bad.host/releases",
	})
	shFallback := doReq(t, srvBad.Handler(), http.MethodGet, "/api/install/agent.sh?server=https://ping.example.com&token=ocp_t", nil)
	if !strings.Contains(shFallback.Body.String(), "DEFAULT_GITHUB_RELEASE_BASE='"+DefaultAgentReleaseBaseURL+"'") {
		t.Fatalf("expected fallback to DefaultAgentReleaseBaseURL for invalid scheme")
	}
}

func TestInstallScriptNormalizers(t *testing.T) {
	if got := normalizeAgentReleaseVersion(""); got != "latest" {
		t.Errorf("empty version = %q, want latest", got)
	}
	if got := normalizeAgentReleaseVersion("LATEST"); got != "latest" {
		t.Errorf("LATEST = %q, want latest", got)
	}
	if got := normalizeAgentReleaseVersion("1.2.3"); got != "v1.2.3" {
		t.Errorf("1.2.3 = %q, want v1.2.3", got)
	}
	if got := normalizeAgentReleaseVersion("v1.2.3-beta.1"); got != "v1.2.3-beta.1" {
		t.Errorf("v1.2.3-beta.1 = %q, want v1.2.3-beta.1", got)
	}
	if got := normalizeAgentReleaseVersion("../etc/passwd"); got != "latest" {
		t.Errorf("traversal version = %q, want latest", got)
	}

	if got := normalizeGitHubProxy("https://ghfast.top/"); got != "https://ghfast.top" {
		t.Errorf("proxy trim = %q, want https://ghfast.top", got)
	}
	if got := normalizeGitHubProxy("https://proxy.example.com/a}b"); got != "" {
		t.Errorf("brace proxy = %q, want empty", got)
	}
	if got := normalizeGitHubProxy("javascript:alert(1)"); got != "" {
		t.Errorf("js proxy = %q, want empty", got)
	}
}

func TestInstallScriptsSyntaxValidity(t *testing.T) {
	srv, _, _, _ := newTestServer(t)
	h := srv.Handler()
	tmpDir := t.TempDir()

	shCases := []string{
		"/api/install/agent.sh?server=https://ping.example.com&token=ocp_test&mode=both",
		"/api/install/agent.sh?server=https://ping.example.com&token=ocp_test&mode=probe&source=github&version=1.0.13&gh_proxy=https://ghfast.top/",
		"/api/install/agent.sh?server=http://10.0.0.5:8080&token=ocp_test&mode=agent&source=local",
		"/api/uninstall/agent.sh",
		"/api/uninstall/agent.sh?keep_data=1",
	}

	var bashPath string
	if runtime.GOOS == "windows" {
		for _, candidate := range []string{
			`C:\Program Files\Git\bin\bash.exe`,
			`C:\Program Files\Git\usr\bin\bash.exe`,
		} {
			if _, statErr := os.Stat(candidate); statErr == nil {
				bashPath = candidate
				break
			}
		}
	} else {
		if p, err := exec.LookPath("bash"); err == nil {
			bashPath = p
		}
	}
	if bashPath != "" {
		if probeErr := exec.Command(bashPath, "--version").Run(); probeErr != nil {
			bashPath = ""
		}
	}
	if bashPath != "" {
		for idx, target := range shCases {
			rec := doReq(t, h, http.MethodGet, target, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s failed: %d", target, rec.Code)
			}
			shPath := filepath.Join(tmpDir, "install_"+string(rune('a'+idx))+".sh")
			if err := os.WriteFile(shPath, rec.Body.Bytes(), 0o600); err != nil {
				t.Fatalf("write sh file: %v", err)
			}
			cmd := exec.Command(bashPath, "-n", shPath)
			if out, runErr := cmd.CombinedOutput(); runErr != nil {
				t.Fatalf("bash -n failed for %s: %v\noutput:\n%s", target, runErr, string(out))
			}
		}
	}

	if runtime.GOOS == "windows" {
		if psPath, psErr := exec.LookPath("powershell"); psErr == nil {
			psCases := []string{
				"/api/install/agent.ps1?server=https://ping.example.com&token=ocp_test&mode=both",
				"/api/install/agent.ps1?server=https://ping.example.com&token=ocp_test&mode=probe&source=github&version=v1.0.13&gh_proxy=https://ghfast.top/",
				"/api/install/agent.ps1?server=http://10.0.0.5:8080&token=ocp_test&mode=agent&source=local",
				"/api/uninstall/agent.ps1",
				"/api/uninstall/agent.ps1?keep_data=1",
			}
			for idx, target := range psCases {
				rec := doReq(t, h, http.MethodGet, target, nil)
				if rec.Code != http.StatusOK {
					t.Fatalf("GET %s failed: %d", target, rec.Code)
				}
				psFile := filepath.Join(tmpDir, "install_"+string(rune('a'+idx))+".ps1")
				if err := os.WriteFile(psFile, rec.Body.Bytes(), 0o600); err != nil {
					t.Fatalf("write ps1 file: %v", err)
				}
				parseCmd := `$tokens = $null; $errs = $null; [void][System.Management.Automation.Language.Parser]::ParseFile(` + psSingleQuote(psFile) + `, [ref]$tokens, [ref]$errs); if ($errs -and $errs.Count -gt 0) { $errs | ForEach-Object { Write-Error $_.Message }; exit 1 }`
				cmd := exec.Command(psPath, "-NoProfile", "-NonInteractive", "-Command", parseCmd)
				if out, runErr := cmd.CombinedOutput(); runErr != nil {
					t.Fatalf("PowerShell AST parse failed for %s: %v\noutput:\n%s", target, runErr, string(out))
				}
			}
		}
	}
}

func TestUninstallScriptsRenderingAndKeepData(t *testing.T) {
	srv, _, _, _ := newTestServer(t)
	h := srv.Handler()

	shRec := doReq(t, h, http.MethodGet, "/api/uninstall/agent.sh", nil)
	if shRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for uninstall agent.sh, got %d", shRec.Code)
	}
	shBody := shRec.Body.String()
	for _, want := range []string{
		`SERVICE_FILE="/etc/systemd/system/owncore-agent.service"`,
		`INSTALL_BIN="/usr/local/bin/owncore-agent"`,
		`DATA_DIR="/var/lib/owncore-agent"`,
		`DEFAULT_KEEP_DATA='0'`,
		`systemctl disable "${SERVICE_NAME}"`,
		`rm -rf "${DATA_DIR}"`,
	} {
		if !strings.Contains(shBody, want) {
			t.Errorf("uninstall agent.sh missing %q", want)
		}
	}

	shKeep := doReq(t, h, http.MethodGet, "/api/uninstall/agent.sh?keep_data=1", nil)
	if shKeep.Code != http.StatusOK || !strings.Contains(shKeep.Body.String(), `DEFAULT_KEEP_DATA='1'`) {
		t.Fatalf("expected DEFAULT_KEEP_DATA='1' when keep_data=1, status=%d", shKeep.Code)
	}

	psRec := doReq(t, h, http.MethodGet, "/api/uninstall/agent.ps1", nil)
	if psRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for uninstall agent.ps1, got %d", psRec.Code)
	}
	psBody := psRec.Body.String()
	for _, want := range []string{
		`[switch]$KeepData = $false`,
		`$TaskName = "OwnCorePingAgent"`,
		`Unregister-ScheduledTask -TaskName $TaskName`,
		`Remove-Item -Recurse -Force $InstallDir`,
	} {
		if !strings.Contains(psBody, want) {
			t.Errorf("uninstall agent.ps1 missing %q", want)
		}
	}

	psKeep := doReq(t, h, http.MethodGet, "/api/uninstall/agent.ps1?keep_data=true", nil)
	if psKeep.Code != http.StatusOK || !strings.Contains(psKeep.Body.String(), `[switch]$KeepData = $true`) {
		t.Fatalf("expected $KeepData = $true when keep_data=true, status=%d", psKeep.Code)
	}
}

type testServerPipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newTestServerPipeListener() *testServerPipeListener {
	return &testServerPipeListener{
		ch:     make(chan net.Conn, 8),
		closed: make(chan struct{}),
	}
}

func (l *testServerPipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *testServerPipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *testServerPipeListener) Addr() net.Addr { return testServerPipeAddr("inmem") }

func (l *testServerPipeListener) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	select {
	case l.ch <- c2:
		return c1, nil
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		_ = c1.Close()
		_ = c2.Close()
		return nil, ctx.Err()
	}
}

type testServerPipeAddr string

func (a testServerPipeAddr) Network() string { return "pipe" }
func (a testServerPipeAddr) String() string  { return string(a) }

func TestAdminUninstallNodeEndpoint(t *testing.T) {
	ctx := context.Background()
	srv, st, _, adminPass := newTestServer(t)
	h := srv.Handler()
	cookie := loginAdmin(t, h, adminPass)

	node, plainToken, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "HK-Remote-Uninstall",
		Role:       model.RoleBoth,
		RegionCode: "HK",
		RegionName: "香港",
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	// 1. Unauthenticated request rejected.
	if rec := doReq(t, h, http.MethodPost, "/api/admin/nodes/"+node.ID+"/uninstall", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth uninstall, got %d", rec.Code)
	}

	// 2. Center node protected.
	if rec := doReq(t, h, http.MethodPost, "/api/admin/nodes/center/uninstall", nil, cookie); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for center uninstall, got %d", rec.Code)
	}

	// 3. Unknown node returns 404.
	if rec := doReq(t, h, http.MethodPost, "/api/admin/nodes/nonexistent/uninstall", nil, cookie); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown node uninstall, got %d", rec.Code)
	}

	// 4. Offline node returns 409 Conflict.
	if rec := doReq(t, h, http.MethodPost, "/api/admin/nodes/"+node.ID+"/uninstall", map[string]any{"deleteNode": true}, cookie); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for offline node uninstall, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 5. Online node accepts uninstall command and deletes node record when deleteNode=true.
	ln := newTestServerPipeListener()
	httpSrv := &http.Server{Handler: h}
	go func() { _ = httpSrv.Serve(ln) }()
	defer func() {
		srv.hub.CloseAll()
		_ = httpSrv.Close()
		_ = ln.Close()
	}()

	wsClient := &http.Client{
		Transport: &http.Transport{DialContext: ln.DialContext},
	}
	dialCtx, dialCancel := context.WithTimeout(ctx, 4*time.Second)
	defer dialCancel()
	wsConn, _, err := websocket.Dial(dialCtx, "ws://inmem/ws/node", &websocket.DialOptions{
		HTTPClient: wsClient,
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + plainToken}},
	})
	if err != nil {
		t.Fatalf("dial node ws: %v", err)
	}
	defer wsConn.Close(websocket.StatusNormalClosure, "")

	// Wait until Hub registers connection.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !srv.hub.IsNodeConnected(node.ID) {
		time.Sleep(15 * time.Millisecond)
	}
	if !srv.hub.IsNodeConnected(node.ID) {
		t.Fatalf("node did not become connected in hub")
	}

	// Mock node goroutine reading WS frames and acknowledging MsgUninstall.
	go func() {
		readCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		for {
			_, raw, rErr := wsConn.Read(readCtx)
			if rErr != nil {
				return
			}
			var env protocol.Envelope
			if json.Unmarshal(raw, &env) != nil {
				continue
			}
			if env.Type == protocol.MsgUninstall {
				cmd, dErr := protocol.DecodePayload[protocol.UninstallCmd](env)
				if dErr != nil {
					return
				}
				ackEnv, _ := protocol.NewEnvelope(protocol.MsgUninstallAck, cmd.CommandID, protocol.UninstallAck{
					CommandID:   cmd.CommandID,
					Accepted:    true,
					InstallType: "systemd",
					Message:     "mock uninstall accepted",
				})
				b, _ := json.Marshal(ackEnv)
				_ = wsConn.Write(readCtx, websocket.MessageText, b)
				return
			}
		}
	}()

	rec := doReq(t, h, http.MethodPost, "/api/admin/nodes/"+node.ID+"/uninstall", map[string]any{
		"keepData":   false,
		"deleteNode": true,
	}, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for online uninstall, got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Accepted    bool   `json:"accepted"`
		Deleted     bool   `json:"deleted"`
		InstallType string `json:"installType"`
		Message     string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal uninstall response: %v", err)
	}
	if !resp.Accepted || !resp.Deleted || resp.InstallType != "systemd" {
		t.Fatalf("unexpected uninstall response: %+v", resp)
	}

	// Verify node record was removed from store.
	if _, gErr := st.GetNode(ctx, node.ID); gErr == nil {
		t.Fatalf("expected node %s to be deleted after accepted uninstall with deleteNode=true", node.ID)
	}
}
