package server

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"owncore.ping/internal/model"
)

const (
	// DefaultAgentReleaseBaseURL is the official GitHub Releases URL used by one-click Agent installers.
	DefaultAgentReleaseBaseURL = "https://github.com/PikachuCN/OwnCore.Ping/releases"

	installSourceGitHub = "github"
	installSourceLocal  = "local"
)

var releaseVersionPattern = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)

type installScriptConfig struct {
	HTTPBase    string
	WSURL       string
	Token       string
	Mode        string
	Source      string
	Version     string
	ReleaseBase string
	GitHubProxy string
}

func (s *Server) handleInstallAgentSh(w http.ResponseWriter, r *http.Request) {
	cfg := s.resolveInstallScriptConfig(r)
	script := renderLinuxInstallScript(cfg)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

func (s *Server) handleInstallAgentPs1(w http.ResponseWriter, r *http.Request) {
	cfg := s.resolveInstallScriptConfig(r)
	script := renderWindowsInstallScript(cfg)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

func (s *Server) handleUninstallAgentSh(w http.ResponseWriter, r *http.Request) {
	keepData := parseBoolQueryParam(r.URL.Query().Get("keep_data"))
	script := renderLinuxUninstallScript(keepData)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

func (s *Server) handleUninstallAgentPs1(w http.ResponseWriter, r *http.Request) {
	keepData := parseBoolQueryParam(r.URL.Query().Get("keep_data"))
	script := renderWindowsUninstallScript(keepData)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

func parseBoolQueryParam(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (s *Server) resolveInstallScriptConfig(r *http.Request) installScriptConfig {
	q := r.URL.Query()
	httpBase, wsURL := resolveServerEndpoints(r, q.Get("server"))
	return installScriptConfig{
		HTTPBase:    sanitizeSingleLine(httpBase),
		WSURL:       sanitizeSingleLine(wsURL),
		Token:       sanitizeSingleLine(strings.TrimSpace(q.Get("token"))),
		Mode:        normalizeAgentMode(q.Get("mode")),
		Source:      normalizeInstallSource(q.Get("source")),
		Version:     normalizeAgentReleaseVersion(q.Get("version")),
		ReleaseBase: normalizeAgentReleaseBaseURL(s.agentReleaseBaseURL),
		GitHubProxy: normalizeGitHubProxy(q.Get("gh_proxy")),
	}
}

func normalizeAgentMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case model.RoleAgent, model.RoleProbe, model.RoleBoth:
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return model.RoleBoth
	}
}

func normalizeInstallSource(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "local", "center":
		return installSourceLocal
	default:
		return installSourceGitHub
	}
}

func normalizeAgentReleaseVersion(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || strings.EqualFold(v, "latest") {
		return "latest"
	}
	if !releaseVersionPattern.MatchString(v) {
		return "latest"
	}
	if !strings.HasPrefix(v, "v") {
		return "v" + v
	}
	return v
}

func normalizeAgentReleaseBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return DefaultAgentReleaseBaseURL
	}
	if strings.ContainsAny(trimmed, " \t\r\n'\"`$;|&<>{}\\") {
		return DefaultAgentReleaseBaseURL
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return DefaultAgentReleaseBaseURL
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return DefaultAgentReleaseBaseURL
	}
	return trimmed
}

func normalizeGitHubProxy(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	if strings.ContainsAny(trimmed, " \t\r\n'\"`$;|&<>{}\\") {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return ""
	}
	return trimmed
}

func sanitizeSingleLine(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	return s
}

