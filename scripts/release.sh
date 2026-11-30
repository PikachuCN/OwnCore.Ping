#!/usr/bin/env bash
set -euo pipefail

BUMP=""
EXPLICIT_VERSION=""
REMOTE="origin"
DRY_RUN=0
ALLOW_DIRTY=0

usage() {
  cat >&2 <<'EOF'
Usage: scripts/release.sh [options]

Options:
  --bump <patch|minor|major>  Bump version and commit before tagging
  --version <X.Y.Z>           Set explicit version and commit before tagging
  --remote <name>             Git remote to push to (default: origin)
  --allow-dirty               Allow tagging with uncommitted working tree changes
  --dry-run                   Print planned actions without changing git state
  -h, --help                  Show this help message
EOF
  exit 1
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bump)
      BUMP="${2:-}"
      shift 2
      ;;
    --version)
      EXPLICIT_VERSION="${2:-}"
      shift 2
      ;;
    --remote)
      REMOTE="${2:-origin}"
      shift 2
      ;;
    --allow-dirty)
      ALLOW_DIRTY=1
      shift
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    -h|--help)
      usage
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage
      ;;
  esac
done

if [[ -n "${BUMP}" && -n "${EXPLICIT_VERSION}" ]]; then
  echo "Error: --bump and --version cannot be used together." >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

if [[ "${ALLOW_DIRTY}" -eq 0 ]]; then
  if [[ -n "$(git status --porcelain)" ]]; then
    echo "Error: working tree is not clean. Commit or stash changes first (or pass --allow-dirty)." >&2
    exit 1
  fi
fi

CURRENT_BRANCH="$(git rev-parse --abbrev-ref HEAD)"
TARGET_VERSION=""

if [[ -n "${EXPLICIT_VERSION}" ]]; then
  if [[ "${DRY_RUN}" -eq 1 ]]; then
    TARGET_VERSION="${EXPLICIT_VERSION#v}"
    echo "[dry-run] Would set version to ${TARGET_VERSION}, commit, and push ${CURRENT_BRANCH}"
  else
    TARGET_VERSION="$(sh scripts/bump-version.sh set "${EXPLICIT_VERSION}")"
    git add VERSION internal/version/version.go frontend/package.json
    [[ -f frontend/package-lock.json ]] && git add frontend/package-lock.json
    if ! git diff --cached --quiet; then
      SKIP_VERSION_BUMP=1 git commit -m "chore(release): 准备发布版本 v${TARGET_VERSION} [skip version]"
      git push "${REMOTE}" "${CURRENT_BRANCH}"
    fi
  fi
elif [[ -n "${BUMP}" ]]; then
  if [[ "${DRY_RUN}" -eq 1 ]]; then
    CUR_VER="$(sh scripts/bump-version.sh current)"
    echo "[dry-run] Would bump (${BUMP}) from ${CUR_VER}, commit, tag, and push to ${REMOTE}"
    exit 0
  else
    TARGET_VERSION="$(sh scripts/bump-version.sh "${BUMP}")"
    git add VERSION internal/version/version.go frontend/package.json
    [[ -f frontend/package-lock.json ]] && git add frontend/package-lock.json
    SKIP_VERSION_BUMP=1 git commit -m "chore(release): 准备发布版本 v${TARGET_VERSION} [skip version]"
    git push "${REMOTE}" "${CURRENT_BRANCH}"
  fi
else
  sh scripts/bump-version.sh verify
  TARGET_VERSION="$(sh scripts/bump-version.sh current)"
fi

TAG="v${TARGET_VERSION}"

if git rev-parse -q --verify "refs/tags/${TAG}" >/dev/null 2>&1; then
  echo "Error: local tag ${TAG} already exists." >&2
  exit 1
fi

if [[ "${DRY_RUN}" -eq 1 ]]; then
  echo "[dry-run] Would push branch ${CURRENT_BRANCH} to ${REMOTE}"
  echo "[dry-run] Would create annotated tag ${TAG} at $(git rev-parse --short HEAD)"
  echo "[dry-run] Would run: git push ${REMOTE} ${TAG}"
  exit 0
fi

echo "[OwnCore.Ping] Pushing branch ${CURRENT_BRANCH} to ${REMOTE}..."
git push "${REMOTE}" "${CURRENT_BRANCH}"

echo "[OwnCore.Ping] Creating annotated tag ${TAG}..."
git tag -a "${TAG}" -m "Release ${TAG}"

echo "[OwnCore.Ping] Pushing tag ${TAG} to ${REMOTE} to trigger GitHub Release workflow..."
git push "${REMOTE}" "${TAG}"

echo "[OwnCore.Ping] Release tag ${TAG} pushed. Monitor progress in GitHub Actions."
