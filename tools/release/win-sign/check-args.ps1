# sign.ps1's file lists, checked as a dry run (MAKTABA_WIN_SIGN_DRY_RUN=1: no sign-in, no
# signtool): every form the release jobs use to hand it files must reach it as separate files.
# v0.3.188's release handed nine paths as one (`& sign.ps1 @(...)`, an array expression) and
# failed on `no file to sign at <every path joined>`. A pull request's Desktop Player (windows)
# job runs this; it needs no secret.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ("$env:MAKTABA_WIN_SIGN_DRY_RUN" -ne '1') { throw 'check-args.ps1 runs with MAKTABA_WIN_SIGN_DRY_RUN=1' }

$sign = Join-Path $PSScriptRoot 'sign.ps1'
$work = Join-Path ([IO.Path]::GetTempPath()) ("check-args-" + [guid]::NewGuid().ToString('N'))
# names with a space, as a runner's paths can have
$dir = New-Item -ItemType Directory -Path (Join-Path $work 'bin dir')
$names = 'maktaba-api.exe', 'maktaba-cloudlink.exe', 'maktaba launcher.exe', 'maktaba-server.exe'
$made = foreach ($n in $names) { (New-Item -ItemType File -Path (Join-Path $dir $n)).FullName }
$made = @($made | Sort-Object)
$failed = 0

# runs a call form; sign.ps1 appends each file it was handed to the log
function Test-Form([string]$name, [scriptblock]$call, [string[]]$want) {
    $log = Join-Path $work ("$name.log" -replace '[^A-Za-z0-9.]', '-')
    $env:MAKTABA_WIN_SIGN_DRY_RUN_LOG = $log
    try { & $call } catch { Write-Host "::error::$name threw: $_"; $script:failed++; return }
    $got = @(if (Test-Path -LiteralPath $log) { Get-Content -LiteralPath $log | ForEach-Object { $_.Trim([char]0xFEFF).Trim() } | Where-Object { $_ } })
    $got = @($got | Sort-Object)
    if (($got -join "`n") -ne ($want -join "`n")) {
        Write-Host "::error::$name handed sign.ps1 $($got.Count) file(s), not the $($want.Count) separate ones:"
        $got | ForEach-Object { Write-Host "  [$_]" }
        $script:failed++
        return
    }
    Write-Host "$name : $($got.Count) separate files"
}

# the certum-sign action's `files` input: a wildcard line and a plain path (listed twice)
Test-Form 'action files' {
    $env:FILES = "$(Join-Path $dir 'maktaba-*.exe')`n`n$(Join-Path $dir 'maktaba launcher.exe')`r`n$(Join-Path $dir 'maktaba-api.exe')"
    & (Join-Path $PSScriptRoot 'sign-files.ps1')
} $made

# the array expression that v0.3.188 used, still handled: sign.ps1 flattens it
Test-Form 'array expression' { & $sign @($made) } $made

# FileInfo objects inside the array expression (Get-ChildItem's output)
Test-Form 'file objects' { & $sign @(Get-ChildItem -LiteralPath $dir -File) } $made

# a splatted list, the form the jobs use now
Test-Form 'splatted list' { $list = @($made); & $sign @list } $made

# PowerShell 7's -File, as build.gradle.kts runs it for the Player's launcher
Test-Form 'pwsh -File' {
    & pwsh -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $sign @made
    if ($LASTEXITCODE -ne 0) { throw "pwsh -File exited $LASTEXITCODE" }
} $made

# Windows PowerShell's -File, as tauri's signCommand runs it (tauri_sign.py)
if (Get-Command powershell.exe -ErrorAction SilentlyContinue) {
    Test-Form 'powershell -File' {
        & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $sign @made
        if ($LASTEXITCODE -ne 0) { throw "powershell.exe -File exited $LASTEXITCODE" }
    } $made
}

# one file, as tauri's signCommand hands it
Test-Form 'one file' { & $sign $made[0] } @($made[0])

# a file that is not there fails the call, never signs the rest
$env:MAKTABA_WIN_SIGN_DRY_RUN_LOG = ''
$threw = $false
try { & $sign @($made + (Join-Path $dir 'missing.exe')) } catch { $threw = "$_" -like 'no file to sign at *missing.exe' }
if (-not $threw) { Write-Host '::error::a missing file did not fail sign.ps1 with "no file to sign"'; $failed++ }
$env:FILES = Join-Path $dir 'nothing-*.exe'
$threw = $false
try { & (Join-Path $PSScriptRoot 'sign-files.ps1') } catch { $threw = "$_" -like 'nothing to sign matches *' }
if (-not $threw) { Write-Host '::error::a files line matching nothing did not fail sign-files.ps1'; $failed++ }

Remove-Item -LiteralPath $work -Recurse -Force
if ($failed) { throw "$failed of sign.ps1's call forms failed" }
Write-Host "every call form handed sign.ps1 its files one by one"
