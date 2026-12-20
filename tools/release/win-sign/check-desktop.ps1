# What the Windows desktop app's signing was meant to sign is signed: the NSIS installer,
# Maktaba.exe and the payload's own programs, each by the certificate in MAKTABA_WIN_SIGN_THUMB,
# with a timestamp and a chain Windows trusts (sign.ps1 with MAKTABA_WIN_SIGN_VERIFY_ONLY=1:
# signtool verify /pa).
#
#   check-desktop.ps1 -Setup <...-setup.exe> -Server <build\win-app\server>
#
# desktop-release.yml's Windows leg runs it after tauri's build; so does a pull request's Windows
# app job (build-app.sh), signed with a throwaway certificate (test-cert.ps1).
param(
    [Parameter(Mandatory = $true)][string]$Setup,
    [Parameter(Mandatory = $true)][string]$Server
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$setupExe = (Get-Item -LiteralPath $Setup).FullName
$target = Split-Path -Parent (Split-Path -Parent (Split-Path -Parent $setupExe))
$files = @($setupExe) +
    @((Get-Item -LiteralPath (Join-Path $target 'Maktaba.exe')).FullName) +
    @(Get-ChildItem -LiteralPath (Join-Path $Server 'bin') -Filter 'maktaba-*.exe' -File | ForEach-Object { $_.FullName })
$env:MAKTABA_WIN_SIGN_VERIFY_ONLY = '1'
& (Join-Path $PSScriptRoot 'sign.ps1') @files
