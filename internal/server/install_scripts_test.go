package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
