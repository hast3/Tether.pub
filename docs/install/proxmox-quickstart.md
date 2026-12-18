# Quickstart: Tether on a Proxmox host, from nothing to every VM on the dashboard

About 30 minutes. Example addresses: the Tether VM is `192.0.2.10`, the Proxmox host is `192.0.2.2`. Replace them with yours.

**Honest status:** each step below matches a tested guide. The whole run on a fresh Proxmox host has not been done end to end, and Tether's Proxmox connection has only been tested against recorded API answers, not a real host. Please report what breaks.

## 1. Make the server VM (Proxmox web page)
Any small Debian 12 or Ubuntu 24.04 VM: 1 vCPU, 1 GB RAM, 10 GB disk, a fixed IP (a DHCP reservation is fine). Create VM, pick the ISO, install with "SSH server" ticked.

An LXC container works too (Debian 12 template). Docker runs inside it, so tick **Nesting** and **keyctl** under Options, Features. Unprivileged is the usual choice and is what we would try first. We have not tested Tether in an LXC ourselves, so this is not confirmed: if `docker compose up` fails with a "permission denied" error from runc or a sysctl, the usual workaround is to make the container privileged (it must be recreated, or restored from a backup as privileged). A VM avoids the question and is the safer choice.

## 2. Install Docker and get Tether (SSH into the new VM)
These commands are written for a root shell, which is what a fresh Debian 12 install gives you (it has no `sudo`). If you are a normal user, put `sudo` in front of the `apt`, `sh` and `docker` commands.

    apt update && apt install -y git curl
    curl -fsSL https://get.docker.com | sh
    git clone https://github.com/hast3/Tether.pub.git
    cd Tether.pub
    cp .env.example .env
    nano .env

In `.env` set the address your machines will use to reach this VM:

    TETHER_PUBLIC_URL=http://192.0.2.10:8080

Save (Ctrl+O, Enter, Ctrl+X). Then build and start:

    docker compose up -d --build
    docker compose logs tether | grep "FIRST RUN"

Copy the password from the `FIRST RUN` line. Details and fixes: [server-docker.md](server-docker.md).

## 3. First sign-in (needs your phone)
Open `http://192.0.2.10:8080/` in a browser. Sign in as `admin` with that password, set a new password, and scan the QR code with an authenticator app. Two-step sign-in is required. Details: [first-sign-in.md](first-sign-in.md).

## 4. Put an agent on every VM and PC
On the Machines page click **Add machine** and pick the system.

- **Linux VM or LXC** (Debian, Ubuntu, Fedora, Rocky, anything with systemd; Intel/AMD or 64-bit ARM): paste the command it shows into the VM as root. Or, from any machine on the same LAN, type the short line with no token: `curl -fsS http://192.0.2.10:8080/i | sh` (as root; `sudo sh` if you are not). [agent-linux.md](agent-linux.md)
- **Windows VM or PC**: download the installer from Add machine and run it as administrator, or in an admin PowerShell on the LAN: `irm http://192.0.2.10:8080/i.ps1 | iex`. Several PCs: switch on the shared installer on the Machines page and open `http://192.0.2.10:8080/setup` on each. [agent-windows.md](agent-windows.md)
- **The Proxmox host itself**: it is Debian with systemd, so the Linux line works. That is optional: step 5 already shows the host's CPU and RAM.
- **Appliances and systems with no agent** (pfSense/OPNsense, TrueNAS CORE, Alpine, 32-bit ARM, macOS): skip them. Step 5 shows them as VMs.

Each machine shows up as a card within a few seconds.

## 5. Add the Proxmox host (read-only)
In the Proxmox web page:
1. Datacenter, Permissions, Users, Add: user `tether`, realm `pve`.
2. Datacenter, Permissions, API Tokens, Add: user `tether@pve`, token ID `ro`. Copy the secret (shown once).
3. Datacenter, Permissions, Add, **API Token Permission**: path `/`, token `tether@pve!ro`, role `PVEAuditor`, Propagate ticked.

In Tether: Menu, Hypervisors, Add: type Proxmox, address `192.0.2.2`, username `tether@pve!ro`, the secret, tick "Accept a self-signed certificate". Save. Every node, VM and container appears with power, CPU and RAM. Machine cards whose name matches a VM name get a "Proxmox VM" line.

If it says "gave the token an empty list", step 3 was missed or was added as a User Permission. More: [hypervisors.md](../hypervisors.md).

## 6. Next
- Alerts to Telegram, Veeam backups, RustDesk, a Homepage tile: [optional.md](../optional.md).
- Groups, hiding a drive, patching, a read-only viewer login: [using.md](../using.md).
- HTTPS with a name: [https-npm.md](../https-npm.md).
- Back up the `data/` folder and `.env`: [configuration.md](../configuration.md).
