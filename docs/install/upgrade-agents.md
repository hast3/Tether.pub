# Upgrade the agents

**Short answer: you do nothing.** When the server is newer than an agent, the agent updates itself.

**Tested status:** read from `cmd/agent/update.go` and the update tests; the live NPM VM agent was moved from 0.0.7 to 0.0.8 by hand because 0.0.7 cannot update itself. A self-update from 0.0.8 to a newer version has not happened yet.

## How the automatic update works
1. When an agent connects (and then every 5 minutes) it asks the server `/dl/manifest.json` which version it has. It asks at most once a minute.
2. If the server's version is higher, it downloads its own file, checks the SHA-256 hash, keeps the old program as `tether-agent.old`, puts the new one in place and exits. systemd (Linux) or the service recovery rule (Windows) starts the new one 5 seconds later.
3. If the new agent does not check in within 5 minutes (or restarts 3 times without checking in), the old program is put back and that version is skipped for one hour. Nothing for you to do; the machine stays online on the old version.

Works for agents **0.0.8 and newer**, on **Linux or Windows, 64-bit Intel/AMD only**. ARM agents never self-update.

## How to tell
- A machine card with a red tag **agent out of date (vX)** has an agent older than the server. It disappears after the update.
- On Linux: `sudo journalctl -u tether-agent | grep -i update` shows `updated to X; restarting` then `update to X confirmed`, or `did not check in: rolling back`.

## By hand (agents older than 0.0.8, or one that is stuck)
Version 0.0.7 and older have no self-update.

**Linux** (replace the address with your server's):

    SERVER=http://192.0.2.20:8080
    curl -s $SERVER/dl/manifest.json
    sudo systemctl stop tether-agent
    sudo curl -fsSL $SERVER/dl/tether-agent-linux-amd64 -o /opt/tether-agent/tether-agent.new
    sha256sum /opt/tether-agent/tether-agent.new

Compare the long hash printed by `sha256sum` with the one next to `tether-agent-linux-amd64` in the manifest. Only if they are identical:

    sudo chmod 755 /opt/tether-agent/tether-agent.new
    sudo mv /opt/tether-agent/tether-agent.new /opt/tether-agent/tether-agent
    sudo systemctl start tether-agent

The machine keeps its card because `tether-agent.json` is not touched. Within seconds the card is online and the red tag is gone.

**Windows:** open an administrator PowerShell and run the install command from **Download agent** again. It replaces the program. It also enrols again, so you get a **second card** for the PC; open the old one and click **Revoke this machine**.

## Troubleshooting
- **Red tag stays after 15 minutes**: look at the log (Linux, command above). `no manifest` or `download:` errors mean the agent cannot reach the server's `/dl/` files. `did not check in: rolling back` means the new version failed on this machine: the log of the new run is the clue; the version is skipped for an hour and then tried again.
- **Tag stays on an ARM machine**: expected, see [agent-linux.md](agent-linux.md#arm-boards-raspberry-pi).
