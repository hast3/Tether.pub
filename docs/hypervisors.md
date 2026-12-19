# Hypervisors (Hosts tab)

Tether can list the virtual machines and host health of **Proxmox VE**, **VMware ESXi / vCenter** and **Microsoft Hyper-V**. It is **read-only** unless you also add the optional `tether-ops` login (ESXi only, see "VM actions" below): without it Tether cannot start, stop or change a VM. Pick the type, give an address and a login, and the page shows each host (green/amber/red, CPU, RAM) and each VM (power, CPU, RAM).

The login you enter is saved encrypted on the Tether server (Menu, Credentials explains the storage) and is never shown again. Always make a **separate read-only account** for Tether, never your admin login. Set `TETHER_SECRET_KEY` outside the data folder so a stolen copy of `data/` is not enough to read it.

"Accept a self-signed certificate" skips certificate checking for that one connection. Home-lab hosts nearly always need it. Leave it off when the host has a proper certificate.

**Test status.** ESXi was tested against a real host and against VMware's simulator. Proxmox and Hyper-V were only tested against mocked answers, because no such host was available: the first real use may need a fix. Please report what you see.

## Proxmox VE (port 8006)
1. In the Proxmox web page: Datacenter, Permissions, Users, Add: user `tether`, realm `Proxmox VE authentication server` (or any realm you use).
2. Datacenter, Permissions, API Tokens, Add: user `tether@pve`, token ID `ro`, leave "Privilege Separation" ticked. Copy the secret now, it is shown once.
3. Datacenter, Permissions, Add, **API Token Permission** (not "User Permission"): path `/`, token `tether@pve!ro`, role **PVEAuditor**, tick Propagate. With Privilege Separation ticked the token has no rights of its own until this step; Tether then says "Proxmox gave the token an empty list".
4. In Tether: type Proxmox, address the host name or IP (add `:port` only if it is not 8006), username `tether@pve!ro`, secret the token secret. Tick "Accept a self-signed certificate" unless you gave Proxmox a real certificate.

The same check from a shell, to see what Tether sees:

    curl -k -H 'Authorization: PVEAPIToken=tether@pve!ro=<secret>' https://<proxmox>:8006/api2/json/cluster/resources?type=vm

**Cluster:** add one node; `cluster/resources` lists every node and every VM in the cluster. Add a second node as a second connection only if you want a fallback when the first is down (VMs would then show twice).

**What shows:** each node (CPU, RAM, online/offline) and each VM and LXC container (power, CPU, RAM). Templates are hidden. A machine card whose name matches a VM name gets a small "Proxmox VM · running" line. With `TETHER_VM_NAME_PREFIX` ([configuration](configuration.md)) a VM called `lab-web` also matches the card `web`.

**Not supported on Proxmox yet:** VM actions (restart, power, snapshots, memory, disk). The VM line is read-only. Use the Proxmox page for those.

**Untested on a real host.** The code follows the Proxmox API documentation and is tested against recorded answers. If the first real connection fails, send the error text from the Hypervisors page and the output of the curl line above (with the secret removed).

## VMware ESXi or vCenter (port 443)
1. ESXi: Host, Manage, Security & users, Users, Add user `readonly-user` with a password. Then right-click the host in the inventory, Permissions, Add user, role **Read-only**, tick "Propagate to all children".
   vCenter: Administration, Single Sign On, Users and Groups, add the user; then Hosts and Clusters, right-click the vCenter, Add Permission, role **Read-only**, propagate.
2. In Tether: type ESXi, address the host or vCenter name, username `readonly-user` (vCenter: `readonly-user@vsphere.local`), the password.

## VM actions on ESXi (optional: the `tether-ops` login)
Tether stays read-only unless you save a second login on an ESXi connection. With it each VM row gets an **Actions** button:

| Action | What it does | ESXi privilege it needs |
|---|---|---|
| Restart | Guest restart (VMware Tools); if the guest does not answer, a hard reset | `VirtualMachine.Interact.Reset` |
| Power on | Starts the VM | `VirtualMachine.Interact.PowerOn` |
| Shut down | Guest shut down (needs VMware Tools) | `VirtualMachine.Interact.PowerOff` |
| Snapshots | Create, list, delete (no memory state, no quiesce) | `VirtualMachine.State.CreateSnapshot`, `VirtualMachine.State.RemoveSnapshot` |
| Memory | Change the size. If the VM is on and memory hot-add is off, Tether shuts the guest down, changes it and powers on, in one confirmed step | `VirtualMachine.Config.Memory` |
| Disk grow | Larger only, never smaller. Refused while the VM has a snapshot. Afterwards the partition inside the guest OS still has to be extended | `VirtualMachine.Config.DiskExtend`, `Datastore.AllocateSpace` |

