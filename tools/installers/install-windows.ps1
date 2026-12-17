# Run in an administrator PowerShell:  .\install-windows.ps1 -Server http://SERVER:8080 -Token <batch token>
# The token is not stored here; make a batch token in the Tether dashboard (valid 24 hours).
param([Parameter(Mandatory)][string]$Token, [Parameter(Mandatory)][string]$Server)
$exe = Join-Path $PSScriptRoot 'tether-agent-windows-amd64.exe'
if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole('Administrator')) { throw 'Run this in an administrator PowerShell.' }
& $exe -server $Server -token $Token -install
if ($LASTEXITCODE) { throw "Install failed (exit $LASTEXITCODE)" }
