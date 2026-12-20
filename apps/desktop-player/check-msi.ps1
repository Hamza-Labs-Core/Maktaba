# The Player's .msi carries the launcher of createDistributable's app image: the one the build
# signed (build.gradle.kts, maktaba.winSign). With -Launch it is also installed (per user, as the
# .msi is made), started, still running 25 s later, and uninstalled.
#
#   check-msi.ps1 -Msi <the .msi> -AppImage <build/compose/binaries/main/app/maktaba-player> [-Launch]
#
# The release's Windows player leg runs it after signing the .msi; a pull request's Desktop
# Player (windows) job runs it with -Launch.
param(
    [Parameter(Mandatory = $true)][string]$Msi,
    [Parameter(Mandatory = $true)][string]$AppImage,
    [switch]$Launch
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$Msi = (Get-Item -LiteralPath $Msi).FullName
$imageExe = (Get-Item -LiteralPath (Join-Path $AppImage 'maktaba-player.exe')).FullName
$want = (Get-FileHash -Algorithm SHA256 -LiteralPath $imageExe).Hash

function Invoke-Msiexec([string[]]$msiArgs, [string]$log) {
    $p = Start-Process -FilePath msiexec.exe -ArgumentList ($msiArgs + @('/qn', '/norestart', '/l*v', "`"$log`"")) -Wait -PassThru
    if ($p.ExitCode -ne 0) {
        if (Test-Path -LiteralPath $log) { Get-Content -LiteralPath $log -Tail 60 | ForEach-Object { Write-Host $_ } }
        throw "msiexec $($msiArgs -join ' ') exited $($p.ExitCode)"
    }
}

function Assert-Launcher([string]$root, [string]$what) {
    $found = @(Get-ChildItem -LiteralPath $root -Recurse -Filter 'maktaba-player.exe' -File -ErrorAction SilentlyContinue)
    if ($found.Count -ne 1) { throw "$what has $($found.Count) maktaba-player.exe under $root, not one" }
    $got = (Get-FileHash -Algorithm SHA256 -LiteralPath $found[0].FullName).Hash
    if ($got -ne $want) { throw "$what's launcher ($($found[0].FullName), $got) is not the app image's ($imageExe, $want)" }
    Write-Host "$what's launcher is the app image's: $($found[0].FullName)"
    $found[0].FullName
}

$work = Join-Path ([IO.Path]::GetTempPath()) ("check-msi-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null

# an administrative image: the .msi's files unpacked, nothing installed
$admin = Join-Path $work 'admin'
Invoke-Msiexec @('/a', "`"$Msi`"", "TARGETDIR=`"$admin`"") (Join-Path $work 'admin.log')
$null = Assert-Launcher $admin 'the .msi'

if (-not $Launch) { exit 0 }

Invoke-Msiexec @('/i', "`"$Msi`"") (Join-Path $work 'install.log')
try {
    $installed = $null
    foreach ($root in @($env:LOCALAPPDATA, $env:ProgramFiles) | Where-Object { $_ }) {
        $dir = Join-Path $root 'maktaba-player'
        if (Test-Path -LiteralPath $dir) { $installed = Assert-Launcher $dir 'the installed Player'; break }
    }
    if (-not $installed) { throw 'the installed Player is not in %LOCALAPPDATA%\maktaba-player or %ProgramFiles%\maktaba-player' }

    $out = Join-Path $work 'player.out.log'
    $err = Join-Path $work 'player.err.log'
    $p = Start-Process -FilePath $installed -PassThru -RedirectStandardOutput $out -RedirectStandardError $err
    Start-Sleep -Seconds 25
    $running = -not $p.HasExited
    if ($running) { Stop-Process -Id $p.Id -Force }
    foreach ($f in @($out, $err)) { if (Test-Path -LiteralPath $f) { Get-Content -LiteralPath $f | ForEach-Object { Write-Host $_ } } }
    if (-not $running) { throw "the installed Player ended (exit $($p.ExitCode)) before 25 s" }
    Write-Host 'the installed Player started and was still running 25 s later'
}
finally {
    Get-Process -Name 'maktaba-player' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Invoke-Msiexec @('/x', "`"$Msi`"") (Join-Path $work 'uninstall.log')
}
