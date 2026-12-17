# Install the Tether server without Docker

Use this on a computer without Docker. You build three programs once with Go, then run the server program yourself. Docker is simpler if you can use it: [server-docker.md](server-docker.md).

**Tested status:** the build was run on a Windows computer with Go and produced the files listed below. The server was started from a build and printed the first-run lines shown, and answered `/api/version`, `/dl/manifest.json` and `/install.sh`. The systemd file and the Windows scheduled task below were not run on a clean machine.

## What you need
- **Go**, the version named on the `go` line of `go.mod` (https://go.dev/dl/). Check: `go version`.
- `git`.
- A computer that stays on: Linux (64-bit) or Windows.

## Steps

**1. Get the code.**

    git clone https://github.com/hast3/Tether.pub.git Tether
    cd Tether

**2. Build.** The server needs the two agent programs in the same folder, because machines download their agent from the server.

Linux, macOS, or Git Bash on Windows:

    sh tools/build.sh

Windows PowerShell (run each line):

    $env:CGO_ENABLED = "0"
    go build -trimpath -o dist\tether-server.exe .\cmd\server
    $env:GOOS = "linux";   go build -trimpath -o dist\tether-agent-linux-amd64 .\cmd\agent
    $env:GOOS = "windows"; go build -trimpath -o dist\tether-agent-windows-amd64.exe .\cmd\agent
    Remove-Item Env:GOOS

You should see a `dist` folder holding `tether-server` (or `tether-server.exe`), `tether-agent-linux-amd64` and `tether-agent-windows-amd64.exe`. The first build downloads libraries and takes a minute or two. The last line printed by the script starts with `Built:`. In Git Bash on Windows the script names the server `tether-server` without `.exe`, so start it from Git Bash with the Linux line below.

**3. Pick a data folder and start the server.** The data folder holds everything Tether stores. Keep it outside the code folder so a `git pull` never touches it.

Linux:

    mkdir -p ~/tether-data
    PORT=8080 ./dist/tether-server --data ~/tether-data

Windows PowerShell:

    $env:PORT = "8080"
    .\dist\tether-server.exe --data "$env:USERPROFILE\tether-data"

You should see (the password differs):

    FIRST RUN: created user 'admin' with password: Ab12Cd34Ef56Gh78  (you will set up MFA at first login)
    Tether listening on :8080

Copy the password. It is printed once only. Open `http://<address of this computer>:8080/` in a browser and continue with [first sign-in](first-sign-in.md).

Settings other than `PORT` are environment variables. The full list, with what each does, is in [configuration](../configuration.md) and `.env.example`. Set them in the same shell before you start the server.

## Keep it running after you close the window

**Linux (systemd).** Save this as `/etc/systemd/system/tether.service`. Change `youruser` and the paths. Copy `.env.example` to `.env` first.

    [Unit]
    Description=Tether server
    After=network-online.target
    [Service]
    User=youruser
    WorkingDirectory=/home/youruser/Tether
    EnvironmentFile=/home/youruser/Tether/.env
    ExecStart=/home/youruser/Tether/dist/tether-server --data /home/youruser/tether-data
    Restart=always
    [Install]
    WantedBy=multi-user.target

Then run `sudo systemctl daemon-reload && sudo systemctl enable --now tether`. `systemctl status tether` should say `active (running)`. Read the first-run password with `sudo journalctl -u tether | grep "FIRST RUN"`.

**Windows.** Use Task Scheduler: a task that runs `tether-server.exe` with the arguments `--data C:\tether-data`, trigger "At startup", and `PORT` set as a machine-wide environment variable (System Properties, Environment Variables). Tether does not ship a Windows service for the server.

## HTTPS
Either use a reverse proxy as described in [server-docker.md](server-docker.md#https-optional-recommended-outside-your-home-network), or start the server with your own certificate: `--tls-cert cert.pem --tls-key key.pem`. Sign-in cookies are marked "secure" only in the second case.

## Where things are
| What | Where |
|---|---|
| Settings | environment variables (`.env` if you use the systemd file above) |
| Everything Tether stores | the folder you gave to `--data` (files `tether.db` and `secret.key`) |
| Program and agent downloads | `dist/` (or the folder named in `TETHER_DL_DIR`) |

## Troubleshooting
- **`go: command not found`**: Go is not installed or not on PATH. Close and reopen the terminal after installing.
- **`go: ... requires go >= ...`**: your Go is older than `go.mod` asks for. Install a newer one.
- **`listen tcp :8080: bind: address already in use`**: pick another `PORT`.
- **A machine running the install command gets `agent binary not available on this server`**: the agent files are not next to the server program. Do step 2 and start the server from that `dist/` folder, or set `TETHER_DL_DIR` to the folder that holds them.
- **No FIRST RUN line**: the data folder already has a database. Reset: `./dist/tether-server --data ~/tether-data --reset-admin-password` prints `admin password: ...`.
