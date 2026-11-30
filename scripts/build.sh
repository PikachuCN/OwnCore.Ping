#!/usr/bin/env bash
set -euo pipefail

SKIP_FRONTEND=0
VERSION=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --skip-frontend)
      SKIP_FRONTEND=1
      shift
      ;;
    --version)
      VERSION="$2"
      shift 2
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

if [[ -z "${VERSION}" ]]; then
  if [[ -f "VERSION" ]]; then
    VERSION="$(tr -d ' \t\r\n' < VERSION | sed 's/^v//')"
  else
    VERSION="1.0.0"
  fi
else
  VERSION="${VERSION#v}"
fi

if [[ "${SKIP_FRONTEND}" -eq 0 ]]; then
  echo "[1/4] Building frontend SPA (frontend/dist) for v${VERSION}..."
  if [[ ! -d "frontend/node_modules" ]]; then
    npm --prefix frontend install
  fi
  npm --prefix frontend run build
else
  echo "[1/4] Skipping frontend build (--skip-frontend) for v${VERSION}."
fi

mkdir -p build
export CGO_ENABLED=0
LDFLAGS="-s -w -X main.Version=${VERSION}"

echo "[2/4] Verifying owncore-agent has no SQLite or embedded web UI dependency..."
AGENT_DEPS="$(go list -deps ./cmd/owncore-agent)"
if printf '%s\n' "${AGENT_DEPS}" | grep -Eq '(modernc\.org/sqlite|^owncore\.ping$)'; then
  echo "Invariant violation: cmd/owncore-agent imports modernc.org/sqlite or root embedded web UI package" >&2
  exit 1
fi

build_target() {
  local name="$1"
  local pkg="$2"
  local goos="$3"
  local goarch="$4"
  echo "  -> build/${name} (${goos}/${goarch})"
  GOOS="${goos}" GOARCH="${goarch}" CGO_ENABLED=0 go build -trimpath -ldflags "${LDFLAGS}" -o "build/${name}" "${pkg}"
}

echo "[3/4] Compiling pure-Go (CGO_ENABLED=0) binaries (v${VERSION})..."
build_target "owncore-ping-linux-amd64"  "./cmd/owncore-ping"  "linux"   "amd64"
build_target "owncore-ping-linux-arm64"  "./cmd/owncore-ping"  "linux"   "arm64"
build_target "owncore-ping.exe"          "./cmd/owncore-ping"  "windows" "amd64"
build_target "owncore-agent-linux-amd64" "./cmd/owncore-agent" "linux"   "amd64"
build_target "owncore-agent-linux-arm64" "./cmd/owncore-agent" "linux"   "arm64"
build_target "owncore-agent.exe"         "./cmd/owncore-agent" "windows" "amd64"

echo "[4/4] Build artifacts:"
ls -lh build/
