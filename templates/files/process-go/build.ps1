# Build the extension process for the current platform into bin/<os>/<arch>/<exe>.
$ErrorActionPreference = 'Stop'

Push-Location $PSScriptRoot
try {
    $goos = (& go env GOOS).Trim()
    $goarch = (& go env GOARCH).Trim()
    $exe = if ($goos -eq 'windows') { 'extension.exe' } else { 'extension' }
    $outDir = Join-Path 'bin' (Join-Path $goos $goarch)
    New-Item -ItemType Directory -Force -Path $outDir | Out-Null
    & go build -trimpath -o (Join-Path $outDir $exe) ./process
    Write-Host "built $(Join-Path $outDir $exe)"
} finally {
    Pop-Location
}
