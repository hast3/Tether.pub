# Release notes

## 0.2.29
- The "Nginx" tag on a link now shows only when NPM says the link is behind it, not for every lock.

## 0.2.28
- Lock icons no longer need Nginx Proxy Manager: the server reads the TLS certificate of every https link and online endpoint itself. Green valid, amber under 30 days, red expired, days left on hover; unreadable or non-https gets no lock.

## 0.2.27
- Links: every enabled Nginx Proxy Manager host is now a link (11 added: ESXi, Home Assistant x2, Synology NAS, UniFi, Vaultwarden, Uptime Kuma, Homepage, Tether, API, Remote), grouped, each tagged nginx. Added to the live data, no code change.

## 0.2.26
- Endpoints cards: the Remote control button is now a compact outline button (orange border and text, no fill) on its own row, instead of a full-width solid one.

## 0.2.25
- Endpoints cards: Remote control is now its own full-width labelled button under the status line (44 px on a phone), instead of a small icon floating in the header row. The Open button stays at the right with the other small icons.
- The Nginx Proxy Manager link now opens by its hostname.

## 0.2.24
- Links page redone to match the Endpoints cards: each tile shows the product icon (NPM, Synology, ESXi, Proxmox, Veeam, Home Assistant and about 30 more, stored in the app, never fetched), the name as the main line, the address under it, and an icon-only Open button. The letter is only the fallback, and Edit has an Icon choice per link. New links are placed at the end of their group.
- Arrange button: drag tiles to any place and between groups, or use the arrow buttons (phone). The layout is saved on the server, so every device shows the same, and Reset layout puts it back. The Nginx lock stays on the tiles.

## 0.2.23
- The animated page-heading icons are back on every page. They stopped in 0.2.13 when the headings changed from a plain label to a title, which the animation no longer found. New animated icon for Links: two chain links slide together and snap shut.

## 0.2.22
- Endpoints cards: "Open", drive "Hide" and the "Edit" / "+ group" chips are now 32 px (bigger than the power row), always visible and lined up on the card edges.
- Nginx lock: a link, or an Endpoints card, whose host is behind Nginx Proxy Manager shows a lock (green = valid certificate, amber under 14 days, red = expired or none), and link cards get an "Nginx" tag. Needs NPM connected on the Links page; until then a note says so.

## 0.2.21
- Endpoints cards, second pass: cards are at least 340 px wide (about 3 across on desktop, 1 on a phone). "Open" is an icon only (tooltip says Open). Drive "Hide" is a small icon. The "+ roles", "+ group" and "Edit" chips are small and appear when you hover or focus the card (faint on touch screens). Nothing removed.

## 0.2.20
- Endpoints cards: the machine name is now the biggest line (wraps to two lines before it is cut), with the status icons, "Open", and drive "Hide" smaller and quieter below or beside it. Cards are at least 300 px wide so the grid reflows on a phone. Nothing removed.

## 0.2.19
- Sign-in page: the Tether mark with a light tracing an endless loop (still when the device asks for reduced motion). "Forgot password / lost your phone?" opens the exact server commands for Docker and no Docker. Two-step set-up now gives 8 one-time recovery codes (shown once, copy or download, stored hashed); type one where the 6-digit number goes, once each. Settings > Recovery codes shows how many are left and makes a new set. New `tether-server --reset-admin-mfa` clears the admin two-step sign-in (password kept). No reset from the web page, on purpose.

## 0.2.18
- Links page: addresses, management interfaces and web UIs in collapsible groups, with search, tags, copy address, Open, and a secret scan (addresses only, never passwords). Admins edit, the viewer login reads. Read-only Nginx Proxy Manager connection (sealed login; test button; every 30 minutes): proxy hosts with certificate days, certificates without a host, and certificate and "NPM cannot be read" alerts. Tether sends only the login and two list reads to NPM.

## 0.2.17
- Customize the Endpoints cards: "Customize cards" in the page header picks which parts every card shows (VM controls, groups and roles, backup folders, Veeam, updates, CPU, memory, drives) and their order, with up/down buttons or drag, and Reset to default. The "⋯" on a card gives that one machine its own layout, with "Use global layout" to clear it. Saved on the server, so phone and desktop match. Hide a drive stays in the Drives part: per drive, remembered per machine.

## 0.2.16
- Groups are part of the Endpoints page: a chip bar under the heading (All, each group with its count, + New group). Click a chip to filter; "..." on a chip renames, recolours or deletes it (machines are never touched). Add machines from a card ("+ group"), with Select machines > Add to group, or by dragging a card onto a chip. The big Groups panel with its checkbox grid is gone; editors are one small popover that closes on Escape. Scripts and automations still target groups as before. Fixed the Oldest backup tile showing a junk value for a Veeam machine with no jobs.

## 0.2.15
- Backups page reads Proxmox backups (read-only API token, nothing written): newest backup per VM and container from the backup storages (a Proxmox Backup Server added as a storage is included), last backup run from task history, 7-day dots, Needs a look box, and a plain "cannot tell" warning when the token cannot see backup runs. Four status icons (OK, stale, failed, none) on the status pills. Other free backup sources are assessed in docs/backup-sources.md.

## 0.2.14
- New Backups page: Veeam status per machine (Needs a look first, status dots, repositories) and Proxmox backups card, with setup steps for each source shown on the page. Proxmox backup reading is not built yet and says so.

## 0.2.13
- Knowledge, Updates, Scripts and Alerts now match Hosts and Network: icon on each heading, header tiles, a "Needs a look" box (stale notes, security updates, empty scripts, firing alerts), status dots, a fixed order (notes by category, machines and scripts by name, alerts oldest first) and phone-sized buttons. The nine new icons are in use: Back, Open, Commands and Alerts tabs, Automations heading, schedule clock, New VM / App info.

