# Signs a Windows runner in to Certum's SimplySign cloud, so signtool can sign with Maktaba's
# code-signing certificate (Certum Open Source Code Signing; its key never leaves Certum).
#
# SimplySign Desktop (Certum's own client) holds the session: once signed in it registers the
# certificate in Cert:\CurrentUser\My as a virtual card, and signtool signs with it by
# thumbprint. Its sign-in takes the account's e-mail and the current one-time code of the
# SimplySign app; that code is computed here from the app's seed (totp.py, RFC 6238).
#
#   1. install the pinned SimplySign Desktop (SHA-256 and Certum's Authenticode signature checked)
#   2. settings for an unattended runner: no login dialog when signtool asks for the key (a lost
#      session fails the signing instead of hanging the job), no autostart
#   3. sign in: `SimplySignDesktop.exe /autologin <e-mail> <code>`, and if no certificate
#      appears, the login window typed in (e-mail, Tab, code, Enter), as the client takes it
#      from a person; each try with a fresh code early in its 30 s step (Certum refuses a
#      code twice, and a second try in a step whose code was refused)
#   4. wait for the code-signing certificate in CurrentUser\My; its thumbprint goes to
#      MAKTABA_WIN_SIGN_THUMB (GITHUB_ENV) and the `thumbprint` output, for sign.ps1
#
# Environment: CERTUM_USERNAME (the SimplySign account's e-mail), CERTUM_TOTP_SECRET (the seed).
# Optional: CERTUM_THUMBPRINT, the certificate to wait for (else the one Certum code-signing
# certificate the account has).
#
# Nothing secret is printed: the e-mail, the seed and every code are masked (::add-mask::)
# before anything else runs, and no command line is echoed.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Certum's own client, from Certum's server, pinned. The same file and SHA-256 other projects
# pin for this version; a new version: its -64-bit-en.msi, the hash of the download, and a
# sign-check.yml run before the next tag.
$SimplySignVersion = '9.4.4.92'
$SimplySignUrl = "https://files.certum.eu/software/SimplySignDesktop/Windows/$SimplySignVersion/SimplySignDesktop-$SimplySignVersion-64-bit-en.msi"
$SimplySignSha256 = '8EC420FC27798B86078B7BD02FE7152097E1B3005BAB51820EACA8E57DF84DA3'
$CodeSigningEku = '1.3.6.1.5.5.7.3.3'
$Step = 30

$trim = [char[]]@([char]0xFEFF, ' ', "`t", "`r", "`n", '"', "'")
$user = "$env:CERTUM_USERNAME".Trim($trim)
$seed = "$env:CERTUM_TOTP_SECRET".Trim($trim)
if (-not $user -or -not $seed) { throw 'CERTUM_USERNAME and CERTUM_TOTP_SECRET are both needed to sign in to SimplySign.' }
Write-Host "::add-mask::$user"
Write-Host "::add-mask::$seed"
$expected = ("$env:CERTUM_THUMBPRINT" -replace '[^0-9A-Fa-f]', '').ToUpperInvariant()
if ($expected -and $expected.Length -ne 40) { throw 'CERTUM_THUMBPRINT must be 40 hexadecimal characters (SHA-1).' }

$totp = Join-Path $PSScriptRoot 'totp.py'
$python = (Get-Command python -ErrorAction SilentlyContinue)
if (-not $python) { $python = Get-Command python3 -ErrorAction Stop }
$installDir = Join-Path $env:ProgramFiles 'Certum\SimplySign Desktop'
$exe = Join-Path $installDir 'SimplySignDesktop.exe'
$settingsKey = 'HKCU:\Software\Certum\SimplySign'

