<#
.SYNOPSIS
Puts Thali on your Linux server from a Windows computer, or brings it up to date there.
.DESCRIPTION
Uses the ssh and scp that come with Windows. You type the password of your server into them yourself; nothing here stores it.
Run it again for every new version. The diary stays.
.EXAMPLE
powershell -ExecutionPolicy Bypass -File install\deploy.ps1
.EXAMPLE
powershell -ExecutionPolicy Bypass -File install\deploy.ps1 -Computer myserver -User asha
#>
param(
    [string]$User,       # your user name on the server; asked for when missing
    [string]$Computer,   # its name in Tailscale; asked for once, then kept in computer.local, which git ignores
    [string]$Apps        # optional: the address of a page with your other apps, for a link in Settings. Kept in apps.local
)
$ErrorActionPreference = 'Stop'

function Stop-Here([string]$Message) {
    Write-Host ''
    Write-Host $Message -ForegroundColor Yellow
    exit 1
}

$project = Split-Path -Parent $PSScriptRoot
$program = Join-Path $project 'out\thali'
if (-not (Test-Path $program)) { Stop-Here "$program is missing. Make it first: powershell -ExecutionPolicy Bypass -File install\build.ps1" }
foreach ($tool in 'ssh', 'scp') {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) { Stop-Here 'ssh is missing. Turn it on: Windows Settings, System, Optional features, View features, OpenSSH Client.' }
}
$tailscale = Join-Path $env:ProgramFiles 'Tailscale\tailscale.exe'
if (-not (Test-Path $tailscale)) { $tailscale = 'tailscale' }
$status = (& $tailscale status --json) -join "`n" | ConvertFrom-Json
if ($status.BackendState -ne 'Running') { Stop-Here 'Tailscale is not connected on this computer.' }
$here = $status.Self.DNSName.TrimEnd('.').ToLower()
$kept = Join-Path $PSScriptRoot 'computer.local'
if (-not $Computer -and (Test-Path $kept)) { $Computer = "$(Get-Content $kept -TotalCount 1)".Trim() }
if (-not $Computer) { $Computer = (Read-Host 'The name of your server in Tailscale').Trim() }
if ($Computer -notmatch '^[A-Za-z0-9][A-Za-z0-9.-]*$') { Stop-Here "$Computer is no name of a computer." }
Set-Content $kept $Computer
$keptApps = Join-Path $PSScriptRoot 'apps.local'
if (-not $Apps -and (Test-Path $keptApps)) { $Apps = "$(Get-Content $keptApps -TotalCount 1)".Trim() }
if ($Apps) {
    if ($Apps -notmatch '^https?://[A-Za-z0-9.:/_-]+$') { Stop-Here "$Apps is no address of a page. It starts with https://" }
    Set-Content $keptApps $Apps
}
if (-not $User) { $User = (Read-Host "Your user name on $Computer").Trim() }
if ($User -notmatch '^[a-z_][a-z0-9_-]*$') { Stop-Here "The user name is needed. On $Computer, the command whoami shows it." }

Write-Host "Looking for $Computer ..."
$client = New-Object Net.Sockets.TcpClient
try { $reached = $client.ConnectAsync($Computer, 22).Wait(8000) } catch { $reached = $false } finally { $client.Dispose() }
if (-not $reached) { Stop-Here "$Computer does not answer. Check that it is on, that Tailscale is connected on both, and that it accepts remote logins." }

$options = '-o', 'StrictHostKeyChecking=accept-new', '-o', 'ServerAliveInterval=30'
$target = "$User@$Computer"
$archive = Join-Path ([IO.Path]::GetTempPath()) 'thali-upload.tar.gz'
try {
    & (Join-Path $env:SystemRoot 'System32\tar.exe') -czf $archive -C (Split-Path -Parent $program) thali
    if ($LASTEXITCODE -ne 0) { Stop-Here 'Packing failed. See the message above.' }
    Write-Host ''
    Write-Host "You will be asked for the password of $User on $Computer three times: to copy, to log in, and to install."
    Write-Host 'Nothing shows while you type it.'
    Write-Host ''
    Write-Host '1 of 2: copying'
    & scp @options $archive "${target}:thali-upload.tar.gz"
    if ($LASTEXITCODE -ne 0) { Stop-Here 'Copying failed. Check the user name and password, then run this again.' }
} finally { Remove-Item $archive -Force -ErrorAction SilentlyContinue }

Write-Host ''
Write-Host "2 of 2: installing on $Computer"
# One line, and no double quotes: Windows PowerShell would drop them on the way to ssh.
$remote = 'rm -rf ~/.thali-upload && mkdir -m 700 ~/.thali-upload && tar -xzf ~/thali-upload.tar.gz -C ~/.thali-upload && rm -f ~/thali-upload.tar.gz && chmod 700 ~/.thali-upload/* && sudo ~/.thali-upload/thali install'
if ($Apps) { $remote += ' ' + $Apps }
$remote += '; result=$?; rm -rf ~/.thali-upload; exit $result'
& ssh -t @options $target $remote
if ($LASTEXITCODE -ne 0) { Stop-Here 'The installation did not finish. The reason is above. It is safe to run this again.' }

# Can this computer reach it?
$peer = $status.Peer.PSObject.Properties.Value | Where-Object { $_.DNSName -like "$Computer.*" } | Select-Object -First 1
$name = if ($peer) { $peer.DNSName.TrimEnd('.').ToLower() } else { $here -replace '^[^.]+', $Computer }
$up = $false
foreach ($try in 1..10) {
    try { if ((Invoke-RestMethod "https://${name}:8445/healthz" -TimeoutSec 15).ok) { $up = $true; break } } catch { Start-Sleep 3 }      # the first time Tailscale fetches a certificate
}
if (-not $up) { Stop-Here "It runs on $Computer, but https://${name}:8445 does not answer from here yet. Wait a minute and open it." }
Write-Host ''
Write-Host 'Done. Your food diary, on every device with your Tailscale account:'
Write-Host "  https://${name}:8445" -ForegroundColor Green
