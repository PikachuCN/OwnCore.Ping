#!/bin/sh
set -eu

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
VERSION_FILE="${REPO_ROOT}/VERSION"
GO_VERSION_FILE="${REPO_ROOT}/internal/version/version.go"
PKG_JSON="${REPO_ROOT}/frontend/package.json"
PKG_LOCK="${REPO_ROOT}/frontend/package-lock.json"

usage() {
  cat >&2 <<'EOF'
Usage: scripts/bump-version.sh <command> [args]

Commands:
  current                 Print current SemVer from VERSION
  patch [--base X.Y.Z]    Increment patch version and sync all version files
  minor [--base X.Y.Z]    Increment minor version and sync all version files
  major [--base X.Y.Z]    Increment major version and sync all version files
  set <X.Y.Z>             Set explicit version and sync all version files
  sync                    Sync all version files to match VERSION
  verify                  Verify all version files match VERSION
  compare <v1> <v2>       Print 1 if v1 > v2, 0 if equal, -1 if v1 < v2
EOF
  exit 1
}

strip_v() {
  printf '%s' "$1" | tr -d ' \t\r\n' | sed 's/^v//'
}

is_valid_semver() {
  printf '%s' "$1" | awk '/^[0-9]+\.[0-9]+\.[0-9]+$/ { ok = 1 } END { exit ok ? 0 : 1 }'
}

compare_semver() {
  v1="$(strip_v "$1")"
  v2="$(strip_v "$2")"
  if ! is_valid_semver "$v1" || ! is_valid_semver "$v2"; then
    echo "Invalid semver comparison: '$v1' vs '$v2'" >&2
    exit 1
  fi
  awk -v a="$v1" -v b="$v2" 'BEGIN {
    split(a, av, ".")
    split(b, bv, ".")
    for (i = 1; i <= 3; i++) {
      ai = av[i] + 0
      bi = bv[i] + 0
      if (ai > bi) { print 1; exit }
      if (ai < bi) { print -1; exit }
    }
    print 0
  }'
}

read_version() {
  if [ ! -f "${VERSION_FILE}" ]; then
    echo "VERSION file not found: ${VERSION_FILE}" >&2
    exit 1
  fi
  v="$(strip_v "$(cat "${VERSION_FILE}")")"
  if ! is_valid_semver "$v"; then
    echo "Invalid version in ${VERSION_FILE}: '$v'" >&2
    exit 1
  fi
  printf '%s\n' "$v"
}

sync_files() {
  ver="$1"
  if ! is_valid_semver "$ver"; then
    echo "Invalid semver: '$ver'" >&2
    exit 1
  fi

  printf '%s\n' "$ver" > "${VERSION_FILE}"

  mkdir -p "$(dirname "${GO_VERSION_FILE}")"
  cat > "${GO_VERSION_FILE}" <<EOF
package version

// Default is the repository semantic version synchronized with the root VERSION file.
// Release builds may also override main.Version at link time via:
//
//	-ldflags "-X main.Version=<semver>"
const Default = "${ver}"
EOF

  if [ -f "${PKG_JSON}" ]; then
    awk -v ver="$ver" '
      !done && /^[[:space:]]*"version":[[:space:]]*"[^"]*"/ {
        sub(/"version":[[:space:]]*"[^"]*"/, "\"version\": \"" ver "\"")
        done = 1
      }
      { print }
    ' "${PKG_JSON}" > "${PKG_JSON}.tmp"
    mv "${PKG_JSON}.tmp" "${PKG_JSON}"
  fi

  if [ -f "${PKG_LOCK}" ]; then
    awk -v ver="$ver" '
      !root_done && /^  "version":[[:space:]]*"[^"]*"/ {
        sub(/"version":[[:space:]]*"[^"]*"/, "\"version\": \"" ver "\"")
        root_done = 1
      }
      /^    "":[[:space:]]*\{/ { in_root_pkg = 1 }
      in_root_pkg && !pkg_done && /^      "version":[[:space:]]*"[^"]*"/ {
        sub(/"version":[[:space:]]*"[^"]*"/, "\"version\": \"" ver "\"")
        pkg_done = 1
        in_root_pkg = 0
      }
      { print }
    ' "${PKG_LOCK}" > "${PKG_LOCK}.tmp"
    mv "${PKG_LOCK}.tmp" "${PKG_LOCK}"
  fi
}

