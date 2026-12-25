# The certum-sign action's `files` input, signed: one path or wildcard per line (FILES), each
# line resolved to at least one file, the whole list handed to sign.ps1 with each file its own
# argument.
#
#   FILES="out/*.exe`nother.dll" sign-files.ps1
#
# The call splats a variable (`& sign.ps1 @list`). `& sign.ps1 @(...)` is an array expression,
# which hands sign.ps1 one argument holding every path: v0.3.188's release failed on it. The
# pull requests' Desktop Player (windows) job runs this with MAKTABA_WIN_SIGN_DRY_RUN=1 and
# counts the files sign.ps1 saw.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$paths = foreach ($line in ("$env:FILES" -split "`r?`n")) {
    $p = $line.Trim()
    if (-not $p) { continue }
    $found = @(Resolve-Path -Path $p -ErrorAction SilentlyContinue | ForEach-Object { $_.ProviderPath })
    if ($found.Count -eq 0) { throw "nothing to sign matches $p" }
    $found
}
$list = @($paths | Sort-Object -Unique)
if ($list.Count -eq 0) { throw 'FILES names no file to sign' }
& (Join-Path $PSScriptRoot 'sign.ps1') @list