func resolveServerEndpoints(r *http.Request, rawServer string) (httpBase string, wsURL string) {
	raw := sanitizeSingleLine(strings.TrimSpace(rawServer))
	if raw == "" {
		scheme := "http"
		if isHTTPSRequest(r) {
			scheme = "https"
		}
		host := sanitizeSingleLine(strings.TrimSpace(r.Host))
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

func renderLinuxInstallScript(cfg installScriptConfig) string {
	token := cfg.Token
	if token == "" {
		token = "REPLACE_WITH_NODE_TOKEN"
	}
	return fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

# OwnCore.Ping Agent / Probe Linux systemd installer
SERVER_WS=%s
NODE_TOKEN=%s
AGENT_MODE=%s
HTTP_BASE=%s
DEFAULT_DOWNLOAD_SOURCE=%s
DEFAULT_AGENT_VERSION=%s
DEFAULT_GITHUB_RELEASE_BASE=%s
DEFAULT_GITHUB_PROXY=%s
DOWNLOAD_SOURCE="${OWNCORE_DOWNLOAD_SOURCE:-$DEFAULT_DOWNLOAD_SOURCE}"
AGENT_VERSION="${OWNCORE_AGENT_VERSION:-$DEFAULT_AGENT_VERSION}"
GITHUB_RELEASE_BASE="${OWNCORE_AGENT_RELEASE_URL:-$DEFAULT_GITHUB_RELEASE_BASE}"
GITHUB_PROXY="${OWNCORE_GITHUB_PROXY:-$DEFAULT_GITHUB_PROXY}"
INSTALL_BIN="/usr/local/bin/owncore-agent"
DATA_DIR="/var/lib/owncore-agent"
SERVICE_FILE="/etc/systemd/system/owncore-agent.service"

if [ "$(id -u)" -ne 0 ]; then
  echo "[OwnCore.Ping] Error: please run this installer as root (sudo)." >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  armv7l|armv7|armhf) ARCH="armv7" ;;
  *)
    echo "[OwnCore.Ping] Unsupported architecture: $ARCH_RAW" >&2
    exit 1
    ;;
esac

ASSET_NAME="owncore-agent-linux-${ARCH}"
CHECKSUM_URL=""

if [ -n "${OWNCORE_AGENT_BIN_URL:-}" ]; then
  BIN_URL="${OWNCORE_AGENT_BIN_URL}"
elif [ "${DOWNLOAD_SOURCE}" = "local" ] || [ "${DOWNLOAD_SOURCE}" = "center" ]; then
  BIN_URL="${HTTP_BASE}/downloads/${ASSET_NAME}"
else
  REL_BASE="${GITHUB_RELEASE_BASE%%/}"
  if [ -z "${AGENT_VERSION}" ] || [ "${AGENT_VERSION}" = "latest" ]; then
    REL_DL_BASE="${REL_BASE}/latest/download"
  else
    VER_NORM="${AGENT_VERSION#v}"
    REL_DL_BASE="${REL_BASE}/download/v${VER_NORM}"
  fi
  PROXY_PREFIX="${GITHUB_PROXY%%/}"
  if [ -n "${PROXY_PREFIX}" ]; then
    BIN_URL="${PROXY_PREFIX}/${REL_DL_BASE}/${ASSET_NAME}"
    CHECKSUM_URL="${PROXY_PREFIX}/${REL_DL_BASE}/SHA256SUMS.txt"
  else
    BIN_URL="${REL_DL_BASE}/${ASSET_NAME}"
    CHECKSUM_URL="${REL_DL_BASE}/SHA256SUMS.txt"
  fi
fi

download_file() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 --retry-delay 2 --connect-timeout 15 "$url" -o "$dest"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$url"
  else
    echo "[OwnCore.Ping] Error: curl or wget is required." >&2
    return 127
  fi
}

echo "[OwnCore.Ping] Installing owncore-agent (mode=${AGENT_MODE}, arch=${ARCH}, source=${DOWNLOAD_SOURCE})..."
mkdir -p "$DATA_DIR"

if [ -n "${OWNCORE_AGENT_LOCAL_BIN:-}" ] && [ -f "${OWNCORE_AGENT_LOCAL_BIN}" ]; then
  cp "${OWNCORE_AGENT_LOCAL_BIN}" "${INSTALL_BIN}.tmp"
  chmod +x "${INSTALL_BIN}.tmp"
  mv -f "${INSTALL_BIN}.tmp" "$INSTALL_BIN"
