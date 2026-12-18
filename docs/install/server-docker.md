# Install the Tether server with Docker

The server is the one computer that shows the dashboard. Install it once. Machines you want to watch get an **agent** later (see the [guide list](../../README.md#pick-your-install)).

**Tested status:** these are the same commands used to deploy a running Tether server. The compose file and Dockerfile were read line by line; a from-scratch run on a clean host was not repeated while writing this guide. The first-run log lines below were captured from a real server start.

**Root or not:** commands here are written for a root shell (a fresh Debian install has no `sudo`). If you are a normal user, put `sudo` in front of `docker` and of the install commands.

## What you need
- A computer that stays on, with **Docker Engine and the Compose plugin**. Check: `docker compose version`. It should print `Docker Compose version v2...`. If the command is not found, install Docker first: https://docs.docker.com/engine/install/
- `git`. Check: `git --version`.
- About 500 MB of disk for the build, and internet access during the build (it downloads Go and Alpine images and Go libraries).
- A free TCP port. 8080 is the default.

## Steps

**1. Get the code.**

    git clone https://github.com/hast3/Tether.pub.git
    cd Tether.pub

You should see `Cloning into 'Tether.pub'...` and end up in a folder holding `docker-compose.yml`. (If the repository is private, sign in to GitHub on this computer first.)

**2. Make your settings file.** `.env` is your config. It is not part of the code and git ignores it. See [configuration](../configuration.md).

    cp .env.example .env

Open `.env` in any editor (`nano .env`). Look at two lines: `PORT=8080` (change it if 8080 is taken) and `TETHER_PUBLIC_URL` (the address your machines will reach this server on, for example `http://192.0.2.10:8080`; you can leave it empty, then install commands use the address in your browser bar). Leave everything else empty.

**3. Build and start.**

    docker compose up -d --build

The first run takes a few minutes. At the end you should see:

    Container tether  Started

**4. Read the first admin password.** It is printed once.

    docker compose logs tether

You should see two lines like these (the password differs):

    FIRST RUN: created user 'admin' with password: Ab12Cd34Ef56Gh78  (you will set up MFA at first login)
    Tether listening on :8080

Copy the password now. To find it later: `docker compose logs tether | grep "FIRST RUN"`. If it is gone, see "I lost the password" below.

**5. Open the dashboard.** In a browser on any computer on your network go to `http://<address of this computer>:<PORT>/`, for example `http://192.0.2.20:8080/`. You should see a sign-in box. Continue with [first sign-in and getting an enrol token](first-sign-in.md).

## Check it worked
On the server computer, `curl http://localhost:8080/api/version` prints `{"version":"0.0.83"}` (your number may be newer). `docker compose ps` shows `tether` as `running`.

## HTTPS (optional, recommended outside your home network)
In this setup Tether speaks plain HTTP. Put a reverse proxy (Nginx Proxy Manager, Caddy, Traefik) in front of it and give the proxy your certificate. The proxy must:
- pass WebSocket connections (agents use `/api/agent/ws`; in Nginx Proxy Manager turn on "Websockets Support"), and
- send the `X-Forwarded-Proto: https` header (most proxies do by default), so the install commands Tether shows start with `https://`.

Set `TETHER_PUBLIC_URL=https://<your name>` in `.env` so install commands and new agents use the https address whatever address you browse from. Without it, they use the address in your browser's address bar. Full example with Nginx Proxy Manager: [https-npm.md](../https-npm.md).

## Where things are
| What | Where |
|---|---|
| Your settings | `.env` next to `docker-compose.yml` |
| Everything Tether stores (machines, users, history, keys) | the `data/` folder next to `docker-compose.yml` (inside the container: `/data`) |
| The program and agent downloads | inside the image, `/app` (rebuilt on every upgrade, never edit) |

## Troubleshooting
- **`env file .../.env not found`**: you skipped step 2. Run `cp .env.example .env`.
- **`address already in use` or `port is already allocated`**: another program uses that port. Change `PORT` in `.env`, then run `docker compose up -d`.
- **`permission denied ... docker.sock`**: your user may not use Docker. Put `sudo` in front of each `docker` command.
- **The page does not load from another computer but `curl localhost` works**: a firewall blocks the port. On Ubuntu: `sudo ufw allow 8080/tcp` (use your PORT).
- **`docker compose logs tether` shows no FIRST RUN line**: that line only appears when `data/` is empty, and the container's log is lost if the container is recreated. An admin already exists. Reset the password:

      docker compose exec tether /app/tether-server --data /data --reset-admin-password

  You should see `admin password: <new password>`. Two-step sign-in (MFA) stays set up.
- **I lost the password**: same command as above.
- **The build fails while downloading**: the computer has no internet. Fix DNS or proxy settings and run step 3 again.
- **`data/` belongs to root**: normal, the container runs as root. Use `sudo` to copy or back it up.
