param(
    [ValidateSet("", "patch", "minor", "major")]
    [string]$Bump = "",

    [string]$Version = "",

    [string]$Remote = "origin",

    [switch]$AllowDirty,

    [switch]$DryRun
)

$ErrorActionPreference = "Stop"

if ($Bump -ne "" -and $Version -ne "") {
    throw "Cannot specify both -Bump and -Version."
}

$RepoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $RepoRoot

try {
    if (-not $AllowDirty) {
        $dirty = git status --porcelain
        if ($LASTEXITCODE -ne 0) { throw "git status failed" }
        if ($dirty) {
            throw "Working tree is not clean. Commit or stash changes first (or pass -AllowDirty)."
        }
    }

    $branch = (git rev-parse --abbrev-ref HEAD).Trim()
    if ($LASTEXITCODE -ne 0) { throw "git rev-parse failed" }

    $targetVersion = ""
    if ($Version -ne "") {
        $normalized = $Version.Trim() -replace '^v', ''
        if ($normalized -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') {
            throw "Invalid version '$Version' (expected MAJOR.MINOR.PATCH)"
        }
        if ($DryRun) {
            $targetVersion = $normalized
            Write-Host "[dry-run] Would set version to $targetVersion, commit, and push $branch"
        } else {
            $targetVersion = (& "$PSScriptRoot\bump-version.ps1" set $normalized | Select-Object -Last 1).Trim()
            git add VERSION internal/version/version.go frontend/package.json
            if (Test-Path "frontend\package-lock.json") {
                git add frontend/package-lock.json
            }
            git diff --cached --quiet
            if ($LASTEXITCODE -ne 0) {
                $env:SKIP_VERSION_BUMP = "1"
                try {
                    git commit -m "chore(release): 准备发布版本 v$targetVersion [skip version]"
                    if ($LASTEXITCODE -ne 0) { throw "git commit failed" }
                } finally {
                    Remove-Item Env:SKIP_VERSION_BUMP -ErrorAction SilentlyContinue
                }
            }
        }
    } elseif ($Bump -ne "") {
        $cur = (& "$PSScriptRoot\bump-version.ps1" current | Select-Object -Last 1).Trim()
        if ($DryRun) {
            Write-Host "[dry-run] Would bump ($Bump) from $cur, commit, tag, and push to $Remote"
            return
        }
        $targetVersion = (& "$PSScriptRoot\bump-version.ps1" $Bump | Select-Object -Last 1).Trim()
        git add VERSION internal/version/version.go frontend/package.json
        if (Test-Path "frontend\package-lock.json") {
            git add frontend/package-lock.json
        }
        $env:SKIP_VERSION_BUMP = "1"
        try {
            git commit -m "chore(release): 准备发布版本 v$targetVersion [skip version]"
            if ($LASTEXITCODE -ne 0) { throw "git commit failed" }
        } finally {
            Remove-Item Env:SKIP_VERSION_BUMP -ErrorAction SilentlyContinue
        }
    } else {
        & "$PSScriptRoot\bump-version.ps1" verify | Out-Null
        $targetVersion = (& "$PSScriptRoot\bump-version.ps1" current | Select-Object -Last 1).Trim()
    }

    $tag = "v$targetVersion"
    git rev-parse -q --verify "refs/tags/$tag" 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) {
        throw "Local tag $tag already exists."
    }

    if ($DryRun) {
        $shortSha = (git rev-parse --short HEAD).Trim()
        Write-Host "[dry-run] Would push branch $branch to $Remote"
        Write-Host "[dry-run] Would create annotated tag $tag at $shortSha"
        Write-Host "[dry-run] Would run: git push $Remote $tag"
        return
    }

    Write-Host "[OwnCore.Ping] Pushing branch $branch to $Remote..."
    git push $Remote $branch
    if ($LASTEXITCODE -ne 0) { throw "git push branch failed" }

    Write-Host "[OwnCore.Ping] Creating annotated tag $tag..."
    git tag -a $tag -m "Release $tag"
    if ($LASTEXITCODE -ne 0) { throw "git tag failed" }

    Write-Host "[OwnCore.Ping] Pushing tag $tag to $Remote to trigger GitHub Release workflow..."
    git push $Remote $tag
    if ($LASTEXITCODE -ne 0) { throw "git push tag failed" }

    Write-Host "[OwnCore.Ping] Release tag $tag pushed. Monitor progress in GitHub Actions."
}
finally {
    Pop-Location
}