elif [ ! -x "$INSTALL_BIN" ] || [ "${OWNCORE_FORCE_DOWNLOAD:-1}" = "1" ]; then
  echo "[OwnCore.Ping] Downloading binary from ${BIN_URL}..."
  if ! download_file "$BIN_URL" "${INSTALL_BIN}.tmp"; then
    rm -f "${INSTALL_BIN}.tmp"
    echo "[OwnCore.Ping] Error: failed to download binary from ${BIN_URL}" >&2
    if [ "${DOWNLOAD_SOURCE}" != "local" ] && [ "${DOWNLOAD_SOURCE}" != "center" ]; then
      echo "[OwnCore.Ping] Hint: verify GitHub access, configure OWNCORE_GITHUB_PROXY=<mirror_url>, or use source=local / OWNCORE_AGENT_LOCAL_BIN." >&2
    fi
    exit 1
  fi
  if [ ! -s "${INSTALL_BIN}.tmp" ]; then
    rm -f "${INSTALL_BIN}.tmp"
    echo "[OwnCore.Ping] Error: downloaded file is empty." >&2
    exit 1
  fi

  if [ -n "${CHECKSUM_URL}" ] && [ "${OWNCORE_SKIP_CHECKSUM:-0}" != "1" ]; then
    SHA_TOOL=""
    if command -v sha256sum >/dev/null 2>&1; then
      SHA_TOOL="sha256sum"
    elif command -v shasum >/dev/null 2>&1; then
      SHA_TOOL="shasum -a 256"
    fi
    if [ -n "${SHA_TOOL}" ]; then
      SUMS_TMP="${INSTALL_BIN}.sha256.tmp"
      if download_file "${CHECKSUM_URL}" "${SUMS_TMP}" 2>/dev/null; then
        EXPECTED_SHA="$(awk -v f="${ASSET_NAME}" '{ gsub(/\r/, ""); if ($2 == f || $2 == ("*" f)) { print tolower($1); exit } }' "${SUMS_TMP}" || true)"
        rm -f "${SUMS_TMP}"
        if [ -n "${EXPECTED_SHA}" ]; then
          ACTUAL_SHA="$(${SHA_TOOL} "${INSTALL_BIN}.tmp" | awk '{ print tolower($1) }')"
          if [ "${ACTUAL_SHA}" != "${EXPECTED_SHA}" ]; then
            rm -f "${INSTALL_BIN}.tmp"
            echo "[OwnCore.Ping] Error: SHA256 mismatch for ${ASSET_NAME} (expected ${EXPECTED_SHA}, got ${ACTUAL_SHA})." >&2
            exit 1
          fi
          echo "[OwnCore.Ping] SHA256 verified: ${ACTUAL_SHA}"
        fi
      else
        rm -f "${SUMS_TMP}"
        echo "[OwnCore.Ping] Warning: SHA256SUMS.txt unavailable, skipping checksum verification."
      fi
    fi
  fi

  chmod +x "${INSTALL_BIN}.tmp"
  mv -f "${INSTALL_BIN}.tmp" "$INSTALL_BIN"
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
`,
		shSingleQuote(cfg.WSURL),
		shSingleQuote(token),
		shSingleQuote(cfg.Mode),
		shSingleQuote(cfg.HTTPBase),
		shSingleQuote(cfg.Source),
		shSingleQuote(cfg.Version),
		shSingleQuote(cfg.ReleaseBase),
		shSingleQuote(cfg.GitHubProxy),
	)
}

func renderWindowsInstallScript(cfg installScriptConfig) string {
	token := cfg.Token
	if token == "" {
		token = "REPLACE_WITH_NODE_TOKEN"
	}
	return fmt.Sprintf(`# OwnCore.Ping Agent / Probe Windows PowerShell Installer
param(
    [string]$ServerWs = %s,
    [string]$Token = %s,
    [string]$Mode = %s,
    [string]$Source = %s,
    [string]$Version = %s,
    [string]$ReleaseBase = %s,
    [string]$GitHubProxy = %s,
    [string]$BinaryUrl = ""
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"

try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {}

if (-not [string]::IsNullOrWhiteSpace($env:OWNCORE_DOWNLOAD_SOURCE)) { $Source = $env:OWNCORE_DOWNLOAD_SOURCE }
if (-not [string]::IsNullOrWhiteSpace($env:OWNCORE_AGENT_VERSION)) { $Version = $env:OWNCORE_AGENT_VERSION }
if (-not [string]::IsNullOrWhiteSpace($env:OWNCORE_AGENT_RELEASE_URL)) { $ReleaseBase = $env:OWNCORE_AGENT_RELEASE_URL }
if (-not [string]::IsNullOrWhiteSpace($env:OWNCORE_GITHUB_PROXY)) { $GitHubProxy = $env:OWNCORE_GITHUB_PROXY }
if ([string]::IsNullOrWhiteSpace($BinaryUrl) -and -not [string]::IsNullOrWhiteSpace($env:OWNCORE_AGENT_BIN_URL)) {
    $BinaryUrl = $env:OWNCORE_AGENT_BIN_URL
}

$ArchRaw = ""
try {
    $ArchRaw = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant()
} catch {
    $ArchRaw = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432.ToLowerInvariant() } else { "$env:PROCESSOR_ARCHITECTURE".ToLowerInvariant() }
}
switch ($ArchRaw) {
    { $_ -in @("x64", "amd64", "x86_64") } { $Arch = "amd64" }
    { $_ -in @("arm64", "aarch64") } { $Arch = "arm64" }
    default { throw "[OwnCore.Ping] Unsupported Windows architecture: $ArchRaw" }
}