bump_semver() {
  kind="$1"
  base="$2"
  if ! is_valid_semver "$base"; then
    echo "Invalid base semver: '$base'" >&2
    exit 1
  fi
  awk -v kind="$kind" -v base="$base" 'BEGIN {
    split(base, v, ".")
    maj = v[1] + 0
    min = v[2] + 0
    pat = v[3] + 0
    if (kind == "major") {
      maj++; min = 0; pat = 0
    } else if (kind == "minor") {
      min++; pat = 0
    } else if (kind == "patch") {
      pat++
    } else {
      exit 1
    }
    printf "%d.%d.%d\n", maj, min, pat
  }'
}

verify_files() {
  ver="$(read_version)"
  status=0

  if [ -f "${GO_VERSION_FILE}" ]; then
    go_ver="$(awk -F'"' '/^const Default = "/ { print $2; exit }' "${GO_VERSION_FILE}" | tr -d '\r')"
    if [ "${go_ver}" != "${ver}" ]; then
      echo "Version mismatch in internal/version/version.go: got '${go_ver}', want '${ver}'" >&2
      status=1
    fi
  else
    echo "Missing ${GO_VERSION_FILE}" >&2
    status=1
  fi

  if [ -f "${PKG_JSON}" ]; then
    pkg_ver="$(awk -F'"' '/^[[:space:]]*"version":[[:space:]]*"/ { print $4; exit }' "${PKG_JSON}" | tr -d '\r')"
    if [ "${pkg_ver}" != "${ver}" ]; then
      echo "Version mismatch in frontend/package.json: got '${pkg_ver}', want '${ver}'" >&2
      status=1
    fi
  fi

  if [ -f "${PKG_LOCK}" ]; then
    lock_root="$(awk -F'"' '/^  "version":[[:space:]]*"/ { print $4; exit }' "${PKG_LOCK}" | tr -d '\r')"
    lock_pkg="$(awk -F'"' '
      /^    "":[[:space:]]*\{/ { in_root = 1; next }
      in_root && /^      "version":[[:space:]]*"/ { print $4; exit }
    ' "${PKG_LOCK}" | tr -d '\r')"
    if [ "${lock_root}" != "${ver}" ] || [ "${lock_pkg}" != "${ver}" ]; then
      echo "Version mismatch in frontend/package-lock.json: root='${lock_root}', pkg='${lock_pkg}', want '${ver}'" >&2
      status=1
    fi
  fi

  if [ "${status}" -ne 0 ]; then
    echo "Run ./scripts/bump-version.sh sync to fix version drift." >&2
    exit 1
  fi
  printf 'Version verified: %s\n' "${ver}"
}

CMD="${1:-}"
[ -n "${CMD}" ] || usage
shift

case "${CMD}" in
  current)
    read_version
    ;;
  patch|minor|major)
    BASE=""
    if [ "${1:-}" = "--base" ]; then
      [ -n "${2:-}" ] || usage
      BASE="$(strip_v "$2")"
    else
      BASE="$(read_version)"
    fi
    NEW_VER="$(bump_semver "${CMD}" "${BASE}")"
    sync_files "${NEW_VER}"
    printf '%s\n' "${NEW_VER}"
    ;;
  set)
    [ -n "${1:-}" ] || usage
    NEW_VER="$(strip_v "$1")"
    sync_files "${NEW_VER}"
    printf '%s\n' "${NEW_VER}"
    ;;
  sync)
    CUR_VER="$(read_version)"
    sync_files "${CUR_VER}"
    printf '%s\n' "${CUR_VER}"
    ;;
  verify)
    verify_files
    ;;
  compare)
    [ -n "${1:-}" ] && [ -n "${2:-}" ] || usage
    compare_semver "$1" "$2"
    ;;
  *)
    usage
    ;;
esac