## 0.2.12
- Hosts page redesigned like Storage and Network: one card per connection with its own icon per type (ESXi, Proxmox, Hyper-V, SNMP) and a status dot, a Needs a look box, tiles for hosts, VMs and CPU, and a tile per host with CPU and RAM bars. Refresh stays; VM actions on/off and Remove moved into a ... menu. It refreshes itself every 30 s without redrawing (bars slide, changed numbers flash once), the age ticks, and the card order stays put. VM list rows are cards on a phone.

## 0.2.11
- Click a column heading to sort a table (Updates: Machine, Waiting, Security, Checked; Hypervisor VM lists). Click again to reverse; an arrow marks the active heading. The order is kept through refreshes and ticked boxes stay ticked. On a phone a "Sort:" row of buttons does the same. Default order is unchanged until you click.

## 0.2.10
- Network (UniFi): the page now matches the Synology page. A "Needs a look" box on top (device offline or warning, internet down, firmware waiting), a header with tiles (devices, internet, clients, firmware, PoE power), then sections in a fixed order: Internet, Gateways, Switches, Access points, other devices. Devices sit by name inside each section, so a refresh never reshuffles them. New icons for network, gateway, switch, access point, internet and clients; the Overview card for a network source uses the network icon instead of the server one. Full width on desktop, one column on a phone.

## 0.2.9
- Automations editor: copy, cut, paste and duplicate now include triggers. A flow can hold several triggers (for example a Schedule and a Manual button), so pasting no longer skips them.

## 0.2.8
- Overview: card icons no longer blink while the page loads its hosts or refreshes (the icon is kept instead of redrawn).
- Automations: the Telegram step is now "Notify" and can send to one channel, several, or all channels.

## 0.2.7
- Automations editor tidied: the step list on the left is grouped (Triggers, Actions, Logic) with collapsible sections and a search box, every step, button and step header has an icon, and the toolbar is spaced out in groups (Undo/Redo, clipboard, step actions). Nothing about how it works changed.

## 0.2.6
- Automations editor: choose several steps (drag a box on empty canvas, Shift-click, Ctrl+A), then move them together, nudge with the arrow keys, delete, copy, cut, paste and duplicate (Ctrl+C/X/V/D or the buttons). Paste works in another flow too and keeps the wires between the copied steps. Redo (Ctrl+Y). A step can be switched off (skipped, its wire passes straight through), and "Delete, keep wire" removes a step and joins the gap. Flow list: Duplicate.

## 0.2.5
- Automations: new steps for services (Windows service, systemd unit, Docker container: stopped, started, failed or flapping triggers; start, stop, restart, startup type), machine power (reboot, shut down, wake-on-LAN, came-online and booted triggers, restart-pending), updates (check, install, Docker image pull) and an If-machine condition. Reboot, shut down and disable ask you to confirm when you save.

## 0.2.4
- Automations editor: Test now tests what is on the canvas, with no need to Save first (Run now still saves first). The "Turned on" label sits next to its checkbox. A wire to a step that sits left of (or under) its source now goes out, runs level between the rows and comes in from the left, instead of looping.

## 0.2.3
- Automations is now a flow canvas: drag steps from the palette (Schedule, Manual button, Run script, Telegram, Wait, If), wire them, then Save. Pan by dragging the background, zoom with the wheel, jump with the minimap, Undo with Ctrl+Z. Test shows what each step would do without running scripts; Run now runs it for real. Every step's result is shown on the canvas and kept in the run history (last 50).
- Your existing automations moved over as two-step flows (Schedule, then Run script) with the same times, machines and alerts. The old tables are kept untouched.
- Scripts still run through the same safety checks (never-run list, rate limit, audit). A flow that starts itself more than 5 times an hour turns itself off and alerts.

## 0.2.2
- Alerts tab: a stray "null" line at the top is gone. Each firing alert has a Dismiss button; dismissed ones move to a "Dismissed" list with Bring back, and stay hidden until the problem clears and comes back. Dismissed alerts also leave the Overview alert count.
- Fixed an alert that stayed "firing" forever after alerts (or the offline rule) were switched off for that machine while it was firing. It now clears on the next check.

## 0.2.1
- Storage: drives now show in bay order (1, 2, 3, 4). The Synology page is laid out in sections: alerts at the top, a header with model, DSM, uptime and load, a row of drive bays with health and temperature, volume bars, shared folders, and packages and containers with running or stopped badges. New icons for drives, shared folders, packages and the UPS.

## 0.2.0
- Storage: the Synology card is rebuilt to match the other tabs and shows much more: shared folders, packages and containers (running or stopped), load, memory, network, temperature, DSM update waiting, UPS. New alerts for a stopped package or container, a DSM update and a UPS on battery. Each poll now uses its own DSM session name, which fixes the occasional "may not read storage" when two polls overlapped.

## 0.1.0
- First numbered release. Versioning from here: the last number counts up to 99 before the middle number moves (0.2.99 is the last 0.2 release, then 0.3.0); a new feature does not bump the middle number. Agents on 0.0.x update to it as usual (the version check compares each number, not the text). No other change.

## 0.0.102
- Credentials: each saved entry shows its username, a Show button that fetches the password on demand (press again to hide) and a Replace button. The list itself never carries a password; each Show is recorded in the audit log by name. Admin only, LAN only.

## 0.0.101
- About: the Update now button is lit only when a newer version is published. It says "Up to date (vX)" or "Update available: vY", or "Can't check right now" with the button off. The updater checks about every 30 seconds and the page re-reads every minute.

## 0.0.100
- New About page (menu): shows the version and, on the Docker install, an Update now button that makes the updater check and apply an update straight away (it shows checking, up to date or updating, then reloads). Without the Docker updater it says manual update only. The 6-hour check is unchanged.