$InstallDir = Join-Path $env:ProgramData "OwnCore.Ping"
$SpoolDir = Join-Path $InstallDir "spool"
$ExePath = Join-Path $InstallDir "owncore-agent.exe"
$TaskName = "OwnCorePingAgent"
$HttpBase = %s
$AssetName = "owncore-agent-windows-$Arch.exe"
$ChecksumUrl = ""

if ([string]::IsNullOrWhiteSpace($BinaryUrl)) {
    if ($Source -eq "local" -or $Source -eq "center") {
        $LocalName = if ($Arch -eq "amd64") { "owncore-agent.exe" } else { $AssetName }
        $BinaryUrl = "$HttpBase/downloads/$LocalName"
    } else {
        $RelBase = $ReleaseBase.TrimEnd('/')
        if ([string]::IsNullOrWhiteSpace($Version) -or $Version -eq "latest") {
            $RelDlBase = "$RelBase/latest/download"
        } else {
            $VerNorm = $Version.TrimStart('v')
            $RelDlBase = "$RelBase/download/v$VerNorm"
        }
        $ProxyPrefix = $GitHubProxy.Trim().TrimEnd('/')
        if (-not [string]::IsNullOrWhiteSpace($ProxyPrefix)) {
            $BinaryUrl = "$ProxyPrefix/$RelDlBase/$AssetName"
            $ChecksumUrl = "$ProxyPrefix/$RelDlBase/SHA256SUMS.txt"
        } else {
            $BinaryUrl = "$RelDlBase/$AssetName"
            $ChecksumUrl = "$RelDlBase/SHA256SUMS.txt"
        }
    }
}

Write-Host "[OwnCore.Ping] Preparing directory: $InstallDir (arch=$Arch, source=$Source)"
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
New-Item -ItemType Directory -Force -Path $SpoolDir | Out-Null

