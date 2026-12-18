param(
    [string]$Version = "v0.1.0",
    [string]$OutDir = "dist"
)

$ErrorActionPreference = "Stop"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$targets = @(
    @{ GOOS = "windows"; GOARCH = "amd64"; File = "vita2ctf-windows-amd64.exe" },
    @{ GOOS = "linux";   GOARCH = "amd64"; File = "vita2ctf-linux-amd64" }
)

foreach ($t in $targets) {
    $env:GOOS = $t.GOOS
    $env:GOARCH = $t.GOARCH
    $env:CGO_ENABLED = "0"
    $outFile = Join-Path $OutDir $t.File
    Write-Host "Building $outFile (GOOS=$($t.GOOS) GOARCH=$($t.GOARCH) version=$Version)..."
    go build -trimpath -ldflags "-s -w -X main.version=$Version" -o $outFile ./cmd/vita2ctf
}

Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
Write-Host "Build succeeded:"
Get-ChildItem -Path $OutDir -File | Select-Object Name, Length | Format-Table -AutoSize
