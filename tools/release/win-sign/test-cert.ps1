# A throwaway code-signing certificate for a pull request's Windows jobs: the release's real
# signing paths (sign.ps1 through sign-files.ps1, tauri's signCommand, the Player's Gradle hook,
# the .msi's signing and check-msi.ps1) run end to end with it, with no SimplySign and no secret.
# v0.3.188 and v0.3.189 failed on signing bugs a dry run could not see.
#
#   test-cert.ps1          (on a GitHub Actions Windows runner only)
#
# It makes a self-signed certificate with the code-signing usage, its key in CurrentUser\My
# (where SimplySign puts Certum's, so signtool finds it the same way: /sha1 <thumbprint>), and
# trusts it in the machine's Root and TrustedPublisher stores so `signtool verify /pa` and
# Get-AuthenticodeSignature accept it. (CurrentUser\Root asks for a confirmation in a window; the
# runner's account is an administrator, so the machine's stores take it with no prompt.)
# It puts MAKTABA_WIN_SIGN (sign.ps1's path) and MAKTABA_WIN_SIGN_THUMB in the job's environment,
# as the certum-sign action does after a sign-in. Timestamps still come from Certum's
# time.certum.pl (sign.ps1 retries it), unless MAKTABA_WIN_SIGN_TIMESTAMP names another server.
#
# It refuses to run anywhere but a CI runner: it trusts a new root certificate on the machine.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'test-cert.ps1 trusts a new root certificate: it runs on a GitHub Actions Windows runner only'
}

$cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject 'CN=Maktaba CI Test Signing (not for release)' `
    -CertStoreLocation Cert:\CurrentUser\My -KeyAlgorithm RSA -KeyLength 3072 -HashAlgorithm SHA256 `
    -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(2)
$cer = Join-Path ([IO.Path]::GetTempPath()) "maktaba-ci-signing-$($cert.Thumbprint).cer"
Export-Certificate -Cert $cert -FilePath $cer | Out-Null
foreach ($store in 'Root', 'TrustedPublisher') {
    Import-Certificate -FilePath $cer -CertStoreLocation "Cert:\LocalMachine\$store" | Out-Null
}
Remove-Item -LiteralPath $cer -Force

$sign = Join-Path $PSScriptRoot 'sign.ps1'
if ($env:GITHUB_ENV) {
    "MAKTABA_WIN_SIGN=$sign" | Out-File -FilePath $env:GITHUB_ENV -Append -Encoding utf8
    "MAKTABA_WIN_SIGN_THUMB=$($cert.Thumbprint)" | Out-File -FilePath $env:GITHUB_ENV -Append -Encoding utf8
}
Write-Host "throwaway code-signing certificate $($cert.Thumbprint) ($($cert.Subject)), trusted on this runner"
