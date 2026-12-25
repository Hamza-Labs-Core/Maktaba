# The Player's .msi, Authenticode-signed (its launcher was signed in the app image by the Gradle
# hook, build.gradle.kts maktaba.winSign), then each checked: the certificate in
# MAKTABA_WIN_SIGN_THUMB, a timestamp, a chain Windows trusts (signtool verify /pa); and the
# launcher the .msi installs is the signed one of the app image (check-msi.ps1 compares bytes).
#
#   sign-msi.ps1 -Msi <the .msi> -AppImage <build\compose\binaries\main\app\maktaba-player>
#
# desktop-release.yml's Windows player leg runs it before the updater signature; a pull
# request's Desktop Player (windows) job runs it with a throwaway certificate (test-cert.ps1).
param(
    [Parameter(Mandatory = $true)][string]$Msi,
    [Parameter(Mandatory = $true)][string]$AppImage
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$sign = Join-Path $PSScriptRoot 'sign.ps1'
$msiPath = (Get-Item -LiteralPath $Msi).FullName
$image = (Get-Item -LiteralPath $AppImage).FullName
& $sign $msiPath
$env:MAKTABA_WIN_SIGN_VERIFY_ONLY = '1'
try {
    $check = @((Get-Item -LiteralPath (Join-Path $image 'maktaba-player.exe')).FullName, $msiPath)
    & $sign @check
} finally {
    Remove-Item Env:\MAKTABA_WIN_SIGN_VERIFY_ONLY -ErrorAction SilentlyContinue
}
& (Join-Path $PSScriptRoot '..\..\..\apps\desktop-player\check-msi.ps1') -Msi $msiPath -AppImage $image