## 0.0.99
- Each page heading has a small animated picture beside it that plays once when you open the page (spotlight, desktop and server, drives, bell and so on). It follows the theme colours and stays still if the device asks for reduced motion.
- Layout: Storage, Hosts, Network, Updates, Knowledge, Alerts, Automations, Scripts and the Audit log now use the full page width like the Overview; their add-forms stay 640px wide. Settings, Credentials, API tokens and Change password stay narrow.
- Storage: TrueNAS (CORE and SCALE) over its API with an API key: pools, datasets, disks, temperatures and alerts. Untested on a real TrueNAS (see docs/storage.md for what to send back if it fails).
- Notifications: Microsoft Teams now sends an Adaptive Card (the Workflows webhook that replaced the retired Teams connector rejects a plain text message); Discord messages are cut at its 2000-character limit; email subjects with non-English characters are encoded properly; a failed send now shows the start of the service's answer (for example "chat not found"). New docs/alert-test-checklist.md for testing each channel.

## 0.0.98
- Notifications made self-explaining: Settings now starts with the notification channels (the alert limits moved below). With no channel it explains what a channel is and offers "Add your first channel"; each type shows where to find its details (Telegram bot token and chat id, ntfy topic, Discord/Slack/Teams webhook, SMTP fields) right in the form. Test says Passed or Failed with the reason and what to do next. Each alert type has a one-line explanation, and every alert starts ticked for every channel. Adding a watched service or certificate has its own form with examples. The Alerts page says "Nobody is being told yet" with a Set up notifications button until a channel exists. First-sign-in guide gets a "get alerts on your phone" part.

## 0.0.97
- Notifications: Settings has a Notification channels list (Telegram, ntfy, Discord, Slack, Microsoft Teams, email, any webhook), each with a Test button; secrets are stored encrypted and never shown back. "Which alerts go where" picks channels per alert type. New alerts: service down (a host and port that stops answering, after two failed checks) and certificate expiry (default 14 and 3 days). Still one message per change and one on recovery. The existing Telegram setup is copied into the first channel on upgrade and keeps working. Not included: watching a service or process by name (use a port), SMS and other chat apps (use the webhook).

## Unreleased
- Layout: Storage, Hosts, Network, Updates, Knowledge, Alerts, Automations, Scripts and the Audit log now use the full page width like the Overview; their add-forms stay 640px wide. Settings, Credentials, API tokens and Change password stay narrow.
- Automatic updates (off by default, nothing runs until you save a window): Updates, Settings picks machines or groups, a weekday, time and length, "install security updates" and "restart if needed". A band at the top of Updates shows Tonight, Restart tonight (02:00, with Cancel) and the Last run per machine. A restart happens only if the fresh check still says restart, the install worked, and nobody is logged in (a 15 minute warning first; skipped unless "even if someone is logged in" is ticked). Offline machines are retried once halfway, then logged as missed; nothing starts after the window ends; one machine at a time; Home Assistant and blocked machines are never touched; failures alert. Agent 0.0.96 reports who is logged in (older agents: restart skipped).
- Updates tab (top bar): every machine's waiting and security updates, restart-needed and last check in one table with filters; tick machines, then Preview (from the last check), Install security or Install all (confirm lists the packages), and a separate Restart now. Blocked machines are greyed with the reason. Settings now sets weekly automatic update windows, see the next line.
- Server self-update (Docker): a new `updater` service in docker-compose.yml checks the repo every 6 hours (`UPDATE_HOURS` in `.env`), builds the new version first, backs up `data` and `.env`, swaps, and rolls back if the new server does not start. One-time step: `git pull` then `docker compose up -d`. No cron line. See docs/install/upgrade-server.md.
- Knowledge: every note has one category (VM, App, Network, Backup, Credentials, How-to, or one you type), shown on the note, with a category filter next to search. Existing notes become How-to. New "New VM / App info" button starts a note with the standard questions. Fixed a stray "null" shown under an empty list.
- Network: each connection has an "Allow actions" switch, off by default. While off, Tether only reads. No actions exist yet; OPNsense's switch is locked off (untested).
- Remote access groundwork (docs/remote-access.md): requests that come through a Cloudflare tunnel must carry a valid Cloudflare Access token for a listed email (TETHER_ACCESS_TEAM, TETHER_ACCESS_AUD, TETHER_ACCESS_EMAILS, TETHER_REMOTE_HOST); with those unset every tunnel request is refused. From outside, agents, installers, /setup, enrol tokens, API tokens, the status key, commands, scripts, automations, patch installs, credentials and settings are refused; pages, sign-in and VM power or a new snapshot work. The audit log marks outside visits "remote". API answers are no longer cached. Nothing changes on the LAN.

## 0.0.95
- Network: new Network page and Overview node for a UniFi controller (Network 9.0 or newer) or an OPNsense firewall. Read-only. Shows devices online/offline, firmware waiting, internet status, clients and PoE. Alerts for not reachable, a device offline, internet down, PoE nearly full. The key is saved encrypted. Setup: docs/network.md. OPNsense not yet tried on a real firewall.

## 0.0.94
- Storage: a Linux host with the Tether agent can now show on the Storage page. Add a storage connection, choose "Linux host (Tether agent)" and pick the machine; no login is needed. It shows ZFS and md RAID pools, filesystems, and disk health and temperature when `smartctl` is installed. Same alerts as a NAS. Read-only. `tether-agent --storage-report` prints what a host would send. The agent must update to 0.0.94 first. Setup: docs/storage.md.

## 0.0.93
- The always-refused machines and the player-gated VMs are now settings: `TETHER_ALWAYS_BLOCK` (default: Home Assistant names) and `TETHER_PLAYER_GATE` (default: none). Before this, one fixed name was also always blocked and gated; if you relied on it, add it to both settings in `.env` before restarting. An invalid pattern stops the server with a message.

