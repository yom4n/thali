<#
.SYNOPSIS
Puts Thali on the ProBook, and adds it to Home there.
.DESCRIPTION
Uses the ssh and scp that come with Windows. You type your ProBook password into them yourself; nothing here stores it.
Run it again for every new version. The diary stays.
.EXAMPLE
powershell -ExecutionPolicy Bypass -File install\deploy.ps1
.EXAMPLE
powershell -ExecutionPolicy Bypass -File install\deploy.ps1 -User asha
#>
param(
    [string]$User,       # your user name on the ProBook; asked for when missing
    [string]$Computer    # its name in Tailscale; asked for once, then kept in computer.local, which git ignores
)
$ErrorActionPreference = 'Stop'

function Stop-Here([string]$Message) {
    Write-Host ''
    Write-Host $Message -ForegroundColor Yellow
    exit 1
}

$project = Split-Path -Parent $PSScriptRoot
$program = Join-Path $project 'out\thali'
$homePage = Join-Path (Split-Path -Parent $project) 'panes\out\home-page'
if (-not (Test-Path $program)) { Stop-Here "$program is missing. Make it first: powershell -ExecutionPolicy Bypass -File install\build.ps1" }
foreach ($tool in 'ssh', 'scp') {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) { Stop-Here 'ssh is missing. Turn it on: Windows Settings, System, Optional features, View features, OpenSSH Client.' }
}
$tailscale = Join-Path $env:ProgramFiles 'Tailscale\tailscale.exe'
if (-not (Test-Path $tailscale)) { $tailscale = 'tailscale' }
$status = (& $tailscale status --json) -join "`n" | ConvertFrom-Json
if ($status.BackendState -ne 'Running') { Stop-Here 'Tailscale is not connected on this laptop.' }
$laptop = $status.Self.DNSName.TrimEnd('.').ToLower()
if ($laptop -notmatch '^[a-z0-9-]+(\.[a-z0-9-]+)+\.ts\.net$') { Stop-Here "This laptop has an unexpected name on Tailscale: $laptop" }
$kept = Join-Path $PSScriptRoot 'computer.local'
if (-not $Computer -and (Test-Path $kept)) { $Computer = "$(Get-Content $kept -TotalCount 1)".Trim() }
if (-not $Computer) { $Computer = (Read-Host 'The name of the ProBook in Tailscale').Trim() }
if ($Computer -notmatch '^[A-Za-z0-9][A-Za-z0-9.-]*$') { Stop-Here "$Computer is no name of a computer." }
Set-Content $kept $Computer
if (-not $User) { $User = (Read-Host 'Your user name on the ProBook').Trim() }
if ($User -notmatch '^[a-z_][a-z0-9_-]*$') { Stop-Here 'The user name is needed. On the ProBook, the command whoami shows it.' }

Write-Host "Looking for $Computer ..."
$client = New-Object Net.Sockets.TcpClient
try { $reached = $client.ConnectAsync($Computer, 22).Wait(8000) } catch { $reached = $false } finally { $client.Dispose() }
if (-not $reached) { Stop-Here "$Computer does not answer. Check that it is on, that Tailscale is connected on both, and that it accepts remote logins." }

$options = '-o', 'StrictHostKeyChecking=accept-new', '-o', 'ServerAliveInterval=30'
$target = "$User@$Computer"
$archive = Join-Path ([IO.Path]::GetTempPath()) 'thali-upload.tar.gz'
$withHome = Test-Path $homePage
$what = @('-C', (Split-Path -Parent $program), 'thali')
if ($withHome) { $what += '-C', (Split-Path -Parent $homePage), 'home-page' } else { Write-Host 'Home is not built on this laptop, so it stays as it is on the ProBook.' }
try {
    & (Join-Path $env:SystemRoot 'System32\tar.exe') -czf $archive @what
    if ($LASTEXITCODE -ne 0) { Stop-Here 'Packing failed. See the message above.' }
    Write-Host ''
    Write-Host 'You will be asked for your ProBook password three times: to copy, to log in, and to install.'
    Write-Host 'Nothing shows while you type it.'
    Write-Host ''
    Write-Host '1 of 2: copying'
    & scp @options $archive "${target}:thali-upload.tar.gz"
    if ($LASTEXITCODE -ne 0) { Stop-Here 'Copying failed. Check the user name and password, then run this again.' }
} finally { Remove-Item $archive -Force -ErrorAction SilentlyContinue }

Write-Host ''
Write-Host '2 of 2: installing on the ProBook'
# One line, and no double quotes: Windows PowerShell would drop them on the way to ssh.
$remote = 'rm -rf ~/.thali-upload && mkdir -m 700 ~/.thali-upload && tar -xzf ~/thali-upload.tar.gz -C ~/.thali-upload && rm -f ~/thali-upload.tar.gz && chmod 700 ~/.thali-upload/* && sudo ~/.thali-upload/thali install'
if ($withHome) { $remote += " && sudo ~/.thali-upload/home-page install $laptop" }
$remote += '; result=$?; rm -rf ~/.thali-upload; exit $result'
& ssh -t @options $target $remote
if ($LASTEXITCODE -ne 0) { Stop-Here 'The installation did not finish. The reason is above. It is safe to run this again.' }

# From here, does the laptop reach it?
$peer = $status.Peer.PSObject.Properties.Value | Where-Object { $_.DNSName -like "$Computer.*" } | Select-Object -First 1
$name = if ($peer) { $peer.DNSName.TrimEnd('.').ToLower() } else { $laptop -replace '^[^.]+', $Computer }
$up = $false
foreach ($try in 1..10) {
    try { if ((Invoke-RestMethod "https://${name}:8445/healthz" -TimeoutSec 15).ok) { $up = $true; break } } catch { Start-Sleep 3 }      # the first time Tailscale fetches a certificate
}
if (-not $up) { Stop-Here "It runs on the ProBook, but https://${name}:8445 does not answer from here yet. Wait a minute and open it." }

# The list of apps in Panes on this laptop. Panes reads it by itself, nothing is restarted.
$list = Join-Path $env:LOCALAPPDATA 'Panes\apps.json'
if (Test-Path $list) {
    $apps = @([IO.File]::ReadAllText($list) | ConvertFrom-Json | ForEach-Object { $_ })
    if ($apps -and -not ($apps | Where-Object { $_.name -eq 'Food' })) {
        $apps += [pscustomobject]@{ name = 'Food'; about = 'What you ate'; url = "https://${name}:8445"; up = $false }
        [IO.File]::WriteAllText($list, (ConvertTo-Json -InputObject $apps -Depth 3))
    }
}
Write-Host ''
Write-Host 'Done. Your food diary, on the phone and on this laptop:'
Write-Host "  https://${name}:8445" -ForegroundColor Green
if ($withHome) { Write-Host "It is also in Home:  https://${name}:8444" }
