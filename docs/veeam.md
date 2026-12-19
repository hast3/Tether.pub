# Veeam backup status (Backups tab)

Tether asks Veeam Backup & Replication (VBR) how its jobs are doing, every 15 minutes (every minute while a job is running, with each machine's live task state), by running read-only Veeam PowerShell (`Get-VBRJob`, `Get-VBRBackupSession`, `Get-VBRRestorePoint`) on the Veeam machine through its Tether agent. It never starts, stops or changes a job. It works on Community edition and needs no REST service, port 9419 or Veeam login.

What you see:
- The Veeam machine's card also lists each **backup repository** (name, host, path, free and total space) as Veeam reports it. The repository may be on another host or a datastore, so a missing E: drive on the Veeam VM is not by itself a problem.
- Each machine's **Backups** tab and its card on the Endpoints page: `Veeam: <job> OK, newest 3 h ago` in green, amber or red. A machine that is in no job shows `not in any Veeam job`.
- Red when the job's last run failed or the machine's newest restore point is older than the backup limit (Menu, Settings, default 36 h). Amber for a warning or when it is past three quarters of the limit.
- An alert (Telegram, and the alert log) for each red machine, and a separate alert on the Veeam machine itself when Tether cannot sign in or reach Veeam ("Veeam cannot be asked for backup status").

## Set it up
1. Install the Tether agent on the Veeam server (its machine name must contain "veeam").
2. The agent account (Windows service, normally SYSTEM) must be allowed to read Veeam. By default local administrators are.

Until the first read (up to 15 minutes after deploy) and whenever it fails, the Backups tab shows the reason.

## Limits
- Machines are matched to restore points by name (the part before the first dot, ignoring upper or lower case).
- The size of the backup is not shown yet.
- Each read shows in the audit log as `veeam.run`; the command is not kept in the machine's command list.
