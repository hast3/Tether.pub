# Remote access (Cloudflare tunnel + Access)

Goal: reach the dashboard from outside at `https://tether.example.com` with **no open port**. Cloudflare Access asks for your email sign-in first, then Tether checks that sign-in again itself, then asks for your Tether password and MFA code.

From outside you can view everything and restart, power on, shut down or snapshot a VM. Everything else (commands, scripts, patches, credentials, settings, adding machines, API tokens, agent install) works only on the LAN. Agents never use the tunnel.
Names used below (replace them with yours): public name `tether.example.com`, Access team `myteam`, Tether on the LAN at `http://192.0.2.10:8080`, your email `you@example.com`.

## Before you start
1. **Cloudflare account:** 2FA on (a hardware key or an authenticator app, not SMS). Nobody else uses this login. If you make an API token, give it only the zone and the permissions it needs.
2. **Tether server data folder** (on the Tether server, in the Tether folder):

       sudo chmod 700 data
       sudo chmod 600 data/tether.db* data/secret.key

3. **Backup:** the Tether `data/` folder and `.env` are in a backup you have restored from at least once ([configuration.md](configuration.md#back-up)).
4. **Tether version** includes remote access (CHANGELOG: "Remote access").

## 1. Tunnel
Run `cloudflared` on an always-on machine on the LAN (the Tether server itself is fine), not on a PC that sleeps.

Cloudflare dashboard > Zero Trust > Networks > Tunnels > **Create a tunnel** (Cloudflared). Name it, install the connector with the command it shows. Then **Public hostname**:
- Subdomain `tether`, domain `example.com`
- Service: `HTTP`, URL `192.0.2.10:8080` (straight to Tether, not through a reverse proxy)

Cloudflare creates the DNS record for you. Do not add a port forward on the router.

## 2. Access application
Zero Trust > Access > Applications > **Add an application** > Self-hosted:
- Name: Tether. Domain: `tether.example.com`.
- Session duration: 24 hours (or shorter).
- Policy: Action **Allow**, Include **Emails** `you@example.com`. Nothing else (no "Everyone", no email domain).
- Identity: one-time PIN to email is fine; a login with its own 2FA is better.
- Save, then open the app's **Overview** and copy the **Application Audience (AUD) tag**.

Your team name is in Zero Trust > Settings > Custom Pages (`myteam.cloudflareaccess.com`).

## 3. Tether settings
In Tether's `.env`, then `docker compose up -d`:

    TETHER_REMOTE_HOST=tether.example.com
    TETHER_ACCESS_TEAM=myteam
    TETHER_ACCESS_AUD=<the AUD tag>
    TETHER_ACCESS_EMAILS=you@example.com

- Leave `TETHER_PUBLIC_URL` alone (agents must keep the LAN address).
- Do not add the cloudflared machine to `TETHER_TRUSTED_PROXIES`. Tether takes the visitor's address from Cloudflare itself.
- While any of the four is empty, every visit through Cloudflare gets "not available from outside the LAN". That is also the off switch.

## 4. Check it
From a phone on mobile data (not Wi-Fi):
1. Open `https://tether.example.com`: Cloudflare's sign-in page shows first. Sign in, then Tether's login, password and MFA code.
2. `https://tether.example.com/setup`: refused ("not available from outside the LAN").
3. A VM restart button works; Menu > Audit log shows your sign-in as `remote <your phone's address>`.
4. From a terminal outside the LAN: `curl -sI https://tether.example.com/api/me` answers with a redirect to `myteam.cloudflareaccess.com`, never with Tether.

On the LAN, `http://192.0.2.10:8080` works as before, including Download agent.

## Roll back
Fastest first:
1. Zero Trust > Tunnels > your tunnel > Public hostname: delete `tether.example.com` (or stop the cloudflared service). Nothing from outside reaches Tether.
2. Clear the four `TETHER_REMOTE_*`/`TETHER_ACCESS_*` lines and `docker compose up -d`. Tether refuses anything that still comes through Cloudflare.
3. Delete the Access app and the DNS record if you are done for good.

The LAN dashboard and agents are not affected by any of these.

## Break-glass
- **Tunnel or cloudflared down:** no remote access. Nothing else breaks; fix it from home.
- **Tether server or its host down:** the tunnel cannot help (it goes to the same place). There is no second way in yet; a VPN such as Tailscale on another always-on machine is the planned backup (not built).
- **You lose your MFA phone:** remote access is gone with it, and so is the LAN login; see [first-sign-in.md](install/first-sign-in.md), Troubleshooting (resetting the password keeps MFA).
- **You suspect someone else got in:** step 1 of Roll back, then on the LAN reset the admin password (`docker compose exec tether /app/tether-server --data /data --reset-admin-password`), which also ends every session of that user. Check Menu > Audit log for `remote` lines and change your Cloudflare password.
