param(
    [ValidateSet("community", "enterprise")]
    [string]$Edition = "community",
    [string]$Version = "0.1.0"
)

$ErrorActionPreference = "Stop"

Write-Host "==> Building web UI..."
Push-Location web
if (-not (Test-Path "node_modules\.bin\vite.cmd")) {
    npm ci --no-audit --no-fund
}
npm run build
Pop-Location

Write-Host "==> Building Rust kio-engine (release)..."
$rustArgs = @("build", "--manifest-path", "engine/Cargo.toml", "--release")
$installedTargets = rustup target list --installed 2>$null
if ($LASTEXITCODE -eq 0 -and ($installedTargets -contains "x86_64-pc-windows-gnu")) {
    $rustArgs += @("--target", "x86_64-pc-windows-gnu")
}
cargo @rustArgs
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Write-Host "==> Building Go binary (CGO_ENABLED=1, edition=$Edition, version=$Version)..."
$env:CGO_ENABLED = "1"
New-Item -ItemType Directory -Force -Path dist | Out-Null
$goArgs = @("build", "-trimpath", "-ldflags", "-s -w -X main.Version=$Version")
if ($Edition -eq "enterprise") {
    $goArgs += @("-tags", "enterprise")
}
$goArgs += @("-o", "dist/kio.exe", "./cmd/kio")
go @goArgs
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Write-Host "==> Done: dist/kio.exe ($Edition $Version)"
