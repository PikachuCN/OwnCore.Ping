#!/bin/sh
set -eu

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

chmod +x .githooks/prepare-commit-msg .githooks/commit-msg \
  scripts/bump-version.sh scripts/install-hooks.sh scripts/release.sh scripts/build.sh

git config core.hooksPath .githooks
printf '[OwnCore.Ping] 已启用本地自动版本号 Git Hooks (core.hooksPath=.githooks)\n'
printf '[OwnCore.Ping] 后续每次 git commit 将自动递增 VERSION（支持提交信息中的 [minor] / [major] / [skip version]）\n'
