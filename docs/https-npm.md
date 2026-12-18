# HTTPS for Tether behind a reverse proxy (example: Nginx Proxy Manager)

Goal: the dashboard at `https://tether.example.org`, with Tether itself still listening on plain HTTP on the LAN (here `http://192.0.2.10:8080`; the proxy is `192.0.2.20`). Any proxy that passes `Host`, `X-Forwarded-For`, `X-Forwarded-Proto` and WebSockets works; the steps below are for Nginx Proxy Manager (NPM).

## Tether side
In Tether's `.env` (next to `docker-compose.yml`), then `docker compose up -d`:

    TETHER_TRUSTED_PROXIES=192.0.2.20
    TETHER_PUBLIC_URL=https://tether.example.org

- `TETHER_TRUSTED_PROXIES`: Tether believes the client address the proxy passes along, so the audit log and the login lockout see the real PC, not the proxy. Comma-separate to trust more than one. Without it, every visit looks like it came from the proxy, and the short `/i` install line refuses to run because it cannot tell LAN callers from outside ones.
- `TETHER_PUBLIC_URL`: install commands and new agents use this address. Leave it out if agents should keep using plain `http://192.0.2.10:8080` (then install commands follow the browser's address bar). Agents enrolled earlier keep their saved address either way; see [configuration.md](configuration.md), section 3, to move them.
- The login cookie is marked Secure automatically when the proxy says the visit was https; on plain http it is not, so LAN login keeps working.
- The agents must trust the certificate: use a real one (for example Let's Encrypt). A self-signed certificate makes the download and the agent fail.

## NPM side, step by step
1. Hosts > Proxy Hosts > **Add Proxy Host**.
2. **Details** tab:
   - Domain Names: `tether.example.org`
   - Scheme: `http`
   - Forward Hostname / IP: `192.0.2.10`
   - Forward Port: `8080`
   - Cache Assets: off. Block Common Exploits: on.
   - **Websockets Support: ON** (the live agent stream and browser need it).
3. **SSL** tab: pick or request a certificate for the name. Force SSL: on. HTTP/2: on. HSTS: leave off until it all works.
4. **Advanced** tab: leave empty (NPM already sends `X-Forwarded-For`, `X-Forwarded-Proto` and `Host`).
5. Save.

## Check it
- Open `https://tether.example.org`, sign in with password and MFA. Machines show online.
- Menu > Audit log: your new sign-in shows your PC's address, not the proxy's. If it shows the proxy, `TETHER_TRUSTED_PROXIES` is wrong.
- `http://192.0.2.10:8080` still signs in too.

## Roll back
- Disable or delete the proxy host in NPM. Tether and agents are unaffected unless agents were enrolled with the https address.
- On the Tether side, remove the two lines from `.env` and `docker compose up -d`.

## Notes
- Do not open Tether to the internet just because it has HTTPS now (no port forward to the proxy for this name). It is built for a LAN or a VPN; the only supported way in from outside is [remote-access.md](remote-access.md) (Cloudflare tunnel + Access, checked by Tether itself).
- The firewall on the Tether server must let the proxy reach the port.
- Tested: the Go tests cover trusting the forwarded address only from a listed proxy. One real NPM in front of Tether has been in use since 0.0.13.
