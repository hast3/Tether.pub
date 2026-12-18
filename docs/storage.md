# Storage (Synology NAS, Linux hosts)

Tether reads pools, volumes and disks from a Synology NAS through the DSM web API. It only reads: the calls are
sign in, read the storage list, sign out. It cannot change anything on the NAS.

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
