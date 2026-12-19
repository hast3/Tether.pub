# Shipping a change to the agents already in the field

Agents connect out to the server, so everything goes through the server. Three kinds of change, three paths:

| What changed | How it reaches agents | Agent restarts? |
|---|---|---|
| Agent program (new code) | Release the server with a higher `internal/version/VERSION`. Agents download it themselves (see [upgrade-agents.md](install/upgrade-agents.md)); hash-checked, with an automatic rollback if the new one does not check in. | Yes, once |
| One-time machine change (create an account, change the service, set a policy) | A **migration step**: a function added to `migrations` in `cmd/agent/migrate.go`, shipped inside the agent program. | Only if the step says so |
| Scripts, command library, saved automations | Server data (Menu, Scripts / Automations). Nothing to ship: they are used on the next run. | No |

## Version numbers
`internal/version/VERSION` is `major.middle.last`. Every release, feature or fix, adds one to the **last** number. The middle number moves only after the last reaches 99: 0.2.99 is the last 0.2 release, then comes 0.3.0. Never change a version that is already pushed. A test (`internal/version`) checks the file is in this form.

## Shipping a migration step
1. Add the function to the end of `migrations` in `cmd/agent/migrate.go` (and the matching `migrate_other.go` / `service_windows.go` code). It must be safe to run twice: check first, change second. Return a note, or an error to be retried. Never touch `tether-agent.json`: that is the machine's enrolment.
2. Bump `internal/version/VERSION`, add a changelog line, deploy it ([upgrade-server.md](install/upgrade-server.md)). Agents update to the new program but **run no step yet**: the server has to allow it.
3. **One machine first.** In `.env` on the server set `TETHER_MIGRATE_LEVEL=<the step number>` and `TETHER_MIGRATE_ONLY=<machine name>`, then `docker compose up -d` in the Tether folder. That machine runs the step at its next connection (reconnect by restarting its agent, or wait). Check the machine's card (`hello.migration` in `/api/machines`, or Menu, Audit, `agent.migrate`): `N ok: ...`.
4. The rest: remove `TETHER_MIGRATE_ONLY` and run `docker compose up -d` again. Machines that already ran the step skip it. A step that failed says `failed (will retry...)` and tries again at each reconnect.
5. To stop everything at once: set `TETHER_MIGRATE_LEVEL=0` (or remove it) and bring the server up again.

Step 1 so far: move the agent onto the `tether` account and turn on process-creation auditing ([agent-account.md](agent-account.md)).

## If an agent does not come back
- **After a program update**: nothing to do. If the new program has not checked in after 5 minutes (or restarted 3 times), the old one is put back by the agent itself and that version is skipped for an hour. The card shows a "rolled back" alert.
- **After a step that switches the service account** (step 1): the step leaves a marker file. If the restarted agent has not checked in within 5 minutes, it puts the service back on root/SYSTEM itself. Before switching, the step proves the new account works (Windows: a test logon as a service; Linux: `sudo -n` as `tether`).
- **If nothing at all comes back** (machine stays offline, agent dead): you need the machine.
  - Linux: `sudo systemctl edit --full tether-agent`, delete the `User=` and `Environment=TETHER_SUDO=1` lines, then `sudo systemctl daemon-reload && sudo systemctl restart tether-agent`. Logs: `journalctl -u tether-agent`.
  - Windows: in an administrator PowerShell, `sc.exe config TetherAgent obj= LocalSystem` then `Restart-Service TetherAgent`. Logs: Event Viewer, System, source Service Control Manager.
  - The old program is kept beside the new one as `tether-agent.old` / `.failed` until the next update, if you need to put it back by hand.
- Removing the `tether` account itself is not needed to roll back; delete it later with `userdel tether` / `Remove-LocalUser tether` if you want it gone.

## Not covered
Migrations need an agent that can self-update: 0.0.8 or newer, 64-bit Intel/AMD. Older agents and ARM agents need a hand install. A migration only runs with the agent's own rights (root/SYSTEM at first), so a step that needs a person at the keyboard cannot be shipped this way.
