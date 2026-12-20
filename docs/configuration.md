# Configuration: what is config, what is code

Tether keeps three things apart. Nothing in your config is inside the code folder's tracked files, so `git pull` and rebuilds never overwrite it.

| Thing | Is it code or yours? | Where | In git? |
|---|---|---|---|
| The programs (server, agents) | code | the image (`/app`) or `dist/` | no (built) |
| **Server settings file** `.env` | **your config** | next to `docker-compose.yml` (Docker) or environment variables (no Docker) | **no** (gitignored); `.env.example` is the template |
| **Data folder** `data/` | **your data** | next to `docker-compose.yml` (Docker: `/data` inside) or the folder you pass to `--data` | **no** (gitignored) |
| **Agent config** `tether-agent.json` | **your config**, written by enrol | beside the agent program | **no** (gitignored) |

**Rule of thumb:** if a file is called `.env`, `*.json` beside an agent, or lives under `data/`, it is yours. Everything else in the folder is code and may be replaced by an upgrade.

## 1. Server settings (`.env`)
Copy `.env.example` to `.env` and edit the copy. The template has every setting, each with a comment. Summary:

| Setting | Default | What it does |
|---|---|---|
| `TETHER_PUBLIC_URL` | empty | The address agents and install commands use, for example `http://192.0.2.10:8080` or `https://tether.example.org`. Empty = the address in your browser bar when you click Download agent. Set it when you reach the dashboard by a name or address your machines cannot use (localhost, a VPN name, a proxy). Changing it later does not move enrolled agents (see section 3). |
| `PORT` | `8080` | Port the dashboard listens on. (Without Docker, `--addr :9000` on the command line overrides it.) |
| `UPDATE_HOURS` | `6` | Docker only: how often the `updater` service checks for a new version, in whole hours. See [upgrade-server.md](install/upgrade-server.md). |
| `TETHER_TRUSTED_PROXIES` | empty | Reverse-proxy addresses (comma-separated IPs or CIDRs, e.g. the NPM VM) whose `X-Forwarded-For` Tether believes. See [https-npm.md](https-npm.md). |
| `TETHER_REMOTE_HOST`, `TETHER_ACCESS_TEAM`, `TETHER_ACCESS_AUD`, `TETHER_ACCESS_EMAILS` | empty | Remote access through a Cloudflare tunnel and Access: the public name, your Access team, the app's AUD tag, and the emails allowed in. Empty = every request that comes through Cloudflare is refused. See [remote-access.md](remote-access.md). |
| `TETHER_API_KEY` | empty | Password for the read-only counts page `GET /api/status`. Empty = page off (answers 401). Used for dashboard tiles: [optional.md](optional.md#homepage-tile). |
| `TETHER_SECRET_KEY` | empty | Encrypts saved credentials. Empty = random key in `data/secret.key`. Set it to keep the key outside the data folder. Changing it makes saved credentials unreadable. |
| `TETHER_DL_DIR` | empty | Folder with the agent downloads. Empty = beside the server program. |
| `TETHER_SERVER_MACHINE` | empty | Which card gets the "Tether server" icon, if the automatic guess is wrong. |
| `TETHER_RUSTDESK_SERVER`, `TETHER_RUSTDESK_KEY`, `TETHER_RUSTDESK_PASSWORD` | empty | Optional auto-install of RustDesk on new Linux machines: [optional.md](optional.md#rustdesk). Server and key must both be set. |
| `TETHER_RUSTDESK_WINDOWS` | empty | Windows machine names (comma separated) that may also get the RustDesk auto-install. Empty = Linux only. |
| `TETHER_RUSTDESK_TAKEOVER` | empty | Machine names (comma separated, or `*` for all) where Tether may set `TETHER_RUSTDESK_PASSWORD` on a RustDesk that was already installed. Empty = only on installs Tether did itself. |
| `TETHER_TELEGRAM_TOKEN`, `TETHER_TELEGRAM_CHAT` | empty | Telegram setup copied once into a "Telegram" notification channel on first start after upgrade (see optional.md); later changes are made in Settings. |
| `TETHER_VM_NAME_PREFIX` | empty | A prefix your VM names carry and machine names do not (or the other way round), for example `lab-`: the VM `lab-web` then matches the card `web` on the hypervisor and Veeam lines. Empty = names must match exactly (case and `.domain` ignored). |
| `TETHER_ALWAYS_BLOCK` | `home.?assistant\|hassio\|haos` | Machine-name pattern (case ignored) where no command, script, patch install or automation ever runs, whatever Settings say. Setting it replaces the default, so keep `home.?assistant\|hassio\|haos` in it if you have Home Assistant, e.g. `home.?assistant\|hassio\|haos\|^game-`. An invalid pattern stops the server with a message naming this setting. |
| `TETHER_PLAYER_GATE` | empty | VM-name pattern (case ignored) for game servers: Restart, Shut down, Memory and Disk changes on a matching VM are refused while the Tether agent of the same name reports player connections, or is offline or too old to say, and a safety snapshot is taken first. Empty = no VM is gated. See [hypervisors.md](hypervisors.md). |
| `TETHER_MIGRATE_LEVEL`, `TETHER_MIGRATE_ONLY` | empty | Maintainers only: lets agents run built-in migration steps up to that level, optionally only on the listed machines ([shipping-changes.md](shipping-changes.md)). Leave empty. |

After editing: Docker `docker compose up -d` (it recreates the container with the new values); without Docker restart the server with the same variables set.

Command-line options of the server program (no Docker; in Docker the image fixes `--data /data`): `--addr` listen address, `--data` data folder (default `data` next to where you start it), `--tls-cert` and `--tls-key` your own certificate, `--reset-admin-password` print a new admin password and exit (two-step stays), `--reset-admin-mfa` clear the admin's two-step sign-in and recovery codes and exit (password stays; the next sign-in sets it up again), `--setup-viewer` create or reset a read-only "viewer" login (prints its password and MFA secret) and exit.

## 2. Settings inside the dashboard (stored in the data folder)
Menu, **Settings** changes these (Menu, **Credentials** holds per-machine saved logins). They live in the database, so they are part of your data and survive upgrades. There is no file to edit.

| Label on the page | Default | Meaning |
|---|---|---|
| Alert when offline for (minutes) | 5 | How long a machine may be silent before an alert |
| Alert when a disk is this full (%) | 90 | 50 to 100 |
| Alert when the newest backup file is older than (hours) | 36 | Applies to backup folders you set on a machine's Backups tab |
| Keep history for (days) | 30 | One sample a minute per machine; older ones are deleted |
| Never run commands on these machines | empty | Machine names, comma separated; the Commands tab refuses there |

## 3. Agent config (`tether-agent.json`)
Created by enrol, mode 600, next to the agent program (`/opt/tether-agent/` on Linux, `C:\Program Files\Tether\` on Windows). It holds three values: the server address, the agent's id and the agent's secret key. Do not copy it between machines (two machines using one key replace each other's connection).

**Changing the server address** (new IP, new DNS name, now behind HTTPS) for the same Tether server: on each agent, edit only the `"server"` value in `tether-agent.json` and restart the service (Linux `sudo systemctl restart tether-agent`, Windows `Restart-Service TetherAgent` in an admin PowerShell). The id and key stay valid. Agents keep retrying the old address every minute until you do. Moving to a **different** Tether server (new data folder) needs a fresh enrol: uninstall and install again.

Agent options (`tether-agent --help`): `--server`, `--token` (enrol), `--install`, `--uninstall`, `--config <file>` (use another config file), `--rustdesk-password`.

## What survives an upgrade
| Upgrade | Survives |
|---|---|
| Server | `.env`, all of `data/` (users, MFA, machines, history, credentials, settings, `secret.key`). Only the program is replaced. |
| Agent (self-update or by hand) | `tether-agent.json`; the machine keeps its card. |

## Back up
**The easy way:** Menu, Settings, **Export server**. Type a password and you get one file, `tether-export-<date>.tether`, with everything: users, machines, flows, saved credentials, settings, the key that opens saved credentials and your `.env` settings. The server keeps running. Keep the file and its password safe: together they open everything. The file is the same on Windows, Linux and Docker. The manual method below still works as a fallback.

**What to back up:** `data/` and `.env`. Nothing else is needed to rebuild the server from scratch. Agents need no backup (they can be re-enrolled).

Copy while the server is stopped, so the database is complete:

    cd Tether
    docker compose stop
    sudo tar -czf ../tether-backup-$(date +%Y%m%d).tgz data .env
    docker compose start

Without Docker: stop the server, copy the `--data` folder (and your environment settings), start it again.

Treat the backup as a secret: it holds the key to every enrolled agent and `secret.key`. Keep it somewhere only you can read.

## Restore, or move to another computer
**The easy way:** (1) while the old server is still on, point each agent at the new address if it will change (section 3). (2) Install the new server and open it. On its sign-in page choose **Restore from an export**, pick the file, type its password, read the summary, tick which `.env` settings to bring (address and folder settings are unticked by default) and press Restore. On a server already in use, the same thing is Settings, **Import an export**; it saves a restore point (`pre-import-<time>.tether` in the data folder) first. Then sign in with your old user name, password and phone. Settings you bring across are kept in `data/tether.env` and win over the same names in `.env`.

**The manual way (fallback):**
1. Install the server on the new computer ([server-docker.md](install/server-docker.md)) but **stop before step 3** (do not start it).
2. Put your backed-up `data/` folder and `.env` in the Tether folder (`sudo tar -xzf tether-backup-<date>.tgz`).
3. `docker compose up -d --build`. Sign in with your old password and phone.
4. Agents keep the address they were enrolled with. If the new computer has the same address (or you move the old name/IP to it), they reconnect on their own. If the address changed, change `"server"` in each agent's `tether-agent.json` and restart it (section 3), and set `TETHER_PUBLIC_URL` if you use it.
