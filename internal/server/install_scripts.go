package server

import (
	"fmt"
	"net/http"
	"strings"

	"owncore.ping/internal/model"
)

func (s *Server) handleInstallAgentSh(w http.ResponseWriter, r *http.Request) {
	httpBase, wsURL := resolveServerEndpoints(r, r.URL.Query().Get("server"))
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	mode := normalizeAgentMode(r.URL.Query().Get("mode"))

	script := renderLinuxInstallScript(httpBase, wsURL, token, mode)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

func (s *Server) handleInstallAgentPs1(w http.ResponseWriter, r *http.Request) {
	httpBase, wsURL := resolveServerEndpoints(r, r.URL.Query().Get("server"))
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	mode := normalizeAgentMode(r.URL.Query().Get("mode"))

	script := renderWindowsInstallScript(httpBase, wsURL, token, mode)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

func normalizeAgentMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case model.RoleAgent, model.RoleProbe, model.RoleBoth:
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return model.RoleBoth
	}
}

func resolveServerEndpoints(r *http.Request, rawServer string) (httpBase string, wsURL string) {
	raw := strings.TrimSpace(rawServer)
	if raw == "" {
		scheme := "http"
		if isHTTPSRequest(r) {
			scheme = "https"
		}
		host := r.Host
		if host == "" {
			host = "127.0.0.1:8080"
		}
		raw = scheme + "://" + host
	}
	raw = strings.TrimRight(raw, "/")

	switch {
	case strings.HasPrefix(strings.ToLower(raw), "wss://"):
		httpBase = "https://" + raw[6:]
		wsURL = raw
	case strings.HasPrefix(strings.ToLower(raw), "ws://"):
		httpBase = "http://" + raw[5:]
		wsURL = raw
	case strings.HasPrefix(strings.ToLower(raw), "https://"):
		httpBase = raw
		wsURL = "wss://" + raw[8:]
	case strings.HasPrefix(strings.ToLower(raw), "http://"):
		httpBase = raw
		wsURL = "ws://" + raw[7:]
	default:
		httpBase = "http://" + raw
		wsURL = "ws://" + raw
	}

	if !strings.HasSuffix(wsURL, "/ws/node") {
		wsURL = strings.TrimRight(wsURL, "/") + "/ws/node"
	}
	return httpBase, wsURL
}

func shSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func psSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func renderLinuxInstallScript(httpBase, wsURL, token, mode string) string {
	if token == "" {
		token = "REPLACE_WITH_NODE_TOKEN"
	}
	return fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

# OwnCore.Ping Agent / Probe Linux systemd installer
SERVER_WS=%s
NODE_TOKEN=%s
AGENT_MODE=%s
INSTALL_BIN="/usr/local/bin/owncore-agent"
DATA_DIR="/var/lib/owncore-agent"
SERVICE_FILE="/etc/systemd/system/owncore-agent.service"
HTTP_BASE=%s

if [ "$(id -u)" -ne 0 ]; then
  echo "[OwnCore.Ping] Error: please run this installer as root (sudo)."
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "[OwnCore.Ping] Unsupported architecture: $ARCH_RAW"
    exit 1
    ;;
esac

BIN_URL="${OWNCORE_AGENT_BIN_URL:-${HTTP_BASE}/downloads/owncore-agent-linux-${ARCH}}"

echo "[OwnCore.Ping] Installing owncore-agent (mode=${AGENT_MODE}, arch=${ARCH})..."
mkdir -p "$DATA_DIR"

if [ -n "${OWNCORE_AGENT_LOCAL_BIN:-}" ] && [ -f "${OWNCORE_AGENT_LOCAL_BIN}" ]; then
  cp "${OWNCORE_AGENT_LOCAL_BIN}" "$INSTALL_BIN"
elif [ ! -x "$INSTALL_BIN" ] || [ "${OWNCORE_FORCE_DOWNLOAD:-1}" = "1" ]; then
  echo "[OwnCore.Ping] Downloading binary from ${BIN_URL}..."
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$BIN_URL" -o "${INSTALL_BIN}.tmp"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "${INSTALL_BIN}.tmp" "$BIN_URL"
  else
    echo "[OwnCore.Ping] Error: curl or wget is required."
    exit 1
  fi
  mv "${INSTALL_BIN}.tmp" "$INSTALL_BIN"
fi
chmod +x "$INSTALL_BIN"

cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=OwnCore.Ping Distributed Agent & Probe
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${INSTALL_BIN} --server=${SERVER_WS} --token=${NODE_TOKEN} --mode=${AGENT_MODE} --spool-dir=${DATA_DIR}/spool --spool-max-mb=32
Restart=always
RestartSec=5
LimitNOFILE=65536
CapabilityBoundingSet=CAP_NET_RAW
AmbientCapabilities=CAP_NET_RAW

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable owncore-agent.service
systemctl restart owncore-agent.service

echo "[OwnCore.Ping] Installation complete. Checking service status:"
systemctl --no-pager --full status owncore-agent.service || true
`, shSingleQuote(wsURL), shSingleQuote(token), shSingleQuote(mode), shSingleQuote(httpBase))
}

func renderWindowsInstallScript(httpBase, wsURL, token, mode string) string {
	if token == "" {
		token = "REPLACE_WITH_NODE_TOKEN"
	}
	return fmt.Sprintf(`# OwnCore.Ping Agent / Probe Windows PowerShell Installer
param(
    [string]$ServerWs = %s,
    [string]$Token = %s,
    [string]$Mode = %s,
    [string]$BinaryUrl = ""
)

$ErrorActionPreference = "Stop"

$InstallDir = Join-Path $env:ProgramData "OwnCore.Ping"
$SpoolDir = Join-Path $InstallDir "spool"
$ExePath = Join-Path $InstallDir "owncore-agent.exe"
$TaskName = "OwnCorePingAgent"
$HttpBase = %s

if ([string]::IsNullOrWhiteSpace($BinaryUrl)) {
    $BinaryUrl = "$HttpBase/downloads/owncore-agent.exe"
}

Write-Host "[OwnCore.Ping] Preparing directory: $InstallDir"
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
New-Item -ItemType Directory -Force -Path $SpoolDir | Out-Null

if (-not (Test-Path $ExePath) -or $env:OWNCORE_FORCE_DOWNLOAD -ne "0") {
    Write-Host "[OwnCore.Ping] Downloading owncore-agent.exe from $BinaryUrl ..."
    Invoke-WebRequest -Uri $BinaryUrl -OutFile "$ExePath.tmp" -UseBasicParsing
    Move-Item -Force "$ExePath.tmp" $ExePath
}

$Args = "--server=$ServerWs --token=$Token --mode=$Mode --spool-dir=""$SpoolDir"" --spool-max-mb=32"

Write-Host "[OwnCore.Ping] Registering startup scheduled task: $TaskName"
try {
    Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false -ErrorAction SilentlyContinue
} catch {}

$Action = New-ScheduledTaskAction -Execute $ExePath -Argument $Args -WorkingDirectory $InstallDir
$Trigger = New-ScheduledTaskTrigger -AtStartup
$Settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero)
$Principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest

Register-ScheduledTask -TaskName $TaskName -Action $Action -Trigger $Trigger -Settings $Settings -Principal $Principal -Force | Out-Null
Start-ScheduledTask -TaskName $TaskName

Write-Host "[OwnCore.Ping] Agent task '$TaskName' installed and started (mode=$Mode)."
`, psSingleQuote(wsURL), psSingleQuote(token), psSingleQuote(mode), psSingleQuote(httpBase))
}
