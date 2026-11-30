param(
    [Parameter(Position = 0)]
    [ValidateSet("current", "patch", "minor", "major", "set", "sync", "verify")]
    [string]$Action = "current",

    [Parameter(Position = 1)]
    [string]$TargetVersion = ""
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
$VersionFile = Join-Path $RepoRoot "VERSION"
$GoVersionFile = Join-Path $RepoRoot "internal\version\version.go"
$PkgJsonFile = Join-Path $RepoRoot "frontend\package.json"
$PkgLockFile = Join-Path $RepoRoot "frontend\package-lock.json"
$Utf8NoBom = New-Object System.Text.UTF8Encoding $false

function Normalize-Version([string]$Raw) {
    return ($Raw.Trim() -replace '^v', '')
}

function Assert-SemVer([string]$Ver) {
    if ($Ver -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') {
        throw "Invalid semantic version '$Ver' (expected MAJOR.MINOR.PATCH)"
    }
}

function Read-RepoVersion {
    if (-not (Test-Path $VersionFile)) {
        throw "VERSION file not found: $VersionFile"
    }
    $ver = Normalize-Version (Get-Content -Raw $VersionFile)
    Assert-SemVer $ver
    return $ver
}

function Write-LF([string]$Path, [string]$Content) {
    $normalized = $Content -replace "`r`n", "`n"
    [System.IO.File]::WriteAllText($Path, $normalized, $Utf8NoBom)
}

function Sync-VersionFiles([string]$Ver) {
    Assert-SemVer $Ver

    Write-LF $VersionFile ($Ver + "`n")

    $goContent = @"
package version

// Default is the repository semantic version synchronized with the root VERSION file.
// Release builds may also override main.Version at link time via:
//
//	-ldflags "-X main.Version=<semver>"
const Default = "$Ver"
"@ + "`n"
    Write-LF $GoVersionFile $goContent

    if (Test-Path $PkgJsonFile) {
        $raw = Get-Content -Raw $PkgJsonFile
        $regex = [regex]'(?m)^(\s*"version":\s*")[^"]*(")'
        $updated = $regex.Replace($raw, "`${1}$Ver`${2}", 1)
        [System.IO.File]::WriteAllText($PkgJsonFile, $updated, $Utf8NoBom)
    }

    if (Test-Path $PkgLockFile) {
        $raw = Get-Content -Raw $PkgLockFile
        $rootRegex = [regex]'(?m)^(  "version":\s*")[^"]*(")'
        $updated = $rootRegex.Replace($raw, "`${1}$Ver`${2}", 1)
        $pkgRegex = [regex]'(?ms)(^    "":\s*\{.*?\n      "version":\s*")[^"]*(")'
        $updated = $pkgRegex.Replace($updated, "`${1}$Ver`${2}", 1)
        [System.IO.File]::WriteAllText($PkgLockFile, $updated, $Utf8NoBom)
    }
}

function Verify-VersionFiles {
    $ver = Read-RepoVersion
    $errors = @()

    if (-not (Test-Path $GoVersionFile)) {
        $errors += "Missing $GoVersionFile"
    } else {
        $goRaw = Get-Content -Raw $GoVersionFile
        if ($goRaw -notmatch '(?m)^const Default = "([^"]+)"') {
            $errors += "Could not parse Default constant in internal/version/version.go"
        } elseif ($Matches[1] -ne $ver) {
            $errors += "internal/version/version.go mismatch: got '$($Matches[1])', want '$ver'"
        }
    }

    if (Test-Path $PkgJsonFile) {
        $pkg = Get-Content -Raw $PkgJsonFile | ConvertFrom-Json
        if ($pkg.version -ne $ver) {
            $errors += "frontend/package.json mismatch: got '$($pkg.version)', want '$ver'"
        }
    }

    if (Test-Path $PkgLockFile) {
        $lockRaw = Get-Content -Raw $PkgLockFile
        $rootVer = ""
        $pkgVer = ""
        if ($lockRaw -match '(?m)^  "version":\s*"([^"]*)"') {
            $rootVer = $Matches[1]
        }
        if ($lockRaw -match '(?ms)^    "":\s*\{.*?\n      "version":\s*"([^"]*)"') {
            $pkgVer = $Matches[1]
        }
        if ($rootVer -ne $ver -or $pkgVer -ne $ver) {
            $errors += "frontend/package-lock.json mismatch: root='$rootVer', pkg='$pkgVer', want '$ver'"
        }
    }

    if ($errors.Count -gt 0) {
        foreach ($e in $errors) { Write-Error $e -ErrorAction Continue }
        throw "Version verification failed. Run .\scripts\bump-version.ps1 sync to fix."
    }

    Write-Output "Version verified: $ver"
}

switch ($Action) {
    "current" {
        Write-Output (Read-RepoVersion)
    }
    "patch" {
        $cur = Read-RepoVersion
        $parts = $cur.Split(".") | ForEach-Object { [int]$_ }
        $next = "{0}.{1}.{2}" -f $parts[0], $parts[1], ($parts[2] + 1)
        Sync-VersionFiles $next
        Write-Output $next
    }
    "minor" {
        $cur = Read-RepoVersion
        $parts = $cur.Split(".") | ForEach-Object { [int]$_ }
        $next = "{0}.{1}.0" -f $parts[0], ($parts[1] + 1)
        Sync-VersionFiles $next
        Write-Output $next
    }
    "major" {
        $cur = Read-RepoVersion
        $parts = $cur.Split(".") | ForEach-Object { [int]$_ }
        $next = "{0}.0.0" -f ($parts[0] + 1)
        Sync-VersionFiles $next
        Write-Output $next
    }
    "set" {
        if ([string]::IsNullOrWhiteSpace($TargetVersion)) {
            throw "TargetVersion is required for 'set' action"
        }
        $next = Normalize-Version $TargetVersion
        Sync-VersionFiles $next
        Write-Output $next
    }
    "sync" {
        $cur = Read-RepoVersion
        Sync-VersionFiles $cur
        Write-Output $cur
    }
    "verify" {
        Verify-VersionFiles
    }
}
