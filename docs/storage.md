# Storage (Synology NAS, TrueNAS, Linux hosts)

## TrueNAS (CORE and SCALE) — untested on a real box

Tether reads TrueNAS through its REST API (`/api/v2.0`) with an API key. Read-only (it only asks for lists and disk temperatures).

1. In TrueNAS: user menu (top right) > **API Keys** > Add. Copy the key (shown once). Use an admin user's key.
2. In Tether: Storage > Add > Type **TrueNAS**, an address such as `truenas.example.org` (https, port 443 assumed), leave the username empty, paste the key as the secret, and tick "Accept a self-signed certificate" if needed.
3. You get: pools (health, scrub or resilver running, used of total), the first-level datasets and zvols (used of used+available), disks (size, temperature) and the open **alerts** (warning or worse, not dismissed). An alert that names a pool or disk goes on it; the rest show as one "TrueNAS alerts" pool row. Normal storage alerts then fire from those health words.

**This adapter was written from the TrueNAS API documentation and has never run against a real TrueNAS.** If it fails, send back: the TrueNAS version (CORE 13.x or SCALE 24.x/25.x), the exact red error text on the card, and the output of these three commands from any computer (replace the address and key; this shows no password, but blank out the key before sending):
`curl -k -H "Authorization: Bearer KEY" https://ADDRESS/api/v2.0/pool` and the same for `/api/v2.0/disk` and `/api/v2.0/alert/list` (the first 30 lines are enough). Known risk: newer SCALE releases are removing the REST API; the card then says "no /api/v2.0/...".

---

Tether reads pools, volumes and disks from a Synology NAS through the DSM web API. It only reads: the calls are
sign in, read lists, sign out. It cannot change anything on the NAS.

Besides pools, volumes and disks it shows (only when the NAS answers; anything missing is left out): shared folders
(volume, size used, recycle bin, encryption), packages and containers with running or stopped, model, DSM version, uptime,
CPU, memory, network, temperature, people signed in, DSM update waiting, and UPS (only if enabled). Alerts: a package or
container stopped, DSM update available, UPS on battery, volume nearly full. Backup and snapshot status are not read yet.

## What to set up on the NAS (one time)

1. In DSM, Control Panel > User & Group: create a user just for Tether, for example `readonly-user`, with a long random password.
2. Put it in the **Administrators** group. DSM only gives the storage list to admin accounts, so a normal user
   gets "may not read storage". Because that account is powerful, give it a password nobody else uses and keep it
   out of every other tool.
3. Do **not** turn on 2-step verification for this account (Tether cannot type a code).
4. In Control Panel > User & Group > the user > Permissions, deny every application you can, so the account has
   no use for anything but the API.

## What to do in Tether

Storage page > Add a storage connection: Type Synology DSM, a name (for example NAS-1), Address `nas.example.org` (port 5001 is
assumed, or write `nas.example.org:5001`), the username and password, and tick "Accept a self-signed certificate" if DSM uses
its own certificate. The login is saved encrypted and never shown again (the viewer login cannot see it either).

## What you get

- Storage page: pools, volumes (used of total) and disks (health, size, temperature), with a Refresh button.
- Overview: one card per NAS, a Storage tile ("62% used") and a Storage meter in the details band.
- Alerts, once per change and once on recovery, in Telegram and on the Alerts page: a pool or volume not healthy,
  a volume at or above the disk-full percent (Settings, default 90), a disk with a problem, the NAS not reachable.
  Checked every 5 minutes.

## Linux hosts (ZFS, RAID, SMART) through the Tether agent

Storage page > Add a storage connection > Type "Linux host (Tether agent)" > pick the machine. No login: the server asks the
agent, and the agent answers once per request (Refresh, and every 5 minutes for alerts). Spec: docs/storage-linux-spec.md.

- Pools: ZFS (`zpool list`, `zpool status`) and md RAID (`/proc/mdstat`). Volumes: the mounted filesystems. Disks: `smartctl -j`
  health and temperature, only when `smartctl` is installed (`apt install smartmontools`). A missing tool just leaves that part empty.
- The agent only reads. SMART normally needs root: it works if the agent runs as root, or as the `tether` account with a sudoers
  line allowing `smartctl`. Without that, disks stay empty and nothing else is affected.
- Agent offline, or older than 0.0.94: the card says so and the "Storage cannot be reached" alert fires, clearing when it answers.
- Windows and Mac agents answer "Linux only".
- Check a host by hand: `tether-agent --storage-report` prints the answer and changes nothing.
- Tried on real hardware (2026-12-17): the Linux agent ran on a test VM (read-only): filesystems and the empty-RAID
  case came back right. That VM has no ZFS, md array or smartctl, so ZFS, mdadm and SMART are checked only against fake command
  output in unit tests, not on a real pool or disk. First real ZFS or SMART host: run `--storage-report` and compare.

## Not done

- TrueNAS (the adapter shape is in `internal/storage`; a new platform is one file and one line in `New`).
- A line from a datastore to the NAS: the hypervisor adapters do not list datastores yet.
- Not yet checked against a real NAS: the adapter was written from the DSM API and tested against a fake DSM server only.
