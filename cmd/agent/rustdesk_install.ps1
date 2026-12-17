# Windows RustDesk step, same policy as rustdesk_install.sh. Run as administrator.
# Env: RD_SERVER, RD_KEY, RD_PW (optional). RD_UNINSTALL=1 removes RustDesk instead.
$ErrorActionPreference = 'Stop'
$rd = "$env:ProgramFiles\RustDesk\rustdesk.exe"
$cfg = "$env:windir\ServiceProfiles\LocalService\AppData\Roaming\RustDesk\config"
function Run($a) {  # GUI exe: plain & returns before it ends; --password can hang, so give it 30 s then kill it and carry on
  $p = Start-Process $rd -ArgumentList $a -NoNewWindow -PassThru
  if (-not $p.WaitForExit(30000)) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
}
if ($env:RD_UNINSTALL -eq '1') {
  if (-not (Test-Path $rd)) { 'not-installed'; exit 0 }
  Stop-Service RustDesk -ErrorAction SilentlyContinue
  Run '--uninstall'
  Start-Sleep 10
  Remove-Item "$env:ProgramFiles\RustDesk", $cfg -Recurse -Force -ErrorAction SilentlyContinue
  'uninstalled'; exit 0
}
if (Test-Path $rd) { 'already-installed'; exit 0 }  # never touch an existing install or its password
if (-not $env:RD_SERVER -or -not $env:RD_KEY) { throw 'RD_SERVER and RD_KEY are required' }
$exe = Join-Path $env:TEMP 'rustdesk-setup.exe'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
Invoke-WebRequest "https://github.com/rustdesk/rustdesk/releases/download/1.5.5/rustdesk-1.5.5-x86_64.exe" -OutFile $exe -UseBasicParsing
Start-Process $exe -ArgumentList '--silent-install' -Wait
Remove-Item $exe -Force -ErrorAction SilentlyContinue
for ($i = 0; $i -lt 30 -and -not (Get-Service RustDesk -ErrorAction SilentlyContinue); $i++) { Start-Sleep 2 }
if (-not (Test-Path $rd) -or -not (Get-Service RustDesk -ErrorAction SilentlyContinue)) { throw 'RustDesk did not install' }
Stop-Service RustDesk -ErrorAction SilentlyContinue; Get-Process rustdesk -ErrorAction SilentlyContinue | Stop-Process -Force
New-Item -ItemType Directory -Force $cfg | Out-Null
@"
rendezvous_server = '$($env:RD_SERVER):21116'
nat_type = 1
serial = 0

[options]
custom-rendezvous-server = '$($env:RD_SERVER)'
relay-server = '$($env:RD_SERVER)'
key = '$($env:RD_KEY)'
"@ | Set-Content "$cfg\RustDesk2.toml" -Encoding ascii
Start-Service RustDesk
Start-Sleep 15
if ($env:RD_PW) { Run @('--password', $env:RD_PW) }
'installed'