## 0.0.92
- Storage: connect a Synology NAS (read-only, DSM API) on the new Storage page, with a Refresh button. It shows pools, volumes and disks. The Overview gets a card per NAS, a Storage tile and a Storage meter. Alerts for a pool or volume not healthy, a volume nearly full, a bad disk, or the NAS unreachable, every 5 minutes. Setup steps: docs/storage.md. Not yet tried on a real NAS.

## 0.0.91
- Each machine now has a type: laptop, tablet, desktop, VM or server. The agent works it out itself (Windows, Linux and Mac) and reports it at check-in, so existing machines get a type when their agent updates. A type icon shows on the Machines and Overview cards, the pop-out and the machine page, and Machines can be filtered by type. On a machine's page or pop-out you can pick a type yourself (or Automatic); that choice is saved per machine and kept through agent updates. If the type cannot be told, a plain generic icon is shown. For a laptop or tablet, Tether suggests the "often off" alert preset in one line; it is never turned on for you.

## 0.0.90
- Alerts are now set per machine. On a machine's Alerts tab (and in its Overview pop-out) each of the four rules has its own switch, and the offline minutes, disk percent and out-of-date days can be changed for that machine. "This machine is often off (laptop)" turns the offline alert off and shows the machine as grey "Off (as usual)" on the Overview instead of a problem. Machines you do not touch keep the standard limits.

## 0.0.89
- Overview opens with a summary band built from what Tether already knows: health, machines online, hosts and VMs, updates waiting, backups (ok, stale or failed, oldest good run), capacity meters, a "Needs attention" list (click one to open it and centre it) and an Unplaced tray for new machines. It updates itself every 30 seconds. Cards now have a status colour band and CPU, memory and disk bars, an updates badge and a backup dot. New cards no longer land on top of saved ones.

## 0.0.88
- Overview shows each machine, VM and host IP address on the card and in the pop-out (with a Copy button), when Tether knows it. Machines use their inventory IP, ESXi and Hyper-V VMs their guest IP, hosts the address they were added with. Nothing shown when unknown.

## 0.0.87
- Overview: coloured, named zones behind the cards (Edit > Add zone; rename, recolour, delete, drag, resize), cards snap to a grid (hold Alt for free placement), zoom with the - and + buttons, Ctrl+wheel or a two-finger pinch, and a Fit all button. Zones are saved with the layout.

## 0.0.86
- Overview pop-out is fuller: machines show what they run on, waiting updates and backup result, with buttons to the Updates and Backups tabs; VMs and hosts show CPU and memory in use. On a phone the bottom panel has a grip: tap to make it taller, swipe down to close.

## 0.0.85
- Overview: lines between a VM (or a machine that is a VM) and the host it runs on. A line is dashed red when either end has a problem; hover it for its label; clicking a card highlights its lines and dims the rest; the pop-out lists what a card is linked to.

## 0.0.84
- Overview is now a free canvas: your machines, hosts and VMs as cards. Press Edit, drag them where you want, press Done; the layout is saved on the server (the same on every device). Click a card for its facts and buttons (side panel on a PC, bottom panel on a phone). The old rack-file import page is gone from the menu.

## 0.0.83 (first release for other sites)
- New setting `TETHER_PUBLIC_URL`: the one address agents, install lines, the /setup page, the Windows installer and Add machine use. Empty = the address you opened Tether on (as before). Set it when Tether sits behind a proxy or a DNS name.
- Raspberry Pi and other 64-bit ARM Linux: the install line now picks the ARM agent by itself, and ARM agents update themselves like the rest. 32-bit ARM and non-systemd Linux (Alpine) get a clear "not supported yet" message before anything is installed.
- Proxmox: VMs and containers now match machine cards by name, like ESXi (the card shows "Proxmox VM" and its power state; no VM actions on Proxmox yet). A Proxmox token that can see nothing now says why (Privilege Separation) instead of showing an empty list.
- VM-name prefix matching is now the setting `TETHER_VM_NAME_PREFIX` (e.g. `lab-`); empty = exact names only.
- Removed site-specific defaults: built-in role names for one network, a fixed address in the LAN-only message and in the installer folder scripts. The NAS copy in tools/deploy.sh is now optional (`TETHER_NAS_DIR`).
- Docs: new Proxmox quickstart, "using the dashboard" page, optional add-ons page (Telegram, Veeam, RustDesk, Homepage), every .env setting listed, HTTPS-behind-a-proxy guide with example addresses. An agent's server address can now be changed by editing `"server"` in `tether-agent.json` and restarting it. The first site's own notes moved to `docs/site/`.
- MIT licence added.

## 0.0.82
- A machine now gets its VM controls (and backup status) when its name is the ESXi/Veeam VM name with a name prefix added or removed, as long as that is the only match.

## 0.0.81
- Hypervisors page: every ESXi VM row now has the Power, Restart, CPU, Memory and Disk icons, whether or not the VM has an agent. If VM actions are OFF for that hypervisor, clicking an icon offers to turn them on. New: change a VM's CPU count (needs the VM name typed; a running VM is shut down and started again). The VM panel shows the CPU count.

## 0.0.80
- The short Linux install line now works through the web address: `curl -fsS https://tether.example.org/i | sudo sh`. Tether checks the real caller address passed on by the trusted proxy, so only LAN machines get it; outside callers still get the "LAN only" message.

## 0.0.79
- Group colours: pick one of 8 colours per group (Groups panel, or when adding a group). The group heading gets a colour dot and each of its machine cards a matching outline. Ungrouped machines keep the plain outline; online/offline still shows by the status icon.

## 0.0.78
- Offline and back-online messages now go to Telegram without a sign-in step: TETHER_TELEGRAM_TOKEN and TETHER_TELEGRAM_CHAT in the server .env are used when Settings has no Telegram target. (Alerts, the 5-minute offline wait and the per-machine mute already existed.)

