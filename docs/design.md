# Tether design

A simple, robust homelab RMM: one web page showing every VM, with a small agent on each.

## Shape
- **Server**: one Go binary. Web UI embedded (plain HTML/CSS/JS, no build step). SQLite storage (pure Go, no CGo).
- **Agent**: one small Go binary for Linux and Windows. Connects **outbound** to the server over WebSocket (wss when the server has TLS), so VMs open no inbound ports.
- Layout: `cmd/server`, `cmd/agent`, `internal/server`, `internal/proto` (shared messages).

## Security
- Passwords: argon2id. MFA: TOTP (done); passkeys/WebAuthn (next). MFA is mandatory: first login forces TOTP setup.
- Login limits: 5 failures per IP or per username locks that key for 15 min. Unknown users cost the same time as real ones.
- Sessions: random token, only its hash stored; HttpOnly, SameSite=Strict, Secure under TLS; 30 min idle, 8 h absolute.
- CSRF: every POST needs a custom `X-Tether` header (plus SameSite=Strict).
- Audit log: logins (ok/fail/locked), enrolments, revokes, and later every command.
- Agent enrolment: one-time token (1 h, single use) is swapped for the agent's own random key. Only the key's hash is stored. Revoking a machine drops its connection and key.
- TLS: server can take `--tls-cert/--tls-key`, or sit behind a reverse proxy.
- No secrets in the repo. First-run admin password is random and printed to the log once.

## API access for automation (next)
Scoped API key (per-key allowed actions, hashed in DB). Risky actions (command, user changes, reboot, shutdown) can be set to "needs an admin's confirmation": the request waits as pending until approved in the web UI.

## Agent v1 scope
Done in skeleton: enrol, live CPU/RAM/disk, reconnect with backoff.
Next: run commands, user accounts (list/add/remove/reset password), services (list/control), reboot/shutdown, one-line install (Linux systemd unit, Windows service).

## Wire protocol
JSON frames over WebSocket (`internal/proto`). Agent sends `hello` then `stats` every 5 s. Server-to-agent command frames (with request id and reply frames) will be added for the actions above.
