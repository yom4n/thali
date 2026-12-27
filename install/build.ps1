<# .SYNOPSIS
Makes the program for a Linux server with an Intel or AMD processor, and one to try on this computer. Needs Go, https://go.dev/dl #>
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { Write-Host 'Go is missing: https://go.dev/dl'; exit 1 }
$build = ''
if (Get-Command git -ErrorAction SilentlyContinue) {
    $build = & { $ErrorActionPreference = 'Continue'; & git log -1 '--date=format:%d %b %Y' '--format=%h, %cd' 2>$null }
    if ($build -and (& git status --porcelain --untracked-files=no)) { $build += ', with changes' }
}
& go build -trimpath -ldflags "-s -w -X 'main.build=$build'" -o out\thali.exe .
if ($LASTEXITCODE -ne 0) { exit 1 }
$env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
try { & go build -trimpath -ldflags "-s -w -X 'main.build=$build'" -o out\thali . } finally { Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED }
if ($LASTEXITCODE -ne 0) { exit 1 }
Write-Host "Made: out\thali (for the server) and out\thali.exe (try it here: out\thali.exe try). Version: $build"
