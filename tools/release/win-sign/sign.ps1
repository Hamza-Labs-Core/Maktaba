# Authenticode-signs files with Maktaba's Certum certificate, then verifies each one.
#
#   sign.ps1 <file> [<file> ...]
#
# With MAKTABA_WIN_SIGN_VERIFY_ONLY=1 it signs nothing and only checks each file is signed by the
# certificate (the release jobs' check of what tauri signed). With MAKTABA_WIN_SIGN_DRY_RUN=1
# (pull requests' Windows jobs: no secrets, no sign-in) it only resolves the files it was handed,
# prints each and appends each full path to MAKTABA_WIN_SIGN_DRY_RUN_LOG when that is set, so a
# job can count what a call form hands over.
#
# Each file is its own argument (`& sign.ps1 @list`, `-File sign.ps1 a b`). An array handed as
# one argument (`& sign.ps1 @(...)` is an array expression, not splatting) is flattened here, so
# its files are still separate: v0.3.188's release joined nine paths into one.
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

# every argument, nested arrays flattened, a file object by its full path
function Expand-SignArgs($items) {
    foreach ($x in $items) {
        if ($null -eq $x) { continue }
        if ($x -is [IO.FileSystemInfo]) { $x.FullName }
        elseif ($x -is [string]) { $x }
        elseif ($x -is [Collections.IEnumerable]) { Expand-SignArgs $x }
        else { "$x" }
    }
}
$files = @(Expand-SignArgs $args | Where-Object { $_ })
$verifyOnly = "$env:MAKTABA_WIN_SIGN_VERIFY_ONLY" -eq '1'
$dryRun = "$env:MAKTABA_WIN_SIGN_DRY_RUN" -eq '1'
if ($files.Count -eq 0) { throw 'usage: sign.ps1 <file> [<file> ...]' }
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

$mine = [System.Collections.Generic.List[string]]::new()
foreach ($f in $files) {
    $item = Get-Item -LiteralPath $f -ErrorAction SilentlyContinue
    if (-not $item -or $item.PSIsContainer) { throw "no file to sign at $f" }
    if ($skipUnder -and $item.FullName.StartsWith($skipUnder, [StringComparison]::OrdinalIgnoreCase)) {
        Write-Host "not ours, left as shipped upstream: $($item.FullName)"
        continue
    }
    $mine.Add($item.FullName)
}

if ($dryRun) {
    foreach ($full in $mine) {
        Write-Host "dry run, would sign: $full"
        if ($env:MAKTABA_WIN_SIGN_DRY_RUN_LOG) { $full | Out-File -FilePath $env:MAKTABA_WIN_SIGN_DRY_RUN_LOG -Append -Encoding utf8 }
    }
    exit 0
}

$thumb = ("$env:MAKTABA_WIN_SIGN_THUMB" -replace '[^0-9A-Fa-f]', '').ToUpperInvariant()
if ($thumb.Length -ne 40) { throw 'MAKTABA_WIN_SIGN_THUMB is not set: sign in with tools/release/win-sign/connect.ps1 first' }

# the newest x64 signtool of the Windows SDK on the runner
$signtool = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\10.*\x64\signtool.exe" -ErrorAction SilentlyContinue |
    Sort-Object { [version]$_.Directory.Parent.Name } -Descending | Select-Object -First 1
if (-not $signtool) { throw 'signtool.exe (Windows SDK) not found' }
$signtool = $signtool.FullName

$todo = foreach ($full in $mine) {
    if ($verifyOnly) { continue }
    $sig = Get-AuthenticodeSignature -LiteralPath $full
    if ($sig.Status -eq 'Valid' -and $sig.SignerCertificate -and $sig.SignerCertificate.Thumbprint -eq $thumb) {
        Write-Host "already signed: $full"
        continue
    }
    $full
}

# signtool, its stdout and stderr kept and printed: a failure always shows signtool's reason (a
# missing signature, a file in use, a timestamp server's error). Windows PowerShell turns a native
# program's stderr into errors under 'Stop', so the call runs under 'Continue'.
function Invoke-Signtool([string[]]$signArgs) {
    $prev = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $out = @(& $signtool @signArgs 2>&1 | ForEach-Object { "$_" })
        $code = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prev
    }
    $out | ForEach-Object { Write-Host $_ }
    $code
}

# Certum's timestamp server and the cloud key are remote: each batch is tried up to four
# times, with a growing pause (a timestamp failure leaves the file as it was).
$todo = @($todo)
for ($i = 0; $i -lt $todo.Count; $i += 16) {
    $paths = @($todo[$i..([Math]::Min($i + 15, $todo.Count - 1))])
    for ($attempt = 1; ; $attempt++) {
        $code = Invoke-Signtool (@('sign', '/fd', 'SHA256', '/tr', $timestamp, '/td', 'SHA256', '/sha1', $thumb, '/d', $description, '/du', 'https://maktaba.dev') + $paths)
        if ($code -eq 0) { break }
        if ($attempt -ge 4) { throw "signtool sign failed ($code) for: $($paths -join ', ')" }
        Write-Host "signtool sign failed ($code), attempt $attempt; again in $(15 * $attempt) s"
        Start-Sleep -Seconds (15 * $attempt)
    }
}

foreach ($full in $mine) {
    $code = Invoke-Signtool @('verify', '/pa', '/v', $full)
    if ($code -ne 0) { throw "signtool verify /pa failed ($code) for $full (signtool's output above)" }
    $sig = Get-AuthenticodeSignature -LiteralPath $full
    if ($sig.SignerCertificate.Thumbprint -ne $thumb) { throw "$full is signed by $($sig.SignerCertificate.Thumbprint), not $thumb" }
    if (-not $sig.TimeStamperCertificate) { throw "$full has no timestamp" }
    Write-Host "signed and verified: $full"
}
