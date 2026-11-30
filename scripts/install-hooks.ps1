$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $RepoRoot

try {
    git config core.hooksPath .githooks
    if ($LASTEXITCODE -ne 0) {
        throw "git config core.hooksPath failed"
    }
    Write-Host "[OwnCore.Ping] 已启用本地自动版本号 Git Hooks (core.hooksPath=.githooks)"
    Write-Host "[OwnCore.Ping] 后续每次 git commit 将自动递增 VERSION（支持提交信息中的 [minor] / [major] / [skip version]）"
}
finally {
    Pop-Location
}
