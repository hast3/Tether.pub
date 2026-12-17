# Upgrade the Tether server

An upgrade replaces the **program**. Your **settings** (`.env`) and **data** (the `data/` folder) are separate and are never touched by it. Agents then update themselves ([upgrade-agents.md](upgrade-agents.md)).

**Tested status:** these steps (back up data, ship new code, `docker compose up -d --build`, check the version) are how a running server is upgraded. Database changes between versions only add tables and columns; the code never deletes data. Going back to an older version was not tested: restore your backup if you need to.

## What you need
- The server from [server-docker.md](server-docker.md) or [server-no-docker.md](server-no-docker.md), and a terminal on it.

## Docker
**1. Back up first** (about a minute of downtime; stopping gives a clean copy of the database):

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
