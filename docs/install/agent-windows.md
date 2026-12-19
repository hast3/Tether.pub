# Install the agent on a Windows PC or server

The **agent** is a small program that runs on a machine you want to watch. It calls out to the Tether server (the server never connects in). On Windows it runs as a service named **TetherAgent**, so it starts with Windows and needs no one logged in.

**Tested status:** the install script, the service code and the enrol code were read line by line, and the Windows build compiles. The Windows service install was **not run on a real PC yet** (the same limit is noted in STATUS for version 0.0.8). Treat the "You should see" lines below as what the code prints, not as a recording.

## Easiest: the double-click installer (0.0.37)
1. Open the Tether dashboard in a browser, go to **Endpoints**, click **Download agent**, then **Windows: download installer**. The file `tether-setup.exe` has your server address and a single-use token (valid 1 hour) inside, so treat it like a password and delete it after use.
2. On the PC, double-click it and answer **Yes** to the Windows permission question. A box says "Installing Tether" for about 20 seconds, then "Tether is installed" or "Tether was NOT installed" with the reason.
3. The PC appears on **Endpoints** within a few seconds.

It does the same steps as the command below (removes an older agent, creates the `tether` account and `C:\Program Files\Tether`, enrols, starts `TetherAgent`). Windows may say the publisher is unknown, because the file is not code-signed: choose **More info, Run anyway**.

**One file for many PCs (optional, off by default).** On **Endpoints**, click **Switch on** under "Shared installer". While it is on, anyone on your network can open `http://<server>:<port>/setup`, press **Download for Windows** and install a PC with no sign-in; the key inside works for any number of PCs for a year. Click **Switch off** to revoke it (files already downloaded stop working; PCs already installed keep working). Switching on again makes a new key.

Tested 2026-12-16: the file downloaded from `/setup` and run on a test server (Windows Server 2022, over WinRM, so no one saw the boxes) installed the service and the machine appeared. The real UAC prompt and the result boxes were **not** seen on a screen; over WinRM the last box has no one to close it.

## The command instead (what the installer replaces)

## What you need
- A running Tether server and an install command from the dashboard: [first sign-in and enrol token](first-sign-in.md). The page only shows a Linux command, so click **Linux: show install command** and copy the token from it (the long random part after `--token`). Put it in the command below.
- Windows 10, 11 or Server 2016 or newer, **64-bit** (Settings, System, About shows "x64-based processor"). 32-bit and ARM Windows are not supported.
- Windows PowerShell 5.1 (already on Windows 10/11) or PowerShell 7.
- A user with administrator rights.
- The PC can open the server's address in a browser.

## Steps
**1. Open PowerShell as administrator.** Click Start, type `PowerShell`, right-click **Windows PowerShell**, choose **Run as administrator**, answer **Yes**. The title bar says "Administrator: Windows PowerShell". A normal window will not work.

**2. Paste the command from the dashboard.** (Right-click inside the window pastes.) It looks like this (yours has your address and token):

    & ([scriptblock]::Create((irm http://192.0.2.20:8080/install.ps1))) -Token <token>

Press Enter. What it does, in order: downloads the agent from your server to a temporary file, checks its SHA-256 hash against the one the server advertises (if it differs, nothing is installed), removes an older Tether service if one is there, creates the local admin account `tether` (random password, no interactive logon; the service runs as it, see [../agent-account.md](../agent-account.md)), creates `C:\Program Files\Tether\` and locks it to SYSTEM and Administrators, moves the program in, **enrols** (swaps your one-time token for the agent's own secret key, saved in `tether-agent.json` beside the program), registers the `TetherAgent` service to start automatically, and starts it.

You should see:

    2026/12/15 23:01:37 enrolled; config saved to C:\Program Files\Tether\tether-agent.json
    2026/12/15 23:01:37 RustDesk not installed: skipping RustDesk password
    2026/12/15 23:01:38 service installed and started
    Tether agent installed as the TetherAgent service.

(If RustDesk is installed on the PC, it also asks for a RustDesk password: press Enter to skip. See [optional.md](../optional.md#rustdesk).)

**3. Look at the dashboard.** Within a few seconds a card with the PC's name appears on **Endpoints**, with a green online icon.

## Check it worked
    Get-Service TetherAgent        # Status should say: Running

## What was put where
| What | Where |
|---|---|
| Program | `C:\Program Files\Tether\tether-agent.exe` |
| The agent's own config (server address and secret key) | `C:\Program Files\Tether\tether-agent.json` |
| Service | `TetherAgent` (Services app, "Tether agent"), automatic start, restarts itself 5 seconds after a crash |

The service runs as the **Local System** account, so commands run from the dashboard run with full rights on this PC. Do not edit `tether-agent.json` by hand. The service writes no log file; use `Get-Service` and the dashboard card to judge health. To see the agent's messages, run it by hand: `Stop-Service TetherAgent`, then `& "C:\Program Files\Tether\tether-agent.exe"` in an admin window (stop with Ctrl+C, then `Start-Service TetherAgent`).

## Troubleshooting
- **`Run this in an administrator PowerShell.`**: you opened a normal window. Redo step 1.
- **`irm : Unable to connect to the remote server` / `The remote name could not be resolved`**: the PC cannot reach the address in the command. That address was whatever was in your browser bar when you clicked Create command. If it says `localhost`, open the dashboard with the server's real address and create a new command. Check the server's firewall allows the port.
- **`Hash check failed: nothing was installed.`**: the download did not match what the server advertises. Run the command again.
- **`agent binary not available on this server`** (404): the server has no agent files; see [server-no-docker.md](server-no-docker.md) troubleshooting. Docker installs have them.
- **`enroll failed: server said 401 Unauthorized`** / **`Install failed (exit 1)`**: the token is wrong, used, expired (1 hour; batch 24 hours) or revoked. Create a new command. Note a token is used up the moment enrol succeeds.
- **Enrol worked but the service did not start** (the output has `enrolled;` and then `install failed:`): the PC is enrolled, so do **not** use a new token. Finish with:

      & "C:\Program Files\Tether\tether-agent.exe" --install

  If the error says "need an administrator", you are not in an administrator window.
- **Card shows Offline though the service is Running**: the PC cannot reach the server address (firewall, VPN, DNS), or the server was moved. Outbound access to the server's port is all that is needed.
- **Two cards for one PC**: each enrol creates a new machine. Open the old card and click **Revoke this machine** at the bottom.
- **The server uses HTTPS with a self-signed certificate**: Windows rejects it. Use a certificate from a real authority.
