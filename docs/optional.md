# Optional add-ons: Telegram, Veeam, RustDesk, Homepage

Tether runs fine without any of these. Turn on only what you use.

## Notification channels
Alerts go to the channels you add in Menu, Settings, **Notification channels**. Add as many as you like and press **Test** on each.
- **Telegram**: chat id plus the bot token from `@BotFather` (message your bot once, then open `https://api.telegram.org/bot<token>/getUpdates` for the chat id).
- **ntfy**: server address, topic, optional access token.
- **Discord, Slack, Microsoft Teams**: the webhook address.
- **Email**: SMTP server, port, connection (starttls, ssl or none), optional user and password, from and to.
- **Webhook**: any address; gets a POST of `{"source":"tether","text":"...","time":...}`. Use it for SMS, Signal, Pushover and similar bridges.

Tokens, passwords and webhook addresses are stored encrypted and never shown again. **Which alerts go where** picks the channels per alert type (machine offline, disk space, service down, certificate expiry, everything else). A message goes out once when a problem starts and once when it is fixed.

**Watched services and certificates** (same page): a host and port that should answer (five failed checks in a row alert), or a TLS certificate that should not expire within N days (default 14 and 3). Tether checks from the server, so any reachable host works.

An existing single Telegram setup (Settings or the `TETHER_TELEGRAM_*` values in `.env`) is copied once into a channel named "Telegram" on upgrade.

## Veeam backup status
If you run Veeam Backup & Replication (Community edition is fine), put a Tether agent on the Veeam server (its machine name must contain `veeam`). Tether then reads job results through that agent, read-only, and each machine's card and Backups tab show its newest restore point. Details: [veeam.md](veeam.md).

Machines Veeam does not back up (a physical PC, a test VM): open the machine, Backups tab, tick **Exclude from backups**. No backup dot and no backup alerts for it after that.

No Veeam? Nothing to do: the backup lines stay hidden. You can still give a machine a **backup folder** on its Backups tab and get an alert when the newest file there is too old.

## RustDesk
Tether does not carry remote-desktop traffic. If you run your own RustDesk server, a machine card gets a **Remote** button that opens the RustDesk app on your PC (`rustdesk://`) and shows the RustDesk ID.

Optional auto-install on new Linux machines, in `.env`:

    TETHER_RUSTDESK_SERVER=192.0.2.30       # your hbbs/hbbr host
    TETHER_RUSTDESK_KEY=<public key>        # id_ed25519.pub beside hbbs (public, not a secret)
    TETHER_RUSTDESK_PASSWORD=<permanent password>   # optional

Both server and key must be set or the feature is off. `TETHER_RUSTDESK_WINDOWS` and `TETHER_RUSTDESK_TAKEOVER` extend it to listed Windows machines and to existing RustDesk installs ([configuration.md](configuration.md)). The password travels to the agent over the agent connection: use it on a LAN or behind HTTPS. The auto-install was proven in a container only, not on a fresh VM with a desktop.

## Homepage tile
For [Homepage](https://gethomepage.dev) or any dashboard that can read JSON: set a long random `TETHER_API_KEY` in `.env`, then `GET /api/status` with `Authorization: Bearer <key>` returns counts only:

    {"machines":12,"online":11,"offline":1,"attention":0,"outOfDate":0,"alerts":1}

Homepage `services.yaml`:

    - Tether:
        icon: mdi-lan
        href: http://192.0.2.10:8080/
        widget:
          type: customapi
          url: http://192.0.2.10:8080/api/status
          headers:
            Authorization: Bearer {{HOMEPAGE_VAR_TETHER_KEY}}
          mappings:
            - field: online
              label: Online
            - field: offline
              label: Offline
            - field: alerts
              label: Alerts

Keep the key in Homepage's environment (`HOMEPAGE_VAR_TETHER_KEY`), not in the YAML. Empty `TETHER_API_KEY` = the page answers 401.
