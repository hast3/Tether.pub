# Tether agent installer for Windows. Run in an administrator PowerShell:
#   & ([scriptblock]::Create((irm @@SERVER@@/install.ps1))) -Token <token>
#   on the LAN, no token:  irm http://<server>/i.ps1 | iex
param([string]$Token = '@@TOKEN@@', [string]$Server = '@@SERVER@@')
if (-not $Token) { throw 'usage: install.ps1 -Token <token>' }
$ErrorActionPreference = 'Stop'
if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Run this in an administrator PowerShell.' }
$dir = "$env:ProgramFiles\Tether"; $exe = "$dir\tether-agent.exe"; $tmp = "$env:TEMP\tether-agent-download.exe"
Invoke-WebRequest "$Server/dl/tether-agent-windows-amd64.exe" -OutFile $tmp -UseBasicParsing
if ((Get-FileHash $tmp -Algorithm SHA256).Hash -ne '@@SHA_WIN@@') { Remove-Item $tmp; throw 'Hash check failed: nothing was installed.' }
$ErrorActionPreference = "Continue"  # the agent logs to stderr; remote PowerShell turns that into a fatal error under Stop
if (Test-Path $exe) { & $exe --uninstall }
New-Item -ItemType Directory -Force $dir | Out-Null
icacls $dir /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' | Out-Null  # SYSTEM and Administrators only: the config holds the agent key
Move-Item $tmp $exe -Force
# --install creates the local "tether" admin account (random password, no keyboard logon), turns on process-creation auditing (4688 with command line) and runs the service as that account.
& $exe --server $Server --token $Token --install
if ($LASTEXITCODE) { throw "Install failed (exit $LASTEXITCODE)." }
Write-Host "Tether agent installed as the TetherAgent service, running as the local 'tether' admin account."
