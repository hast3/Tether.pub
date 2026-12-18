# Install the agent on a Linux machine

The **agent** is a small program that runs on a machine you want to watch. It calls out to the Tether server (the server never connects in), so the machine needs no open ports.

**Tested status:** the install script, the `--install` systemd code and the enrol code were read line by line, and the live NPM VM was moved to 0.0.8 with the same binary and the same hash check. The one-liner was not re-run on a clean Linux machine while writing this guide.

## What you need
- A running Tether server and an install command from the dashboard: [first sign-in and enrol token](first-sign-in.md). Click **Linux: show install command**.
- A Linux machine with **systemd** (Ubuntu, Debian, Fedora, Rocky and so on) on a **64-bit CPU**: Intel/AMD (`uname -m` prints `x86_64`) or 64-bit ARM such as a Raspberry Pi 4/5 with a 64-bit OS (`aarch64`). The install script picks the right one. 32-bit ARM (`armv7l`) is not supported.
- `curl` and `sha256sum` (both ship with almost every distribution; check with `curl --version`).
- Root access. Commands below show `sudo`; if you are already root (a fresh Debian has no `sudo`), leave it out. The installer adds `sudo` itself if it is missing.
- The machine can open the server's address in a browser or `curl http://<server>:<port>/api/version` (prints `{"version":"..."}`).

## Steps
**1. Open a terminal on the machine** (SSH or console).

**2. Paste the command from the dashboard.** It looks like this (yours has your address and token):

    curl -fsSL http://192.0.2.20:8080/install.sh | sudo sh -s -- --token <token>

What it does, in order: downloads the agent from your server into `/opt/tether-agent/`, checks its SHA-256 hash against the one the server advertises (if it differs, nothing is installed), removes any older Tether agent service, puts the new program in place, **enrols** (swaps your one-time token for the agent's own secret key, saved in `/opt/tether-agent/tether-agent.json`), writes the systemd service `tether-agent` and starts it.

You should see lines like these, the last one being the finish line:

    2026/12/15 23:01:37 enrolled; config saved to /opt/tether-agent/tether-agent.json
    2026/12/15 23:01:37 RustDesk not installed: skipping RustDesk password
    2026/12/15 23:01:38 service installed and started
    Tether agent installed as the tether-agent service.

(The RustDesk line is normal and harmless; see [optional.md](../optional.md#rustdesk) if you use RustDesk.)

**3. Look at the dashboard.** Within a few seconds a new card with the machine's host name appears on **Machines**, with a green online icon and live CPU, memory and disk.

## Check it worked
    systemctl status tether-agent        # should say: active (running)
    sudo journalctl -u tether-agent -n 20

## What was put where
| What | Where |
|---|---|
| Program | `/opt/tether-agent/tether-agent` |
| The agent's own config (its server address and secret key, mode 600) | `/opt/tether-agent/tether-agent.json` |
| Service file | `/etc/systemd/system/tether-agent.service` |

From 0.0.17 the agent runs as the **`tether`** account (passwordless sudo; commands still get root rights through `sudo`), see [../agent-account.md](../agent-account.md). Agents installed earlier are moved onto it by a migration step ([../shipping-changes.md](../shipping-changes.md)). `tether-agent.json` is written by enrol. **To point the agent at a new server address** (new IP, new name, moved behind HTTPS), change only the `"server"` value in that file, then `sudo systemctl restart tether-agent`. The key stays valid because it is the same Tether server. A different Tether server needs a fresh enrol instead.

## Troubleshooting
- **`usage: install.sh --token <token>`**: the token is missing. Copy the whole command from the dashboard again.
- **`run as root (sudo)`**: the command must run with `sudo` (or as root). Keep `sudo` before `sh`, not before `curl`.
- **`curl: (7) Failed to connect` / `Could not resolve host`**: the machine cannot reach the address in the command. That address is `TETHER_PUBLIC_URL` from the server's `.env` if set, otherwise whatever you had in the browser bar when you clicked Create command ([configuration](../configuration.md)). If it says `localhost` or an address this machine cannot reach, open the dashboard using the server's real address and create a new command. Also check the server's firewall allows the port.
- **`curl: (22) ... 404` or `agent binary not available on this server`**: the server has no agent downloads. Docker installs have them built in; without Docker see "Troubleshooting" in [server-no-docker.md](server-no-docker.md).
- **`hash check failed: nothing was installed`**: the download did not match what the server advertises (cut off, or a proxy changed it). Run the command again. If it keeps failing, the server's agent files changed while downloading: try again in a minute.
- **`enroll failed: server said 401 Unauthorized`**: the token is wrong, already used, expired (1 hour; batch 24 hours) or revoked. Create a new command. The token was copied incompletely if it ends early.
- **`enroll failed: server said 429 Too Many Requests`**: 5 bad attempts from this machine's address; wait 15 minutes.
- **Installed, but no card or "Offline"**: run `sudo journalctl -u tether-agent -n 50`. A line `disconnected: ... connection refused` or `no such host` means the server address is unreachable from here. A line `disconnected: context canceled` about once a minute has been seen on machines that still show online; it has not been traced to a fault.
- **`systemctl: command not found`** or the machine runs Alpine/OpenRC: not supported yet; the agent only knows systemd.
- **`exec format error`** or **`this CPU (...) is not supported`**: 32-bit ARM or another CPU with no agent build. Watch that machine's host through [hypervisors](../hypervisors.md) instead.
- **Installed it twice and now see two cards**: each enrol creates a new machine. Open the old card and click **Revoke this machine** at the bottom.
- **The server uses HTTPS with a self-signed certificate**: the download and the agent reject it. Use a certificate from a real authority (for example Let's Encrypt behind your proxy).

## Machines the agent does not run on
| Machine | What to do |
|---|---|
| 64-bit ARM (Raspberry Pi 4/5 on a 64-bit OS, ARM servers) | Supported from 0.0.83; same one-liner. Built and tested in code only, not yet on a real Pi. |
| Proxmox LXC container (Debian/Ubuntu template) | Works like any systemd Linux; the one-liner inside the container. |
| Alpine (OpenRC) | Not supported (no systemd). The install script stops with a clear message. |
| 32-bit ARM, macOS, FreeBSD / TrueNAS CORE | No agent build. Watch them as VMs through the [hypervisor page](../hypervisors.md), or not at all. TrueNAS SCALE is Debian with systemd, but it is an appliance: installing extra services on it is at your own risk. |
| Appliances (pfSense/OPNsense, NAS firmware, routers) | Do not install agents on them. If they are VMs, the hypervisor page shows their power, CPU and memory. |
