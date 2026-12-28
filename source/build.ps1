param([string]$OutputPath = 'YaGo.exe')

$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    & ./build-icons.ps1
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    $modfile = & ./prepare-windows-audio.ps1
    & ./go.ps1 build -mod=readonly -buildvcs=false -trimpath "-modfile=$modfile" -ldflags '-s -w -H=windowsgui' -o $OutputPath .
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally { Pop-Location }