$StagedBin = ""
if (-not [string]::IsNullOrWhiteSpace($env:OWNCORE_AGENT_LOCAL_BIN) -and (Test-Path $env:OWNCORE_AGENT_LOCAL_BIN)) {
    Copy-Item -Force $env:OWNCORE_AGENT_LOCAL_BIN "$ExePath.tmp"
    $StagedBin = "$ExePath.tmp"
} elseif (-not (Test-Path $ExePath) -or $env:OWNCORE_FORCE_DOWNLOAD -ne "0") {
    Write-Host "[OwnCore.Ping] Downloading $AssetName from $BinaryUrl ..."
    try {
        Invoke-WebRequest -Uri $BinaryUrl -OutFile "$ExePath.tmp" -UseBasicParsing
    } catch {
        Remove-Item -Force "$ExePath.tmp" -ErrorAction SilentlyContinue
        if ($Source -ne "local" -and $Source -ne "center") {
            throw "[OwnCore.Ping] Failed to download from $BinaryUrl. Check GitHub connectivity, set OWNCORE_GITHUB_PROXY, or switch to source=local. Detail: $($_.Exception.Message)"
        }
        throw
    }

    if (-not (Test-Path "$ExePath.tmp") -or (Get-Item "$ExePath.tmp").Length -le 0) {
        Remove-Item -Force "$ExePath.tmp" -ErrorAction SilentlyContinue
        throw "[OwnCore.Ping] Downloaded file is empty."
    }

    if (-not [string]::IsNullOrWhiteSpace($ChecksumUrl) -and $env:OWNCORE_SKIP_CHECKSUM -ne "1") {
        $SumsTmp = "$ExePath.sha256.tmp"
        try {
            Invoke-WebRequest -Uri $ChecksumUrl -OutFile $SumsTmp -UseBasicParsing
            $ExpectedSha = ""
            foreach ($line in (Get-Content -Path $SumsTmp -ErrorAction Stop)) {
                if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
                    if ($Matches[2] -eq $AssetName) {
                        $ExpectedSha = $Matches[1].ToLowerInvariant()
                        break
                    }
                }
            }
            Remove-Item -Force $SumsTmp -ErrorAction SilentlyContinue
            if (-not [string]::IsNullOrWhiteSpace($ExpectedSha)) {
                $ActualSha = (Get-FileHash -Path "$ExePath.tmp" -Algorithm SHA256).Hash.ToLowerInvariant()
                if ($ActualSha -ne $ExpectedSha) {
                    Remove-Item -Force "$ExePath.tmp" -ErrorAction SilentlyContinue
                    throw "[OwnCore.Ping] SHA256 mismatch for $AssetName (expected $ExpectedSha, got $ActualSha)."
                }
                Write-Host "[OwnCore.Ping] SHA256 verified: $ActualSha"
            }
        } catch {
            Remove-Item -Force $SumsTmp -ErrorAction SilentlyContinue
            if ($_.Exception.Message -like "*SHA256 mismatch*") {
                throw
            }
            Write-Host "[OwnCore.Ping] Warning: SHA256SUMS.txt unavailable, skipping checksum verification."
        }
    }

    $StagedBin = "$ExePath.tmp"
}

Write-Host "[OwnCore.Ping] Stopping existing task (if any): $TaskName"
try {
    Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false -ErrorAction SilentlyContinue
} catch {}

if (-not [string]::IsNullOrWhiteSpace($StagedBin)) {
    try {
        Get-Process -Name "owncore-agent" -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $ExePath } | Stop-Process -Force -ErrorAction SilentlyContinue
    } catch {}
    Move-Item -Force $StagedBin $ExePath
}

$AgentArgs = "--server=$ServerWs --token=$Token --mode=$Mode --spool-dir=""$SpoolDir"" --spool-max-mb=32"

Write-Host "[OwnCore.Ping] Registering startup scheduled task: $TaskName"
$Action = New-ScheduledTaskAction -Execute $ExePath -Argument $AgentArgs -WorkingDirectory $InstallDir
$Trigger = New-ScheduledTaskTrigger -AtStartup
$Settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero)
$Principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest

Register-ScheduledTask -TaskName $TaskName -Action $Action -Trigger $Trigger -Settings $Settings -Principal $Principal -Force | Out-Null
Start-ScheduledTask -TaskName $TaskName