function Install-SimplySign {
    if (Test-Path -LiteralPath $exe) { return }
    $dir = Join-Path $env:RUNNER_TEMP 'simplysign'
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    $msi = Join-Path $dir "SimplySignDesktop-$SimplySignVersion-64-bit-en.msi"
    for ($i = 1; ; $i++) {
        try { Invoke-WebRequest -Uri $SimplySignUrl -OutFile $msi -TimeoutSec 300 -UseBasicParsing; break }
        catch {
            if ($i -ge 4) { throw }
            Write-Host "download attempt $i failed: $($_.Exception.Message)"; Start-Sleep -Seconds (10 * $i)
        }
    }
    $got = (Get-FileHash -LiteralPath $msi -Algorithm SHA256).Hash
    if ($got -ne $SimplySignSha256) { throw "SimplySign Desktop ${SimplySignVersion}: SHA-256 $got, pinned $SimplySignSha256" }
    $sig = Get-AuthenticodeSignature -LiteralPath $msi
    if ($sig.Status -ne 'Valid' -or $sig.SignerCertificate.Subject -notmatch 'Asseco|Certum') {
        throw "SimplySign Desktop's installer is not signed by Asseco/Certum ($($sig.Status), $($sig.SignerCertificate.Subject))"
    }
    $log = Join-Path $dir 'install.log'
    $p = Start-Process msiexec.exe -Wait -PassThru -ArgumentList @('/i', "`"$msi`"", '/quiet', '/norestart', 'ALLUSERS=1', 'REBOOT=ReallySuppress', '/l*v', "`"$log`"")
    if ($p.ExitCode -notin 0, 3010) {
        Get-Content -LiteralPath $log -Tail 40 -ErrorAction SilentlyContinue
        throw "SimplySign Desktop did not install (msiexec exit $($p.ExitCode))"
    }
    Remove-Item -LiteralPath $msi -Force
    if (-not (Test-Path -LiteralPath $exe)) { throw "SimplySign Desktop is not at $exe after its install" }
    Write-Host "SimplySign Desktop $SimplySignVersion installed"
}

function Set-UnattendedSettings([int]$LoginDialogOnStart) {
    New-Item -Path $settingsKey -Force | Out-Null
    $settings = [ordered]@{
        ShowLoginDialogOnStart = $LoginDialogOnStart; ShowLoginDialogOnAppRequest = 0; RememberLastUserName = 0
        Autostart = 0; UnregisterCertificatesOnDisconnect = 1; RememberPINinCSP = 1; ForgetPINinCSPonDisconnect = 1
        LangID = 9
    }
    foreach ($name in $settings.Keys) {
        New-ItemProperty -Path $settingsKey -Name $name -Value $settings[$name] -PropertyType DWord -Force | Out-Null
    }
}

# A code from a step after the last one tried, with at least 20 s of it left (Certum checks it
# a few seconds after it is sent).
$script:lastStep = -1L
function Get-FreshCode {
    while ($true) {
        $now = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
        $stepNow = [long][Math]::Floor($now / $Step)
        $left = $Step - ($now % $Step)
        if ($stepNow -gt $script:lastStep -and $left -ge 20) { break }
        Start-Sleep -Seconds ($left + 1)
    }
    $script:lastStep = $stepNow
    $code = (& $python.Source -I $totp | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $code -notmatch '^\d{6}$') { throw 'totp.py gave no code (is CERTUM_TOTP_SECRET the base32 seed?)' }
    Write-Host "::add-mask::$code"
    $code
}

function Find-Certificate {
    $now = Get-Date
    $all = @(Get-ChildItem Cert:\CurrentUser\My -ErrorAction SilentlyContinue | Where-Object {
            $_.HasPrivateKey -and $_.NotBefore -le $now -and $_.NotAfter -gt $now -and
            @($_.EnhancedKeyUsageList | Where-Object { $_.ObjectId -eq $CodeSigningEku }).Count -gt 0
        })
    if ($expected) { return @($all | Where-Object { $_.Thumbprint -eq $expected }) | Select-Object -First 1 }
    $certum = @($all | Where-Object { $_.Issuer -match 'Certum' })
    if ($certum.Count -gt 1) {
        throw "the account has several Certum code-signing certificates ($($certum.Thumbprint -join ', ')): set the CERTUM_THUMBPRINT variable to one"
    }
    $certum | Select-Object -First 1
}

function Wait-Certificate([int]$Seconds) {
    $deadline = (Get-Date).AddSeconds($Seconds)
    do {
        $c = Find-Certificate
        if ($c) { return $c }
        Start-Sleep -Seconds 2
    } while ((Get-Date) -lt $deadline)
    $null
}

Add-Type -Namespace MaktabaSign -Name Win -MemberDefinition @'
[DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc f, System.IntPtr p);
[DllImport("user32.dll")] public static extern int GetWindowText(System.IntPtr h, System.Text.StringBuilder s, int n);
[DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(System.IntPtr h, out uint pid);
[DllImport("user32.dll")] public static extern bool IsWindowVisible(System.IntPtr h);
[DllImport("user32.dll")] public static extern bool SetForegroundWindow(System.IntPtr h);
[DllImport("user32.dll")] public static extern bool ShowWindow(System.IntPtr h, int cmd);
public delegate bool EnumProc(System.IntPtr h, System.IntPtr p);
'@ -ErrorAction SilentlyContinue

# SimplySign Desktop's visible windows (titles only: they hold no secret).
function Get-SimplySignWindows {
    $ids = @(Get-Process SimplySignDesktop -ErrorAction SilentlyContinue | ForEach-Object Id)
    $found = [System.Collections.Generic.List[object]]::new()
    [MaktabaSign.Win+EnumProc]$cb = {
        param($h, $p)
        [uint32]$procId = 0
        [void][MaktabaSign.Win]::GetWindowThreadProcessId($h, [ref]$procId)
        if ($ids -contains $procId -and [MaktabaSign.Win]::IsWindowVisible($h)) {
            $sb = [Text.StringBuilder]::new(256); [void][MaktabaSign.Win]::GetWindowText($h, $sb, 256)
            $found.Add([pscustomobject]@{ Handle = $h; Title = $sb.ToString() })
        }
        $true
    }
    [void][MaktabaSign.Win]::EnumWindows($cb, [IntPtr]::Zero)
    Write-Host "SimplySign Desktop: $($ids.Count) process(es); windows: $(($found | ForEach-Object { "'$($_.Title)'" }) -join ', ')"
    $found
}

function Stop-SimplySign {
    Start-Process -FilePath $exe -ArgumentList '/close' -ErrorAction SilentlyContinue | Out-Null
    Start-Sleep -Seconds 3
    Get-Process SimplySignDesktop -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
}

Install-SimplySign
Set-UnattendedSettings 0

$cert = Find-Certificate
# 1) the client's own unattended sign-in
for ($attempt = 1; $attempt -le 3 -and -not $cert; $attempt++) {
    $code = Get-FreshCode
    Write-Host "SimplySign sign-in, attempt $attempt (/autologin)"
    Start-Process -FilePath $exe -ArgumentList @('/autologin', $user, $code) | Out-Null
    $cert = Wait-Certificate 45
    if (-not $cert) { Get-SimplySignWindows | Out-Null }
}

# 2) the login window, typed in as a person would (through the clipboard: SendKeys reads
#    +^%~(){}[] as keys)
if (-not $cert) {
    Write-Host 'SimplySign sign-in through its login window'
    Stop-SimplySign
    Set-UnattendedSettings 1
    $shell = New-Object -ComObject WScript.Shell
    for ($attempt = 1; $attempt -le 3 -and -not $cert; $attempt++) {
        if (-not (Get-Process SimplySignDesktop -ErrorAction SilentlyContinue)) { Start-Process -FilePath $exe | Out-Null }
        $dialog = $null
        for ($i = 0; $i -lt 30 -and -not $dialog; $i++) {
            Start-Sleep -Seconds 1
            $dialog = Get-SimplySignWindows | Where-Object { $_.Title } | Select-Object -First 1
        }
        if (-not $dialog) {
            # a second start brings the login window up when the first only started the tray
            Start-Process -FilePath $exe | Out-Null
            continue
        }
        $code = Get-FreshCode
        [void][MaktabaSign.Win]::ShowWindow($dialog.Handle, 9)
        [void][MaktabaSign.Win]::SetForegroundWindow($dialog.Handle); Start-Sleep -Milliseconds 500
        Set-Clipboard -Value $user; $shell.SendKeys('^a'); $shell.SendKeys('{DEL}'); $shell.SendKeys('^v'); Start-Sleep -Milliseconds 300
        $shell.SendKeys('{TAB}'); Start-Sleep -Milliseconds 300
        Set-Clipboard -Value $code; $shell.SendKeys('^a'); $shell.SendKeys('{DEL}'); $shell.SendKeys('^v'); Start-Sleep -Milliseconds 300
        $shell.SendKeys('{ENTER}')
        Set-Clipboard -Value ' '
        $cert = Wait-Certificate 45
        if (-not $cert) { $shell.SendKeys('{ENTER}'); Start-Sleep -Seconds 2 }  # an error box, if one is up
    }
    Set-UnattendedSettings 0
}

if (-not $cert) {
    throw 'SimplySign sign-in failed: no Certum code-signing certificate came into CurrentUser\My (check CERTUM_USERNAME, CERTUM_TOTP_SECRET and that the certificate is active)'
}

# The subject is public (it is in every signature), the thumbprint too.
Write-Host "SimplySign connected: $($cert.Subject)"
Write-Host "  issuer     $($cert.Issuer)"
Write-Host "  thumbprint $($cert.Thumbprint)"
Write-Host "  valid to   $($cert.NotAfter.ToString('yyyy-MM-dd'))"
if ($cert.NotAfter -lt (Get-Date).AddDays(30)) {
    Write-Host "::warning::the Certum code-signing certificate expires on $($cert.NotAfter.ToString('yyyy-MM-dd')): renew it"
}
if ($env:GITHUB_ENV) { "MAKTABA_WIN_SIGN_THUMB=$($cert.Thumbprint)" | Out-File -FilePath $env:GITHUB_ENV -Append -Encoding utf8 }
if ($env:GITHUB_OUTPUT) { "thumbprint=$($cert.Thumbprint)" | Out-File -FilePath $env:GITHUB_OUTPUT -Append -Encoding utf8 }