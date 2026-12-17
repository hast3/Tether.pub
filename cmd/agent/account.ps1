# Creates or refreshes the local "tether" admin account (password in $env:TETHER_PW), grants it "Log on as a service",
# denies keyboard and Remote Desktop logon, and turns on process-creation auditing (event 4688, with command line).
# Safe to run again. Exit 3 = a domain controller (no local accounts): nothing was changed.
$ErrorActionPreference = 'Stop'
if ((Get-CimInstance Win32_ComputerSystem).DomainRole -ge 4) { exit 3 }
$acct = 'tether'; $pw = $env:TETHER_PW
if (Get-LocalUser $acct -ErrorAction SilentlyContinue) { Set-LocalUser $acct -Password (ConvertTo-SecureString $pw -AsPlainText -Force) }
else { New-LocalUser $acct -Password (ConvertTo-SecureString $pw -AsPlainText -Force) -PasswordNeverExpires -UserMayNotChangePassword -Description 'Tether agent service account' | Out-Null }
$admins = (Get-LocalGroup -SID 'S-1-5-32-544').Name
if (-not (Get-LocalGroupMember $admins | Where-Object { $_.Name -like "*\$acct" })) { Add-LocalGroupMember $admins $acct }
$sid = (New-Object Security.Principal.NTAccount($acct)).Translate([Security.Principal.SecurityIdentifier]).Value
$sec = Join-Path $env:TEMP 'tether-rights'; secedit /export /cfg "$sec.inf" /areas USER_RIGHTS | Out-Null; $cur = Get-Content "$sec.inf"
$inf = @('[Unicode]', 'Unicode=yes', '[Version]', 'signature="$CHICAGO$"', 'Revision=1', '[Privilege Rights]')
foreach ($r in 'SeServiceLogonRight', 'SeDenyInteractiveLogonRight', 'SeDenyRemoteInteractiveLogonRight') {
  $line = $cur | Where-Object { $_ -match "^$r\s*=" }
  $have = if ($line) { ($line -split '=', 2)[1].Trim() } else { '' }
  if ($have -notlike "*$sid*") { $have = (@($have, "*$sid") | Where-Object { $_ }) -join ',' }
  $inf += "$r = $have"
}
$inf | Set-Content "$sec-new.inf" -Encoding Unicode
secedit /configure /db "$sec.sdb" /cfg "$sec-new.inf" /areas USER_RIGHTS | Out-Null
$rc = $LASTEXITCODE
Remove-Item "$sec.inf", "$sec-new.inf", "$sec.sdb" -ErrorAction SilentlyContinue
if ($rc) { throw 'Could not set the tether account logon rights.' }
# Process Creation, by GUID so it works in every language. Without the command-line setting 4688 shows only that something ran.
auditpol /set /subcategory:"{0CCE922B-69AE-11D9-BED3-505054503030}" /success:enable | Out-Null
if ($LASTEXITCODE) { throw 'Could not turn on process-creation auditing.' }
reg add HKLM\Software\Microsoft\Windows\CurrentVersion\Policies\System\Audit /v ProcessCreationIncludeCmdLine_Enabled /t REG_DWORD /d 1 /f | Out-Null
if ($LASTEXITCODE) { throw 'Could not turn on command-line logging.' }