Every action asks you to **type the VM's name** first, and every action (and every refusal) is written to the audit log (Menu, Audit log) without any password.

**Player-gated VMs** (names matching `TETHER_PLAYER_GATE` in `.env`, for example `^game-`; off when empty): Restart, Shut down, Memory and Disk grow are refused while the Tether agent on the machine of the same name reports any player connection from outside the LAN, and are also refused when that agent is offline or too old to report. Before Restart, Shut down and Memory Tether takes a snapshot named `tether-before-<action>-<time>` and stops if the snapshot fails. (Disk grow gets no snapshot because a disk cannot grow while one exists.)

### Create the login
The role holds only: the three base read privileges (`System.Anonymous`, `System.View`, `System.Read`), the privileges in the table above, and nothing for the host, network or datastore administration.

**With clicks (ESXi host client):**
1. Host, Manage, Security & users, **Roles**, Add role `tether-ops`. Tick under *Virtual machine*: Interaction, Power on; Interaction, Power off; Interaction, Reset; Snapshot management, Create snapshot; Snapshot management, Remove snapshot; Change Configuration, Change Memory; Change Configuration, Extend virtual disk. Tick under *Datastore*: Allocate space. Save.
2. **Users**, Add user `tether-ops` with a long password.
3. Right-click the host in the inventory, **Permissions**, Add user `tether-ops`, role `tether-ops`, tick "Propagate to all children".

(vCenter: the same role under Administration, Access Control, Roles; the user under Single Sign On, Users and Groups as `tether-ops@vsphere.local`; the permission on the datacenter with propagate.)

**With a script:** `tools/esxi-ops-setup.sh` does the same with [govc](https://github.com/vmware/govmomi/tree/main/govc). Run it once, from any PC, with an admin login in the `GOVC_*` variables (Tether never sees that login):

    export GOVC_URL=esx.example.org GOVC_USERNAME=root GOVC_PASSWORD=... GOVC_INSECURE=1
    DRY_RUN=1 OPS_PASSWORD='a-long-password' sh tools/esxi-ops-setup.sh   # shows the steps
    OPS_PASSWORD='a-long-password' sh tools/esxi-ops-setup.sh             # does them

The privilege names were checked against a real ESXi's role list; the script itself has not been run yet. If ESXi ever answers "Permission to perform this operation was denied" the message names the missing privilege: add it to the role.

### Give it to Tether
Hypervisors, the ESXi connection, **VM actions login**: type `tether-ops` and its password, Save. The password is saved encrypted on the Tether server in the same credential store as the read-only login (never in a file or in this documentation, never shown again). **Remove login** deletes it and Tether is read-only again. Do not give Tether an admin login.

## Microsoft Hyper-V (WinRM over HTTPS, port 5986)
Hyper-V has no read-only role, so the account is a Windows user that can run the Hyper-V commands. Tether sends one fixed PowerShell script that only reads (`Get-VM` and system information) and nothing else; the account itself is more powerful than that, so use a dedicated one and keep its password in Tether only.
1. On the Hyper-V host, in an admin PowerShell: create the user and add it to the group.

       net user readonly-user "a-long-password" /add
       net localgroup "Hyper-V Administrators" readonly-user /add
       net localgroup "Remote Management Users" readonly-user /add
2. Turn on WinRM over HTTPS. `winrm quickconfig -transport:https` needs a certificate; for a home lab a self-signed one is fine:

       $c = New-SelfSignedCertificate -DnsName $env:COMPUTERNAME -CertStoreLocation Cert:\LocalMachine\My
       New-Item -Path WSMan:\LocalHost\Listener -Transport HTTPS -Address * -CertificateThumbPrint $c.Thumbprint -Force
       New-NetFirewallRule -DisplayName "WinRM HTTPS" -Direction Inbound -Protocol TCP -LocalPort 5986 -Action Allow -RemoteAddress <Tether server IP>
3. In Tether: type Hyper-V, address the host (add `:port` if not 5986), username `readonly-user` (a domain account: `DOMAIN\readonly-user`), the password, tick "Accept a self-signed certificate" if you used step 2's certificate. Authentication is NTLM.

## Adding another platform
One file in `internal/hv/` that implements `List(ctx)` and one line in `New`. The page, storage and tests need no change beyond a row in `HV_TYPES` in `web/hv.js` and the type list in `hv.go`.

## Backups (Proxmox)
The same API token also feeds the Backups page: newest backup per VM from the backup storages, last backup run from task history. Read-only; needs PVEAuditor on path `/` (see [proxmox-backup-spec.md](proxmox-backup-spec.md)). If the token cannot see backup runs the page says it cannot tell instead of showing green.
