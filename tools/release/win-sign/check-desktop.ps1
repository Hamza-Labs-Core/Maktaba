# What the Windows desktop app's signing was meant to sign is signed: the NSIS installer, the
# Maktaba.exe and the payload's own programs (server\bin\maktaba-*.exe) the installer carries,
# the payload's programs on disk and the portable .zip's Maktaba.exe, each by the certificate in
# MAKTABA_WIN_SIGN_THUMB, with a timestamp and a chain Windows trusts (sign.ps1 with
# MAKTABA_WIN_SIGN_VERIFY_ONLY=1: signtool verify /pa).
#
#   check-desktop.ps1 -Setup <...-setup.exe> -Server <build\win-app\server> [-Portable <Maktaba.exe>]
#
# The installer's files are read from the installer itself (7-Zip unpacks NSIS installers), not
# from tauri's target folder: tauri signs a patched copy of target\release\Maktaba.exe for each
# bundle, packs it, then puts the unsigned, unpatched build back (tauri-bundler's bundle_project,
# "Restore unsigned and unpatched binary"). v0.3.189 checked that restored file and failed.
#
# desktop-release.yml's Windows leg runs it after tauri's build; so does a pull request's Windows
# app job (build-app.sh), signed with a throwaway certificate (test-cert.ps1).
param(
    [Parameter(Mandatory = $true)][string]$Setup,
    [Parameter(Mandatory = $true)][string]$Server,
    [string]$Portable = ''
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$setupExe = (Get-Item -LiteralPath $Setup).FullName
$seven = Get-Command 7z.exe -ErrorAction SilentlyContinue
if (-not $seven) { $seven = Get-Item -LiteralPath "$env:ProgramFiles\7-Zip\7z.exe" -ErrorAction SilentlyContinue }
if (-not $seven) { throw '7-Zip (7z.exe) not found: it unpacks the installer to check what it carries' }
$seven = if ($seven -is [Management.Automation.CommandInfo]) { $seven.Source } else { $seven.FullName }

$work = Join-Path ([IO.Path]::GetTempPath()) ("check-desktop-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null
try {
    # only the programs, from anywhere in the installer (`7z l` lists the rest when one is missing)
    $out = & $seven x -y "-o$work" $setupExe '-ir!Maktaba.exe' '-ir!maktaba-*.exe' 2>&1
    if ($LASTEXITCODE -ne 0) { $out | ForEach-Object { Write-Host $_ }; throw "7-Zip could not unpack $setupExe ($LASTEXITCODE)" }
    $inside = @(Get-ChildItem -LiteralPath $work -Recurse -File)
    $app = @($inside | Where-Object { $_.Name -eq 'Maktaba.exe' })
    if ($app.Count -ne 1) {
        & $seven l $setupExe 2>&1 | Select-Object -First 120 | ForEach-Object { Write-Host $_ }
        throw "the installer carries $($app.Count) Maktaba.exe, not one: $($inside.FullName -join ', ')"
    }
    $onDisk = @(Get-ChildItem -LiteralPath (Join-Path $Server 'bin') -Filter 'maktaba-*.exe' -File)
    if ($onDisk.Count -eq 0) { throw "no maktaba-*.exe in $Server\bin" }
    # the payload's own programs, in server\bin (a maktaba-*.exe elsewhere, a Python console
    # script's launcher, is not ours)
    $packed = @($inside | Where-Object { $_.Name -like 'maktaba-*.exe' -and $_.Directory.Name -eq 'bin' -and $_.Directory.Parent.Name -eq 'server' })
    foreach ($p in $onDisk) {
        if (-not ($packed | Where-Object { $_.Name -eq $p.Name })) { throw "the installer does not carry $($p.Name)" }
    }
    Write-Host "the installer carries Maktaba.exe and $($packed.Count) maktaba-*.exe: checking those copies"

    $files = @($setupExe) + @($app.FullName) + @($packed.FullName) + @($onDisk.FullName)
    if ($Portable) { $files += (Get-Item -LiteralPath $Portable).FullName }
    $env:MAKTABA_WIN_SIGN_VERIFY_ONLY = '1'
    try {
        & (Join-Path $PSScriptRoot 'sign.ps1') @files
    } finally {
        Remove-Item Env:\MAKTABA_WIN_SIGN_VERIFY_ONLY -ErrorAction SilentlyContinue
    }
} finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}
