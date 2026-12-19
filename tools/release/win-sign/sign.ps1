# Authenticode-signs files with Maktaba's Certum certificate, then verifies each one.
#
#   sign.ps1 <file> [<file> ...]
#
# With MAKTABA_WIN_SIGN_VERIFY_ONLY=1 it signs nothing and only checks each file is signed by the
# certificate (the release jobs' check of what tauri signed).
#
# connect.ps1 signs the runner in to SimplySign first and puts the certificate's thumbprint in
# MAKTABA_WIN_SIGN_THUMB; this signs with it through signtool (SHA-256 digest, RFC 3161
# timestamp from Certum's time.certum.pl) and then checks each file with `signtool verify /pa`
# (the default Authenticode policy: the chain to a trusted root, the timestamp). Any failure
# exits non-zero: a release never ships a file it meant to sign unsigned.
#
# tauri calls this once per file (bundle.windows.signCommand: Maktaba.exe, the NSIS installer
# and its uninstaller), the release jobs with their lists of files.
# A file that already carries a valid signature by this certificate is left as it is (tauri can
# hand the same file twice).
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$files = @($args | ForEach-Object { "$_" } | Where-Object { $_ })
$verifyOnly = "$env:MAKTABA_WIN_SIGN_VERIFY_ONLY" -eq '1'
if ($files.Count -eq 0) { throw 'usage: sign.ps1 <file> [<file> ...]' }
$thumb = ("$env:MAKTABA_WIN_SIGN_THUMB" -replace '[^0-9A-Fa-f]', '').ToUpperInvariant()
if ($thumb.Length -ne 40) { throw 'MAKTABA_WIN_SIGN_THUMB is not set: sign in with tools/release/win-sign/connect.ps1 first' }
# tauri also hands over every unsigned .exe/.dll among the bundle's resources: the server
# payload, whose third-party programs (Python, PostgreSQL, ffmpeg) are left as upstream ships
# them. The payload's own programs (bin\maktaba-*.exe) are signed before tauri runs, so tauri
# sees them signed; MAKTABA_WIN_SIGN_SKIP_UNDER names the payload, and a file under it is skipped.
$skipUnder = ''
if ($env:MAKTABA_WIN_SIGN_SKIP_UNDER -and -not $verifyOnly) {
    $skipUnder = [IO.Path]::GetFullPath($env:MAKTABA_WIN_SIGN_SKIP_UNDER).TrimEnd('\') + '\'
}
# the name Windows shows for the program (its UAC prompt, SmartScreen)
$description = if ($env:MAKTABA_WIN_SIGN_DESCRIPTION) { $env:MAKTABA_WIN_SIGN_DESCRIPTION } else { 'Maktaba' }
$timestamp = if ($env:MAKTABA_WIN_SIGN_TIMESTAMP) { $env:MAKTABA_WIN_SIGN_TIMESTAMP } else { 'http://time.certum.pl' }

# the newest x64 signtool of the Windows SDK on the runner
$signtool = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\10.*\x64\signtool.exe" -ErrorAction SilentlyContinue |
    Sort-Object { [version]$_.Directory.Parent.Name } -Descending | Select-Object -First 1
if (-not $signtool) { throw 'signtool.exe (Windows SDK) not found' }
$signtool = $signtool.FullName

$mine = [System.Collections.Generic.List[string]]::new()
$todo = foreach ($f in $files) {
    $item = Get-Item -LiteralPath $f -ErrorAction SilentlyContinue
    if (-not $item) { throw "no file to sign at $f" }
    if ($skipUnder -and $item.FullName.StartsWith($skipUnder, [StringComparison]::OrdinalIgnoreCase)) {
        Write-Host "not ours, left as shipped upstream: $($item.FullName)"
        continue
    }
    $mine.Add($item.FullName)
    if ($verifyOnly) { continue }
    $sig = Get-AuthenticodeSignature -LiteralPath $item.FullName
    if ($sig.Status -eq 'Valid' -and $sig.SignerCertificate -and $sig.SignerCertificate.Thumbprint -eq $thumb) {
        Write-Host "already signed: $($item.FullName)"
        continue
    }
    $item.FullName
}

# Certum's timestamp server and the cloud key are remote: each batch is tried up to four
# times, with a growing pause (a timestamp failure leaves the file as it was).
$todo = @($todo)
for ($i = 0; $i -lt $todo.Count; $i += 16) {
    $paths = @($todo[$i..([Math]::Min($i + 15, $todo.Count - 1))])
    for ($attempt = 1; ; $attempt++) {
        & $signtool sign /fd SHA256 /tr $timestamp /td SHA256 /sha1 $thumb /d $description /du https://maktaba.dev $paths
        if ($LASTEXITCODE -eq 0) { break }
        if ($attempt -ge 4) { throw "signtool sign failed ($LASTEXITCODE) for: $($paths -join ', ')" }
        Write-Host "signtool sign failed ($LASTEXITCODE), attempt $attempt; again in $(15 * $attempt) s"
        Start-Sleep -Seconds (15 * $attempt)
    }
}

foreach ($full in $mine) {
    & $signtool verify /pa /q $full
    if ($LASTEXITCODE -ne 0) {
        & $signtool verify /pa /v $full
        throw "signtool verify /pa failed for $full"
    }
    $sig = Get-AuthenticodeSignature -LiteralPath $full
    if ($sig.SignerCertificate.Thumbprint -ne $thumb) { throw "$full is signed by $($sig.SignerCertificate.Thumbprint), not $thumb" }
    if (-not $sig.TimeStamperCertificate) { throw "$full has no timestamp" }
    Write-Host "signed and verified: $full"
}
