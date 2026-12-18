param(
    [string]$ToolsDir = (Join-Path $PSScriptRoot "tools")
)

$ErrorActionPreference = "Stop"

# Start clean so old flattened DLLs don't conflict with GimConv's lib/ layout.
if (Test-Path $ToolsDir) {
    Remove-Item -Path $ToolsDir -Recurse -Force
}
New-Item -ItemType Directory -Force -Path $ToolsDir | Out-Null

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("vita2ctf-tools-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null

try {
    Write-Host "Installing external CLI tools into $ToolsDir ..."

    # 1. RCOMage v1.1.1 (includes rcomage.exe, GimConv.exe + lib/, and built-in vagenc)
    $rcoArchive = Join-Path $tmpDir "rcomage-v1.1.1.7z"
    $rcoExtract = Join-Path $tmpDir "rcomage"
    Write-Host "[1/2] Downloading RCOMage v1.1.1 (kakaroto/RCOMage)..."
    Invoke-WebRequest -Uri "https://github.com/kakaroto/RCOMage/releases/download/1.1.1/rcomage-v1.1.1.7z" -OutFile $rcoArchive

    $sevenZip = Get-Command 7z -ErrorAction SilentlyContinue
    if (-not $sevenZip) {
        throw "7z is required to extract rcomage-v1.1.1.7z. Install it via 'scoop install 7zip' or 'winget install 7zip.7zip'."
    }
    New-Item -ItemType Directory -Force -Path $rcoExtract | Out-Null
    & $sevenZip.Source x $rcoArchive "-o$rcoExtract" -y | Out-Null

    # Preserve internal directory layout (e.g. lib/ for GimConv plugins and ini files for rcomage).
    $entries = Get-ChildItem -Path $rcoExtract
    $sourceRoot = $rcoExtract
    if ($entries.Count -eq 1 -and $entries[0].PSIsContainer) {
        $sourceRoot = $entries[0].FullName
    }
    Copy-Item -Path (Join-Path $sourceRoot "*") -Destination $ToolsDir -Recurse -Force
    Write-Host "      RCOMage + GimConv installed."

    # 2. vgmstream-cli (official GitHub latest release, Windows x64)
    $vgmArchive = Join-Path $tmpDir "vgmstream-win64.zip"
    $vgmExtract = Join-Path $tmpDir "vgmstream"
    Write-Host "[2/2] Downloading vgmstream-cli (latest Windows x64)..."
    Invoke-WebRequest -Uri "https://github.com/vgmstream/vgmstream/releases/latest/download/vgmstream-win64.zip" -OutFile $vgmArchive
    Expand-Archive -Path $vgmArchive -DestinationPath $vgmExtract -Force

    Copy-Item -Path (Join-Path $vgmExtract "*") -Destination $ToolsDir -Recurse -Force
    Write-Host "      vgmstream-cli installed."

    Write-Host ""
    Write-Host "Installation complete in ${ToolsDir}:"
    Get-ChildItem -Path $ToolsDir | Select-Object Mode, Name, Length | Format-Table -AutoSize
}
finally {
    if (Test-Path $tmpDir) {
        Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