Write-Host "[OwnCore.Ping] Agent task '$TaskName' installed and started (mode=$Mode)."
`,
		psSingleQuote(cfg.WSURL),
		psSingleQuote(token),
		psSingleQuote(cfg.Mode),
		psSingleQuote(cfg.Source),
		psSingleQuote(cfg.Version),
		psSingleQuote(cfg.ReleaseBase),
		psSingleQuote(cfg.GitHubProxy),
		psSingleQuote(cfg.HTTPBase),
	)
}

func renderLinuxUninstallScript(keepData bool) string {
	defaultKeepData := "0"
	if keepData {
		defaultKeepData = "1"
	}
	return fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

# OwnCore.Ping Agent / Probe Linux systemd uninstaller
INSTALL_BIN="/usr/local/bin/owncore-agent"
DATA_DIR="/var/lib/owncore-agent"
SERVICE_NAME="owncore-agent.service"
SERVICE_FILE="/etc/systemd/system/owncore-agent.service"
DEFAULT_KEEP_DATA=%s
KEEP_DATA="${OWNCORE_KEEP_DATA:-$DEFAULT_KEEP_DATA}"

if [ "$(id -u)" -ne 0 ]; then
  echo "[OwnCore.Ping] Error: please run this uninstaller as root (sudo)." >&2
  exit 1
fi

echo "[OwnCore.Ping] Uninstalling owncore-agent..."

if command -v systemctl >/dev/null 2>&1; then
  if systemctl list-unit-files --type=service --no-legend 2>/dev/null | awk '{print $1}' | grep -Fxq "${SERVICE_NAME}" || [ -f "${SERVICE_FILE}" ]; then
    echo "[OwnCore.Ping] Stopping and disabling ${SERVICE_NAME}..."
    systemctl stop "${SERVICE_NAME}" 2>/dev/null || true
    systemctl disable "${SERVICE_NAME}" 2>/dev/null || true
  fi
fi

if [ -f "${SERVICE_FILE}" ]; then
  rm -f "${SERVICE_FILE}"
  echo "[OwnCore.Ping] Removed systemd unit: ${SERVICE_FILE}"
fi

if command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload 2>/dev/null || true
  systemctl reset-failed "${SERVICE_NAME}" 2>/dev/null || true
fi

if command -v pkill >/dev/null 2>&1; then
  pkill -x owncore-agent 2>/dev/null || true
fi

for f in "${INSTALL_BIN}" "${INSTALL_BIN}.tmp" "${INSTALL_BIN}.sha256.tmp"; do
  if [ -e "$f" ]; then
    rm -f "$f"
    echo "[OwnCore.Ping] Removed file: $f"
  fi
done

if [ "${KEEP_DATA}" = "1" ] || [ "${KEEP_DATA}" = "true" ]; then
  echo "[OwnCore.Ping] Keeping data directory as requested: ${DATA_DIR}"
elif [ -d "${DATA_DIR}" ]; then
  rm -rf "${DATA_DIR}"
  echo "[OwnCore.Ping] Removed data directory: ${DATA_DIR}"
fi

echo "[OwnCore.Ping] Uninstall complete."
`, shSingleQuote(defaultKeepData))
}

func renderWindowsUninstallScript(keepData bool) string {
	defaultKeepData := "$false"
	if keepData {
		defaultKeepData = "$true"
	}
	return fmt.Sprintf(`# OwnCore.Ping Agent / Probe Windows PowerShell Uninstaller
param(
    [switch]$KeepData = %s
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"

if ($env:OWNCORE_KEEP_DATA -eq "1" -or $env:OWNCORE_KEEP_DATA -eq "true") {
    $KeepData = $true
}

$InstallDir = Join-Path $env:ProgramData "OwnCore.Ping"
$ExePath = Join-Path $InstallDir "owncore-agent.exe"
$TaskName = "OwnCorePingAgent"

Write-Host "[OwnCore.Ping] Uninstalling owncore-agent..."

try {
    $task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    if ($null -ne $task) {
        Write-Host "[OwnCore.Ping] Stopping and removing scheduled task: $TaskName"
        Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
        Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false -ErrorAction SilentlyContinue
    }
} catch {
    Write-Host "[OwnCore.Ping] Warning: failed to remove scheduled task '$TaskName': $($_.Exception.Message)"
}

try {
    $procs = Get-Process -Name "owncore-agent" -ErrorAction SilentlyContinue | Where-Object {
        -not $_.Path -or $_.Path -ieq $ExePath
    }
    if ($procs) {
        Write-Host "[OwnCore.Ping] Stopping running owncore-agent process..."
        $procs | Stop-Process -Force -ErrorAction SilentlyContinue
        Start-Sleep -Milliseconds 600
    }
} catch {}

foreach ($file in @($ExePath, "$ExePath.tmp", "$ExePath.sha256.tmp")) {
    if (Test-Path $file) {
        for ($i = 0; $i -lt 5; $i++) {
            try {
                Remove-Item -Force $file -ErrorAction Stop
                Write-Host "[OwnCore.Ping] Removed file: $file"
                break
            } catch {
                if ($i -eq 4) {
                    throw "[OwnCore.Ping] Failed to remove $file : $($_.Exception.Message)"
                }
                Start-Sleep -Milliseconds 400
            }
        }
    }
}

if ($KeepData) {
    Write-Host "[OwnCore.Ping] Keeping data directory as requested: $InstallDir"
} elseif (Test-Path $InstallDir) {
    Remove-Item -Recurse -Force $InstallDir -ErrorAction SilentlyContinue
    Write-Host "[OwnCore.Ping] Removed directory: $InstallDir"
}

Write-Host "[OwnCore.Ping] Uninstall complete."
`, defaultKeepData)
}
