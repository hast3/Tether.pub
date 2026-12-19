# First sign-in, and where the enrol token comes from

Do this once after the server is running, then again every time you add machines.

**Tested status:** every label below was read from the dashboard's source (`internal/server/web/`); the sign-in rules from `internal/server/auth.go`. The dashboard was not clicked through while writing this guide.

## What you need
- The server running ([Docker](server-docker.md) or [no Docker](server-no-docker.md)).
- The first admin password from the server log.
- A phone with an authenticator app (Aegis, 1Password, Google Authenticator, Microsoft Authenticator and similar). Two-step sign-in is required, there is no way to skip it.

## Part 1: first sign-in
1. Open the dashboard address (`http://<server address>:<PORT>/`).
2. Type `admin` as the user name and paste the password from the log. Click **Continue**.
3. The page now says **Set up two-step sign-in** and shows a square QR code. In your authenticator app choose "add account", scan the code. (Cannot scan? Click **Can't scan?** under the code and type the key shown into the app.)
4. The app shows a 6-digit number that changes every 30 seconds. Type the current number into the **6-digit code** box and click **Sign in**. The page then shows **8 recovery codes, once**: click **Copy** or **Download**, keep them somewhere safe (not on this server), then **I saved them, continue**. You land on the **Endpoints** page, which says "No machines yet. Use Download agent."
5. Change the password now: click the menu button (three lines, top right), then **Change password**. The new password must be at least 12 characters. After saving, you are signed out; sign in again with the new password and a fresh 6-digit number.

Good to know: you are signed out after 30 minutes of doing nothing (and after 8 hours no matter what). Five wrong passwords or codes in a row from one address lock sign-in for 15 minutes.

## Part 2: get the enrol token (the install command)
An **enrol token** is a one-time password that lets one new machine join. You never type it by hand: the dashboard builds the whole install command for you with the token inside.

1. On the **Endpoints** page click **Download agent** (button on the right of the "Endpoints" heading). A small panel opens; **Close** (or the same button) shuts it. It also shuts by itself when a new machine appears.
2. Choose the type of the machine you are adding:
   - **Windows: download installer** gives `tether-setup.exe` (double-click, answer Yes), or
   - **Linux: show install command** shows the command with a one-time token inside, for example (the token is the long random part):

         curl -fsSL http://192.0.2.20:8080/install.sh | sudo sh -s -- --token AbCd...

   Click **Copy**. **The token is shown only this once.** If you leave the page, click Linux again for a new one; the old token stays valid until it runs out but you cannot read it again.
3. A token works for **1 hour and 1 machine**. (The Windows download is the same.) The old batch option is gone from the page; the shared installer switch at the bottom of the panel covers many PCs.
4. Go to the machine and follow [Linux](agent-linux.md) or [Windows](agent-windows.md).

**The address in the command is the one in your browser's address bar.** If you opened the dashboard as `http://localhost:8080/`, the machine you install on cannot reach "localhost". Open the dashboard with the server's real address (e.g. `http://192.0.2.20:8080/`) before you click Create command.

## Other tokens you may meet
- **API token** (menu, **API tokens**): lets a program run commands on your machines. See [docs/api-commands.md](../api-commands.md). Not needed for installing.
- **Status key** (`TETHER_API_KEY` in `.env`): a password for the read-only counts page used by dashboard tiles. Not needed for installing.

## Part 3: get alerts on your phone
Until you do this, alerts only show on the **Alerts** page and nobody is told.
1. Menu, **Settings**. The first card is **Notification channels**; click **Add your first channel**.
2. Pick where messages should go (Telegram, ntfy, Discord, Slack, Teams, email or any webhook). The form explains where to find each piece, for example the ntfy topic or the Discord webhook address.
3. Click **Save channel**, then **Test** next to it. It says Passed or Failed with the reason.
4. Under **Which alerts go where** every alert starts ticked for every channel, so you can leave it as is.
5. Optional: under **Watched services and certificates**, add a service (a host and port that should answer) or a certificate (for example `example.com`, port `443`).

## Optional: control VMs from Tether
Tether only reads your hypervisors until you add a separate `tether-ops` login (ESXi: restart, power, snapshots, memory, disk grow). Setup is in [docs/hypervisors.md](../hypervisors.md#vm-actions-on-esxi-optional-the-tether-ops-login).

## Troubleshooting
- **Wrong password right after install**: the password is the one in the log, and it is case-sensitive. Reset it with the command in the server guide.
- **"Two-step code" rejected**: your phone's clock is wrong, or the code expired; wait for the next number and type it again. Turn on automatic time on the phone and on the server.
- **Lost the phone, with a recovery code**: sign in with the password, then type one recovery code (like `1a2b-3c4d-5e6f-7a8b`) where the 6-digit number goes. Each code works once. Settings shows how many are left and **Make new recovery codes** replaces the set.
- **Lost the phone, no recovery code**: on the server computer run `tether-server --data <data folder> --reset-admin-mfa` (Docker: `docker compose exec tether /app/tether-server --data /data --reset-admin-mfa`). Your password stays; the next sign-in sets up two-step again with a new QR code and new recovery codes. This cannot be done from the web page on purpose, so nobody without access to the server can take over. The sign-in page's **Forgot password / lost your phone?** link shows the same commands.
- **The Linux command shows an error in red**: the server refused the request; the message says why.
