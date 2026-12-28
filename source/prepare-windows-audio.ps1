$ErrorActionPreference = 'Stop'

# Use a private module copy so the pinned module cache stays pristine.
$moduleJson = & "$PSScriptRoot/go.ps1" mod download -json github.com/ebitengine/oto/v3
if ($LASTEXITCODE -ne 0) { throw 'Cannot locate pinned Oto source' }
$module = $moduleJson | ConvertFrom-Json
$source = Join-Path $module.Dir 'driver_wasapi_windows.go'
$driver = [IO.File]::ReadAllText($source).Replace("`r`n", "`n")

# Keep transient endpoint failures recoverable until Windows restores an output.
$changes = [ordered]@{
    '(?m)^\t// wasapiRestartRetryLimit caps[^\n]*\n(?:\t//[^\n]*\n)*\twasapiRestartRetryLimit = 24\n\n' = ''
    'else if !errors\.Is\(err, _AUDCLNT_E_DEVICE_INVALIDATED\) && !errors\.Is\(err, _AUDCLNT_E_RESOURCES_INVALIDATED\) && !errors\.Is\(err, errDeviceSwitched\) && !errors\.Is\(err, _RPC_E_DISCONNECTED\) \{' = 'else if !isWASAPIDeviceTransientError(err) && !errors.Is(err, errDeviceSwitched) {'
    'return errors\.Is\(err, errDeviceNotFound\) \|\|' = 'return errors.Is(err, errDeviceNotFound) || errors.Is(err, _E_NOTFOUND) ||'
    'Recreate it, retrying transient failures a\n\t// bounded number of times\.' = 'Recreate it when the default output returns.'
    '(?m)^\tvar retryCount int\n|^\t\t\tretryCount = 0\n|^\t\t\tretryCount\+\+\n\t\t\tif retryCount >= wasapiRestartRetryLimit \{\n\t\t\t\treturn err\n\t\t\t\}\n' = ''
    'Pause retrying entirely while suspended, and reset the retry count on\n\t\t// resume: a long suspend must not make the next resume give up\n\t\t// immediately\.' = 'Pause retries during suspension and try immediately after resume.'
}
foreach ($pattern in $changes.Keys) {
    $expected = 1
    if ($pattern.Contains('var retryCount')) { $expected = 3 }
    if ([regex]::Matches($driver, $pattern).Count -ne $expected) {
        throw "Oto WASAPI source changed in $($module.Version). Review the recovery patch."
    }
    $driver = [regex]::Replace($driver, $pattern, $changes[$pattern])
}

$folder = [IO.Directory]::CreateDirectory((Join-Path $PSScriptRoot '.tools/windows-audio'))
$copy = Join-Path $folder.FullName (Split-Path -Leaf $module.Dir)
if (-not (Test-Path -LiteralPath (Join-Path $copy 'go.mod'))) {
    Copy-Item -LiteralPath $module.Dir -Destination $copy -Recurse
}
$patched = Join-Path $copy 'driver_wasapi_windows.go'
[IO.File]::SetAttributes($patched, [IO.FileAttributes]::Normal)
$utf8 = New-Object System.Text.UTF8Encoding($false)
[IO.File]::WriteAllText($patched, $driver, $utf8)
$modfile = Join-Path $folder.FullName 'yago.mod'
[IO.File]::Copy((Join-Path $PSScriptRoot 'go.mod'), $modfile, $true)
[IO.File]::Copy((Join-Path $PSScriptRoot 'go.sum'), (Join-Path $folder.FullName 'yago.sum'), $true)
$replacement = './.tools/windows-audio/' + (Split-Path -Leaf $module.Dir)
& "$PSScriptRoot/go.ps1" mod edit "-modfile=$modfile" "-replace=github.com/ebitengine/oto/v3=$replacement"
if ($LASTEXITCODE -ne 0) { throw 'Cannot configure patched Oto module' }
$modfile
