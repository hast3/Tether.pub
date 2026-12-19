# The `tether` account

From 0.0.17 the installer creates one local admin account called **`tether`** on each machine. The agent service runs as it, and so does every command Tether (or an AI acting through Tether) runs there. To see everything Tether changed on a machine, filter that machine's logs by `tether`.

## What the installer does
- **Windows** (`install.ps1`): creates the local user `tether` with a random 32-byte password (new on every install run), adds it to Administrators, grants it "Log on as a service" and **denies** interactive and Remote Desktop logon. The password is handed to the service manager only. It is not written to disk, git, the server or the log. The service `TetherAgent` runs as `.\tether` instead of SYSTEM.
- **Linux** (`install.sh`): creates the system user `tether` (locked, no password, no login shell) and `/etc/sudoers.d/tether` (`NOPASSWD: ALL`, checked with `visudo -c`). The `tether-agent` service runs as `tether`. Commands run as `sudo -n sh -c ...` so they keep root rights and the sudo log names the account. If `auditd` is installed, the rule file `/etc/audit/rules.d/tether.rules` is added.
- Safe to run again: the account is reused, the password reset (Windows), the service replaced.

## Tether's own record
Every run is in the audit log (Menu, Audit log) as: who asked (a person, `token:<name>`, or an automation), machine, the account (`as tether`), and the command text (first 200 characters; the full text and output are in the machine's command history). An agent too old to report its account shows `as unknown (old agent)`.

## Finding the account's actions
**Windows, Event Viewer, Windows Logs, Security:**
- **4624** logon, Logon Type 5 (service), Account Name `tether`: the agent starting.
- **4688** "A new process has been created": *Creator Subject, Account Name* `tether` = every program the agent or its commands started. Filter Current Log, XML, or use `Get-WinEvent -FilterHashtable @{LogName='Security';Id=4688} | ? { $_.Message -match 'Account Name:\s+tether' }`.
- **4720/4732/4728** account and group changes, **4698** scheduled task created, **7045** service installed (System log): "Subject" shows who did it.
- **4688 is not on by default.** From 0.0.18 the agent install and the account migration turn it on, with the command line (otherwise you only see that something ran, not what). By hand:
  ```
  auditpol /set /subcategory:"Process Creation" /success:enable
  reg add HKLM\Software\Microsoft\Windows\CurrentVersion\Policies\System\Audit /v ProcessCreationIncludeCmdLine_Enabled /t REG_DWORD /d 1 /f
  ```
  A Group Policy that sets audit policy can override this. Note that command lines in the log can contain secrets.

**Linux:**
- Every command: `journalctl _COMM=sudo | grep 'tether :'` (or `grep 'tether : ' /var/log/auth.log` / `/var/log/secure`). Each line has the full command (`COMMAND=/usr/bin/sh -c ...`).
- With auditd: `ausearch -k tether-agent -i` (every program started by uid `tether`: the agent's `sudo` and the shell). Programs that sudo then starts run as root and are not tagged, so use the sudo log for the full picture. The rule is skipped if `/etc/audit/rules.d` does not exist; add it by hand if you use another setup.
- The service itself: `journalctl -u tether-agent`.

**Server:** Menu, Audit log, search `as tether` (or the machine name).

## The risk
`tether` is a **full administrator** (Windows Administrators, Linux passwordless sudo). Anyone who can run commands through Tether has full control of the machine, exactly as before with SYSTEM/root; the account only makes it traceable. What protects it: the Tether login with MFA, the confirm step, the never-run list, and (Windows) no interactive logon plus a random password nobody knows. What does not: someone with admin on the machine can clear the log or read the service's stored secret, so keep logs on another machine if the record matters. A script that runs as `tether` can also create other accounts, so its logs only prove what the account did while the logs are intact.

Windows detail: the commands run with a full admin token (a service logon is not UAC-filtered). If a domain Group Policy sets "Log on as a service" or the deny rights, it can override the local settings; add `tether` there.

## Existing agents
From 0.0.18 an enrolled agent is moved by a migration step (see [shipping-changes.md](shipping-changes.md)): same machine card, same key, no re-enrol. It does the same as the installer, then restarts under the new account. Left alone (the card says so under `migration`): an agent not in the installer's folder (`/opt/tether-agent`, `C:\Program Files\Tether`), a Linux box without sudo, visudo, useradd or systemd, a Windows domain controller, ARM agents (they never self-update). Those keep running as root/SYSTEM; reinstalling by hand is the way.

## Not covered
The same-named account is not created on machines installed by hand (not using `install.sh` / `install.ps1`). RustDesk's own sessions run under its own service, not as `tether`.
