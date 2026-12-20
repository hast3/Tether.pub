# Run commands through the Tether API (scripts and automation)

**Risk, plainly:** this is remote code execution on the machine, as the user the Tether agent runs as (root on the Linux VMs). Anyone holding a token can do anything on every machine. No call works without a valid token or an admin session. Use it only over the LAN (`http://tether.example.org:8080`) or TLS; never send the token across the internet in plain HTTP. Every run is written to the audit log (who, which machine, when, command, short output).

## Token
An admin creates and revokes tokens on the **Tokens** page of Tether (shown once). Keep it in a secrets file outside any git repo, for example `export TETHER_TOKEN=...` in a file only you can read. Revoking it on the Tokens page stops it at once.

## Calls
Every request: `Authorization: Bearer $TETHER_TOKEN`. POST also needs the header `X-Tether: 1`.

1. List machines (ids, online flag): `GET /api/machines`
2. Run a command: `POST /api/machines/<machine-id>/exec` with JSON `{"cmd":"uptime","timeout":60}` (timeout seconds, default 60, max 600). Returns `{"id":"<command-id>"}`; `409` if the machine is offline.
3. Poll the result every second or two: `GET /api/commands/<command-id>`. `state` is `running`, then `done` or `failed` (timeout, no answer). When finished: `exit`, `stdout`, `stderr` (each cut at 20000 bytes), `detail`.

Example (curl):

    curl -s -H "Authorization: Bearer $TETHER_TOKEN" http://tether.example.org:8080/api/machines
    curl -s -X POST -H "Authorization: Bearer $TETHER_TOKEN" -H "X-Tether: 1" -H "Content-Type: application/json" \
      -d '{"cmd":"uptime","timeout":30}' http://tether.example.org:8080/api/machines/<id>/exec
    curl -s -H "Authorization: Bearer $TETHER_TOKEN" http://tether.example.org:8080/api/commands/<command-id>

Linux agents run the command with `sh -c`; Windows agents with `powershell -Command`. There is no stdin and no streaming: poll.
Normal tokens cannot create tokens or change anything else: only machines list, exec, patch install and command result.

## Enroll tokens (adding machines)
A token created with "Only for adding machines" (scope `enroll`) can do exactly one thing: `POST /api/enroll-tokens` (header `X-Tether: 1`, body `{"uses":1,"label":"web-01"}`), which returns `{"token":"..."}` valid 1 hour. Install on a Linux machine: `curl -fsSL http://<tether>:8080/install.sh | sudo sh -s -- --token <that token>`. An enroll token cannot run commands, and a normal token cannot make enroll tokens. Neither works over the remote (Cloudflare) path.

## Docs tokens (writing Knowledge and Credentials entries)
A token created with Type "Only for writing Knowledge and Credentials entries" (scope `docs`) can only `POST /api/kb` (save a Knowledge entry; send `id` to edit one) and `POST /api/credentials` (save a Credentials entry). It cannot read, reveal or delete anything, run commands, or reach machines. `machine` may be the machine's name, an id, or `global`.

    curl -s -X POST -H "Authorization: Bearer $TETHER_DOCS_TOKEN" -H "X-Tether: 1" -H "Content-Type: application/json" \
      -d '{"title":"Info: WEB-01","tags":"inventory","category":"VM","machine":"web-01","body":"What it is..."}' http://<tether>:8080/api/kb
    curl -s -X POST -H "Authorization: Bearer $TETHER_DOCS_TOKEN" -H "X-Tether: 1" -H "Content-Type: application/json" \
      -d '{"machine":"web-01","name":"ssh","username":"admin-user","secret":"<where it lives, or the value>"}' http://<tether>:8080/api/credentials

## Read tokens (reading Knowledge and Credentials entries)
Type "Only for reading Knowledge and Credentials entries" (scope `read`): `GET /api/kb` and `GET /api/credentials` only. Credentials come back as names, which are set, who updated, and username, never secret values. Any write returns 403; nothing else is reachable.
