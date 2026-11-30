param(
    [switch]$SkipFrontend,
    [string]$Version = "1.0.0"
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $RepoRoot

try {
    if (-not $SkipFrontend) {
        Write-Host "[1/4] Building frontend SPA (frontend/dist)..."
        if (-not (Test-Path "frontend\node_modules")) {
            npm --prefix frontend install
            if ($LASTEXITCODE -ne 0) { throw "npm install failed" }
        }
        npm --prefix frontend run build
        if ($LASTEXITCODE -ne 0) { throw "frontend build failed" }
    } else {
        Write-Host "[1/4] Skipping frontend build (-SkipFrontend)."
    }

    New-Item -ItemType Directory -Force -Path "build" | Out-Null
    $env:CGO_ENABLED = "0"
    $ldflags = "-s -w -X main.Version=$Version"

    Write-Host "[2/4] Verifying owncore-agent has no SQLite dependency..."
    $agentDeps = go list -deps ./cmd/owncore-agent
    if ($LASTEXITCODE -ne 0) { throw "go list -deps ./cmd/owncore-agent failed" }
    if ($agentDeps -match "modernc\.org/sqlite") {
        throw "Invariant violation: cmd/owncore-agent imports modernc.org/sqlite"
    }

    $targets = @(
        @{ Name = "owncore-ping.exe";           Pkg = "./cmd/owncore-ping";  OS = "windows"; Arch = "amd64" },
        @{ Name = "owncore-ping-linux-amd64";   Pkg = "./cmd/owncore-ping";  OS = "linux";   Arch = "amd64" },
        @{ Name = "owncore-agent.exe";          Pkg = "./cmd/owncore-agent"; OS = "windows"; Arch = "amd64" },
        @{ Name = "owncore-agent-linux-amd64";  Pkg = "./cmd/owncore-agent"; OS = "linux";   Arch = "amd64" },
        @{ Name = "owncore-agent-linux-arm64";  Pkg = "./cmd/owncore-agent"; OS = "linux";   Arch = "arm64" }
    )

    Write-Host "[3/4] Compiling pure-Go (CGO_ENABLED=0) binaries..."
    foreach ($t in $targets) {
        $outPath = Join-Path "build" $t.Name
        Write-Host ("  -> {0} ({1}/{2})" -f $outPath, $t.OS, $t.Arch)
        $env:GOOS = $t.OS
        $env:GOARCH = $t.Arch
        go build -trimpath -ldflags $ldflags -o $outPath $t.Pkg
        if ($LASTEXITCODE -ne 0) { throw "go build failed for $($t.Name)" }
    }

    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue

    Write-Host "[4/4] Build artifacts:"
    Get-ChildItem -Path "build" | Sort-Object Name | ForEach-Object {
        $mb = [math]::Round($_.Length / 1MB, 2)
        Write-Host ("  {0,-32} {1,8} MB" -f $_.Name, $mb)
    }
}
finally {
    Pop-Location
}
