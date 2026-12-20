# Upgrade the Tether server

An upgrade replaces the **program**. Your **settings** (`.env`) and **data** (the `data/` folder) are separate and are never touched by it. Agents then update themselves ([upgrade-agents.md](upgrade-agents.md)).

**Tested status:** these steps (back up data, ship new code, `docker compose up -d --build`, check the version) are how a running server is upgraded. Database changes between versions only add tables and columns; the code never deletes data. Going back to an older version was not tested: restore your backup if you need to.

## What you need
- The server from [server-docker.md](server-docker.md) or [server-no-docker.md](server-no-docker.md), and a terminal on it.

## Docker
**1. Back up first.** The quickest way is Menu, Settings, **Export server** (no downtime). Or by hand (about a minute of downtime; stopping gives a clean copy of the database):

    cd Tether
    docker compose stop
    sudo tar -czf ../tether-data-backup-$(date +%Y%m%d).tgz data .env
    docker compose start

You should see a `tether-data-backup-<date>.tgz` file next to the Tether folder. Check with `ls -l ../tether-data-backup-*`.

**2. Get the new code and rebuild.**

    git pull
    docker compose up -d --build

You should see the build run and end with `Container tether  Started` (or `Recreated`/`Running`).

**3. Check the version.**

    curl http://localhost:8080/api/version

It should print the new number, for example `{"version":"0.0.9"}` (use your PORT). Compare with `cat internal/version/VERSION`.

## Without Docker
1. Stop the server (Ctrl+C, or `sudo systemctl stop tether`).
2. Back up the data folder: copy the whole folder you gave to `--data` somewhere safe.
3. In the Tether code folder: `git pull`, then `sh tools/build.sh` (Windows: the PowerShell lines in [server-no-docker.md](server-no-docker.md)). All three programs in `dist/` must be rebuilt, because the agent downloads are served from there.
4. Start the server again (same command as before, or `sudo systemctl start tether`).
5. Check `curl http://localhost:8080/api/version`.

## Automatic updates (Docker)
The `updater` service in `docker-compose.yml` keeps the server up to date. Every 6 hours it fetches the repo. If there is a newer commit it **builds the new version first** (if the build fails nothing changes), stops the server, saves `data` and `.env` to `auto-backups/` (the 5 newest are kept), starts the new version and waits for `/api/version` to answer. If it does not answer, it puts the old code back and rebuilds it, and does not retry that same commit. It does nothing if you edited tracked files. Agents then update themselves as usual. The server is down for about a minute during a swap.

Turn it on once, in the Tether folder:

    git pull
    docker compose up -d

Run `docker compose up -d` from the Tether folder itself (the updater needs that path). After that there is nothing to schedule or run by hand.

- Change how often it checks: add `UPDATE_HOURS=12` (any whole number of hours) to `.env`, then `docker compose up -d`.
- See what it did: `docker compose logs --tail 20 updater`. Check now: `docker compose restart updater`.
- Turn it off: `docker compose stop updater` (use `docker compose rm -sf updater` to remove it for good).
- It needs access to the Docker socket (that is how it rebuilds the server), so only use it on a machine you trust with that.

**Not tested on a real server yet:** the swap and rollback were run only against a stand-in Docker. Watch `docker compose logs updater` after the first update.

**Update now:** Menu, **About** shows the version and, on the Docker install, an **Update now** button. It says "Up to date", "Update available: vX" or "Can't check right now", and is lit only when a newer version is published. Pressing it makes the updater check and apply the update straight away, then the page reloads. Without the Docker updater, About says updates are manual.

## What happens next
- The dashboard page notices the change within about a minute and shows "Tether updated to vX, Reload". Click **Reload**.
- Machines show a red tag "agent out of date (vX)" until their agent has updated itself. That normally clears within a few minutes after the server restarts.

## What survives
| Survives | Why |
|---|---|
| Users, MFA, passwords, machines and their keys, history, alerts, credentials, settings | all in `data/` |
| Your `.env` | not part of the code |
| Agents keep their enrolment | they hold their own key; the server only needs the same database |

## Troubleshooting
- **`git pull` says local changes would be overwritten**: you edited a tracked file. Settings belong in `.env`, never in the code. Save your edit elsewhere (`git diff > my-change.patch`), run `git checkout -- <file>`, then pull again.
- **The version still shows the old number**: the build did not finish. Run `docker compose up -d --build` again and read its last lines. Without Docker, you rebuilt but did not restart.
- **Page loads but agents never turn "up to date"**: open `http://<server>:<PORT>/dl/manifest.json`. It should list both agent files; if not, the agent downloads are missing (see troubleshooting in [server-no-docker.md](server-no-docker.md)).
- **Something broke and you want the old version**: stop the server, put the old code back (`git checkout <older version>`), restore the backup (`sudo tar -xzf ../tether-data-backup-<date>.tgz`), build and start again.