## 0.0.77
- Machines page is laid out by group: a heading per group with its machines in a grid under it, then an Ungrouped section. Empty groups are hidden. The group filter, Groups panel and tags stay.

## 0.0.76
- Short install line, refused from the public address: now prints how to fix it (use http://<server-ip>:8080/i) instead of a bare HTTP 403 that curl -f hides.

## 0.0.74
- Short install line for typing by hand, LAN only: curl -s http://<server-ip>:8080/i | sudo sh (Linux) or irm http://<server-ip>:8080/i.ps1 | iex (Windows). The server makes a single-use token valid 10 minutes for each request; nothing to type or see. Refused from the public address (through the proxy). The shared installer key is no longer served by /i.

## 0.0.72
- Groups: name a set of machines (Machines page, Groups button), tick members there or on a machine page, filter Machines by group. A group can be a target for Run on several machines and for Automations; it is looked up when the run happens. Deleting a group never touches machines.
- Fixed: the machine tick boxes on Scripts, Run on several machines were always greyed out.

## 0.0.71
- Machine cards no longer show "Updates ignored" or "Blocked, patch by hand"; that detail is only in the Patching tab. Real pending-update warnings still show.

## 0.0.70
- A renamed computer shows its new name within a minute (agents report their name; the server updates the card). No reinstall.
- Long machine names are cut with ... and show in full on hover, so the card and machine page icons stay inside.

## 0.0.69
- The Copy button on /setup works behind the site security policy.

## 0.0.68
- The /setup page now also has a Linux install command with a Copy button (uses the shared key, needs sudo or root).

## 0.0.67
- An agent no longer updates itself while a command is running. The restart killed the command: an "Install all updates" on nginx was cut off half way, so the machine kept showing its updates as waiting.

## 0.0.66
- Machines page: the type-the-VM-name box in the power/reboot dialog no longer loses focus every 3 seconds.

## 0.0.65
- RustDesk install on Linux no longer leaves the user's `~/.config` owned by root. That broke the XFCE desktop on the VM ("Unable to load a failsafe session") after a reboot.

## 0.0.64
- Agents now look for a new version every 5 minutes (was: only on connect and every 6 hours, with a 10-minute limit that skipped the check when a deploy followed a reconnect). Fixes agents staying one or two versions behind after a deploy.

## 0.0.63
- Machine cards: the big "agent out of date" tag is replaced by a small agent icon beside the status mark. Green = up to date, orange = update pending (agents update themselves). Hover for "Agent 0.0.8, up to date".

## 0.0.62
- Machines page uses the full window width with tighter cards, so more machines fit on screen (4 or more across on a wide monitor, one column on a phone).

## 0.0.61
- Read-only "viewer" login: can open every page (Machines, Hypervisors, Backups) but the server refuses every change, command, patch, power action, settings save, and any page showing credentials, tokens or command output. Create or reset it with `tether-server --setup-viewer` (prints a password and an MFA secret).

## 0.0.60
- Backup dots: each machine's colour now comes from its own task in the Veeam run, not the whole job's result, so one machine failing or warning no longer turns every machine in that job red or amber. A failure that was retried successfully (a newer restore point exists) no longer counts. The front-card dot now uses the same level as the Backups tab (stale backups show amber or red instead of green).

## 0.0.58
- RustDesk: a new machine that already has RustDesk gets the default password set automatically within its first 24 hours (no need to list it first). Machines without RustDesk skip cleanly. Older machines are still opt-in.

## 0.0.57
- Machines: the Veeam row on the front card is now one small dot (blue pulse while a job runs, green passed, amber warning, red failed). Hover it for the status, percent and queue detail; click opens the Backups tab. The 7-day dots, status line and the backup repository lines moved into the Backups tab. Cards are shorter.
- Backups tab: new "Exclude from backups" box for each machine (for physical machines Veeam does not cover). Remembered per machine. While on, the card shows no backup dot or folder pills, the tab shows nothing else about backups, and no backup alerts fire. Untick to switch back on.

## 0.0.56
- Backups: the Veeam dots now follow a job that is still running. Today's dot is blue and pulses while that machine is backing up ("Backing up 54%"), a blue ring while it waits in the queue, and green/amber/red the moment its task finishes ("Succeeded 11:01"). The card also says "backing up 54%" or "waiting in queue".
- Tether reads Veeam every minute while a job is running and every 15 minutes otherwise (one read at a time). Each card and the Backups tab show "Veeam updated hh:mm".

## 0.0.55
- VM action buttons restyled to match Tether: same colors, border, hover and focus as the other small buttons, in every theme. Still icon-only, 28px, one row, with tooltips and the disabled state. The earlier metal and gold look is gone.

## 0.0.54
- Machines: new Virtual / Physical filter next to the OS filter. Virtual = the name matches an ESXi VM, or the agent reports a VM platform (VMware, Hyper-V, KVM...). Everything else is physical. Virtual cards show "VM" after the OS. Laptops and tablets need no special handling: the agent has no battery, RAID or fixed-disk assumptions.
## 0.0.53
- VM action buttons are now small icon-only buttons (28px) in one row that never wraps, under the OS line on Machines cards and under the name on the machine page. Hover or long-press shows what each does.
## 0.0.52
- Hypervisors page: "VM actions: OFF/ON" switch per ESXi connection. Turning it on reuses the connection's own login (no retyping); Cancel lets you enter a separate login.
- Machines cards: the VM action row (Power, Restart, Memory, Drive) now sits right under the machine name. A machine that matches an ESXi VM by name always shows it; if VM actions are off it shows "Enable VM actions on the Hypervisor" instead of nothing.

## 0.0.50
- The Veeam machine's card shows where Veeam keeps its backups (repository name, host, path, free and total space), read from Veeam, instead of guessing an E: drive.
## 0.0.49
- Veeam status now comes from Veeam PowerShell run on the Veeam machine through its agent (every 15 minutes, read-only), not the REST API, which Community edition does not start. No Veeam login or credential is needed any more.
## 0.0.48
- Inventory tab shows the live disk sizes (a grown disk showed its old size for up to 6 hours). Windows agent: a FAT32 drive is no longer hidden, and one unreadable drive letter no longer hides all the others.
## 0.0.47
- Machine cards show a Datto-style 7-day backup history from Veeam: seven small circles, oldest left, today right. Green = a backup ran OK that day, red = a job run failed, amber = Veeam reported a warning, grey = no backup that day or not in a backup job. Hover shows the date and result. Replaces the long Veeam text line; the Backups tab shows the dots too. Field names of the Veeam sessions answer are unverified until Veeam answers.
## 0.0.46
- A Credentials button on a machine's page opens the Credentials form already set to that machine (add or replace a login there; the guest login for a later Deploy agent uses the same form).
- Veeam: the saved login may be named `veeam-readonly` or a close variant. New setting `veeam_host`: the address Tether uses for the Veeam server when its machine name does not resolve inside the container. Tether logs one line when the Veeam answer changes.

## 0.0.45
- VM panel: Memory and Drive are now real change buttons. Memory shows the current RAM, has +1 GB / +4 GB shortcuts, and the confirm shows before -> after (lowering gets an extra WARNING; without hot-add a shut down and power on is done for you, said plainly). New: "Add a new disk (GB)" creates a new virtual disk on the first disk's datastore. Grow disk's confirm also shows before -> after. The guest still has to extend the partition or initialise the new disk.

## 0.0.44
- ESXi VM controls on the Machines cards. A card whose name matches a VM on an ESXi connection with a saved `tether-ops` login gets a row `VM on, 8.0 GB` with Power, Restart, Memory and Drive buttons; they open the same confirmed actions panel (type the name, then confirm) under the card. Other cards show nothing. Plan in docs/vm-controls-on-cards.md.

## 0.0.43
- The Windows RustDesk install no longer hangs: the final `--password` step is stopped after 30 s and the install carries on. When RustDesk is up the agent sends its hello again, so the ID shows in Tether straight away instead of at the next retry.

## 0.0.42
- Veeam backup status. Tether reads the Veeam Backup & Replication REST API (port 9419, every 5 minutes, read-only: it never starts or changes a job) with a credential called `veeam-readonly` saved on the Veeam machine. Each machine's Backups tab and its Machines card show `Veeam: <job> OK, newest 3 h ago` in green, amber or red, or `not in any Veeam job`. Red (and an alert) when the last run failed or the newest restore point is older than the backup limit; a separate alert when Veeam itself cannot be asked. Setup steps in docs/veeam.md.

## 0.0.41
- VM actions on ESXi through a separate, optional login called `tether-ops` (Hypervisors page, "VM actions login"). Each VM row gets **Actions**: Restart (guest restart, hard reset if the guest does not answer), Power on, Shut down, Snapshots (create, list, delete), Memory change (shuts down, changes and powers on in one step unless hot-add is on), Disk grow (larger only, refused while a snapshot exists). Each action needs the VM's name typed. Every action and refusal is in the audit log. Without the login Tether stays read-only.
- Game server VMs (now chosen with TETHER_PLAYER_GATE): restart, shut down, memory and disk grow are refused while the agent on that machine reports player connections, or when it is offline or too old to report; a safety snapshot is taken first (not for disk grow). The agent now reports a count of outside connections to its listening ports.
- Setup steps (role with only the needed privileges, clicks and a govc script `tools/esxi-ops-setup.sh`, where the password is stored) are in docs/hypervisors.md.

## 0.0.40
- The "Add machine" button is now "Download agent", always on the Machines page. Its small panel has two choices: Windows (downloads tether-setup.exe) and Linux (shows the install command with a Copy button), a Close button, and the shared-installer switch. The old Windows one-liner and the batch-token option are gone from the page (the API still accepts batch tokens). Docs updated.
- The filter bar (search, system, sort) is one compact row, about a third of the height, and wraps on a phone.

## 0.0.39
- Add machine is part of the Machines page: the panel has its own heading and a Close button, the Add machine button toggles it (shows Close while open), and it closes by itself when a new machine appears. It is the only place the panel exists (the empty-list hint just points to the button).

## 0.0.38
- Patching tab: the stray "null" is gone (the page passed null to replaceChildren, which prints it; same fix on the connections list). Buttons (Install all, Install security, Check now) now sit on top, the update list is a short scrolling box, and "Check now" only says "Windows can take a minute or two" on Windows machines.
- Shared installer: "New key" button makes a fresh key (old downloads stop working).

## 0.0.37
- Windows double-click installer: Machines, "Download installer (Windows)" gives `tether-setup.exe` with the server address and a single-use 1-hour token inside. Double-click, answer the UAC Yes, a message box says installed or the reason it failed. Does what install.ps1 does. One-liners and Linux are unchanged.
- Optional shared installer (off by default, switch on/off on the Machines page): a reusable key, valid a year, revoked when switched off. While on, anyone on the network can download one installer for many PCs at `/setup`.

## 0.0.36
- The Remote tab is gone. The Remote button now sits in the machine header beside the status tick, shown only when the machine has a RustDesk ID (digits only, so nothing prints "null").

## 0.0.35
- RustDesk password takeover: for machines named in TETHER_RUSTDESK_TAKEOVER (or `*`), an agent that finds an existing RustDesk sets Tether's permanent password on it (`rustdesk --password`), leaves the ID alone, and reports "password set" or the failure. Finds RustDesk in Program Files, Program Files (x86), the service's exe path, and the usual Linux dirs. A machine whose ID was seen before is never reinstalled if the agent can't find the client.
- Remote button now opens RustDesk with ID and password (the server adds the password only where Tether set it, to a signed-in admin). The Remote tab shows "RustDesk found (existing)", the ID and the password state.
- The full-width "Tether updated" banner is gone: a small accent icon after the version in the header shows when an update is available (tooltip "Update available: vX"); click reloads.

## 0.0.34
- Machine cards show role badges (TETHER, VAULT, NGINX ...) under the name, the same on Windows and Linux, wrapping on a phone. Edit or add them with the Edit / + roles button; saved per machine on the server.
## 0.0.33
- Windows RustDesk step (cmd/agent/rustdesk_install.ps1): installs RustDesk 1.5.5 silently, points it at the server, sets the default password, skips machines that already have it, and can uninstall. The agent now finds and reports the RustDesk ID on Windows. The server queues it on Windows only for machines named in TETHER_RUSTDESK_WINDOWS (off by default).

## 0.0.32
- Machine cards: each drive has a small Hide button (mostly for C:). The choice is remembered per machine. A "show hidden drives" link brings them back with an Unhide button. Hidden drives are left out of low-space alerts, the needs-attention count and the disk history on that machine.

## 0.0.31
- Machines that can't be patched from Tether (the always-block list, the Settings never-run list) now show a grey "Blocked, patch by hand" badge instead of red or amber update warnings, on the machine cards and the Patching tab. Install buttons are hidden there and their updates no longer rank first when sorting by updates. The update list stays visible, read-only.
- New per-machine "Ignore update warnings" tick on the Patching tab for machines you never plan to update: same grey treatment.

## 0.0.30
- New app icon: three interlocked rings (orange, white, blue) woven over and under, on a dark rounded square. Used for the browser tab and the page header.

## 0.0.29
- New app icon: two linked chain links, orange and white, on a dark rounded square (replaces the 0.0.27 icon).

## 0.0.28
- Machine cards and Inventory show only real drives: C: (or /) first, then the other data drives. Recovery, EFI and system-reserved partitions (under 1 GB), tmpfs, snap/loop and /boot mounts are no longer listed. Takes effect as each agent updates.

## 0.0.27
- New app icon (a "T" built from linked nodes, navy and orange) in the browser tab and the page header.
- A machine card's "updates waiting" badge now opens that machine's Patching tab.
- docs/patching-plan.md: what Patching can do today and the next steps.

## 0.0.26
- Fixed: opening a machine stopped the page. The page's script files loaded in the wrong order (the Scripts and Knowledge tabs were used before they existed), so the machine page never built.
- Opening RustDesk from a machine no longer freezes the page (the link is handed to the OS without leaving the page). The card's Remote button is now an icon only, still named "Remote" for tooltip and screen readers.

## 0.0.24
- Windows installer: the agent's normal log lines no longer stop the install when run through remote PowerShell (same fix as 0.0.23, now covering the remove-old-service step too).

## 0.0.23
- Windows install, first real run on a server, three fixes: the administrator check refused every run (it looked for a role called "Administrator" instead of the Administrators group); the "tether" account description was longer than Windows allows (48 characters), so the account was never created; and the agent's normal log line on stderr aborted the installer when run through remote PowerShell.
- Linux RustDesk install now waits for the apt lock instead of failing when the agent's own patch scan holds it.

## 0.0.21
- Machines page: a search box (by name), an OS filter, and a sort (name, system, online first, last seen, oldest backup, most updates waiting). Your choice is remembered in the browser across reloads. Also: docs/agent-coverage.md lists every VM and whether it has the agent.

## 0.0.20
- Patching on more Linux systems: besides apt, machines using dnf, yum (Fedora, RHEL and similar), zypper (openSUSE/SUSE) and pacman (Arch) now report waiting updates and can install them from the same buttons. Security updates are marked on dnf/yum and zypper (Arch does not say, so "Install security" is refused there). The listing commands were checked against real Fedora, openSUSE and Arch containers; installs on those systems were not run.

## 0.0.19
- Patching: the Patching tab is real. Agents report which updates are waiting (every 6 hours, or "Check now"); machine cards show "N updates waiting, M security" and "restart needed". Security updates are marked apart (Windows: the Security and Critical categories; apt: the security suite). "Install all updates" and "Install security updates" run through the normal command path (confirm step, never-run list incl. Home Assistant, rate limit, audit log) and never restart the machine. Windows uses the built-in Windows Update service interface; Linux in this release: apt. Windows install not run on a real machine yet (no Windows agents enrolled). One install is limited to 10 minutes; run it again if it timed out.

## 0.0.18
- Agents already in the field can now be moved onto the `tether` account without a reinstall or re-enrol: a versioned one-time migration step ships inside the agent and the server decides when it may run (`TETHER_MIGRATE_LEVEL`, optional `TETHER_MIGRATE_ONLY` for one machine first). It switches the service account (with a pre-check and automatic undo if the agent does not check in) and turns on process-creation auditing (4688 with command line). The Windows installer now does the same through the agent, so new installs get the auditing too. Machines that cannot be moved say why on their card. How to ship a change to the fleet and roll back: docs/shipping-changes.md. Windows part not yet run on a real machine (no Windows agents enrolled yet).

## 0.0.17
- Dedicated `tether` admin account: the installers create it (Windows: random password, no interactive logon; Linux: locked system user with sudo, plus an auditd rule when auditd is present) and the agent service and all its commands run as it, so a machine's own logs can be filtered by one name. The audit log now shows the account for every run. Existing agents keep running as SYSTEM/root until reinstalled. Windows part and Linux installer not yet run on a real test machine. See docs/agent-account.md.

## 0.0.16
- Hypervisors (Menu, Hypervisors): list VMs and host health for Proxmox, VMware ESXi/vCenter and Microsoft Hyper-V, read-only. Pick a type, give an address and a read-only login (saved encrypted, never shown again). ESXi is tested against a real host; Proxmox and Hyper-V only against mocked answers. Setup for each is in docs/hypervisors.md.

## 0.0.15
- Backups: each machine card shows how old the newest file is in its watched folder (green, amber past 75% of the limit, red past it or unreadable). The Backups tab now says plainly that a file-age check proves little. Alerts after 36 h (Settings), once, with one recovery message. Folders are set per machine in the Backups tab; none are created for you.

## 0.0.14
- Automations (Menu, Automations): run a saved script daily, weekly or every N hours on chosen machines, with an on/off switch and Run now. Uses the same hard block (always-block list) and never-run list as a manual run, and every run is audited. A refused or failed run raises an alert on the Alerts page and Telegram. A risky script can only be scheduled after an explicit confirm. None are created for you.

## 0.0.13
- HTTPS behind a reverse proxy: the login cookie is Secure when the proxy says https, and TETHER_TRUSTED_PROXIES lets Tether read the real client address (audit log, login lockout) from the proxy. Plain HTTP on the LAN is unchanged. See docs/https-npm.md.

## 0.0.12
- Knowledge (Menu, Knowledge, and a Knowledge tab on each machine): how-to notes, global or linked to a machine, searchable by title, tags and text, with a stale pill after 12 months and Mark reviewed. Saving text that looks like a secret asks first. Plain text only for now (no markdown, history or Run buttons).

## 0.0.11
- Test: scripts and commands are refused on always-blocked machines such as Home Assistant.

## 0.0.10
- Status endpoint (for the Homepage tile) now also reports outOfDate and alerts (open alert count).

## 0.0.9
- Alerts page (Menu, Alerts): what is firing now and the last messages. New Telegram alerts: agent update rolled back, agent out of date for N days (Settings, default 3), batch install token 80% used.
- Saved scripts (Menu, Scripts, and a Scripts tab on each machine): named, audited, a shell choice per OS (sh/bash, PowerShell/cmd), one optional checked value, risky badge and confirm. Seeded: Show disk space, Clear temp files, Restart a service.
- Run a script on several machines at once, one result row each. Home Assistant machines are hard-blocked, plus the Settings never-run list.
- Shell choice needs agent 0.0.9 (agents update themselves).


## 0.0.8
- Add machine shows a ready one-liner for Windows or Linux with the token in it. Tether serves `/install.ps1`, `/install.sh` and the agent binaries at `/dl/`; the scripts check the sha256 before installing.
- The Windows agent registers itself as the `TetherAgent` service (`--install` / `--uninstall`, no NSSM); on Linux `--install` writes the systemd unit.
- Batch tokens: N uses (default 10), 24 h, a label, revocable, stored hashed, shown once; each enrolment is audited with the machine name and token label. Single-machine tokens are unchanged (1 use, 1 h).
- Agent self-update: an agent whose server is newer downloads the new binary, checks its sha256, swaps it and restarts. If the new agent does not check in within 5 minutes (or restarts 3 times without checking in) the old binary is put back and that version is skipped for an hour. Older agents (0.0.7 and before) must be updated once by hand.
- `tools/deploy.sh`: test, build check, data backup, ship, restart and verify in one command.

## 0.0.7
- Commands tab: built-in command library (Linux, Windows PowerShell, Windows CMD): disk, memory, CPU, processes, services, network, ports, logs, updates, users, reboot, Docker, Veeam. Live search over name, description and command; the group follows the machine's OS. Click an entry to fill the Run box, edit, then Run. Risky commands show a badge and a stronger confirmation (also for hand-typed ones). Press `/` to search. Long output scrolls.

## 0.0.6
- Update banner: the page checks the server version every 60 s and when the tab regains focus; if it changed, "Tether updated to vX, Reload" appears. Page files are now sent with Cache-Control: no-cache. A machine card says "agent out of date" when its agent version is older than the server.

## 0.0.5
- Tabs now all show real data: Overview, History (uptime % and CPU/memory/disk charts, one sample a minute, kept 30 days), Inventory (OS, CPU model, IP, disks), Commands (confirm, audit, never-run list, rate limit), Alerts (offline, disk full, backup old; sent to Telegram), Backups (age of newest file in a watched folder), Remote.
- Cut because they had no real data yet: Automations (merged into Alerts), Schedules, Patching, Applications.
- Top menu (right-hand drawer): Machines, Audit log, API tokens, Themes (remembered), Credentials (encrypted, write-only, names and set/not set only), Settings (alert limits, history kept, never-run machines, Telegram), Change password, Sign out.

## 0.0.4
- A small server icon (tooltip "Tether server") shows on the card of the machine whose agent runs on the same host as the Tether server. Detected automatically; set `TETHER_SERVER_MACHINE=<machine name>` in `.env` if it guesses wrong.

## 0.0.3
- Machine detail page: click a machine card (or its Open button). Tabs: Overview, Commands, Automations, Schedules, Patching, Applications, Remote. Deep links like `#machine/<id>/commands`; works on a phone.
- Run command moved into the Commands tab. Automations, Schedules, Patching and Applications say "Not built yet".

## 0.0.2
- Version shown under the page title; one source of truth (`internal/version/VERSION`).
- Run a shell command on a machine from its card (admin sign-in), with exit code, stdout, stderr and a timeout (60 s default).
- API tokens (create/revoke on the Tokens page) so scripts and automation tools can run commands through the API. See `docs/api-commands.md`.
- Every command is recorded in the audit log (who, where, when, short output).
- Remote button says when RustDesk did not open; an offline machine no longer breaks the page.
- RustDesk auto-deploy to Linux agents.
