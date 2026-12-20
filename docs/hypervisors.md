# Hypervisors (Hosts tab)

Tether can list the virtual machines and host health of **Proxmox VE**, **VMware ESXi / vCenter**, **Microsoft Hyper-V** and **KVM (libvirt)**. It is **read-only** unless you also add the optional VM actions login (all four types, see below): without it Tether cannot start, stop or change a VM. Pick the type, give an address and a login, and the page shows each host (green/amber/red, CPU, RAM) and each VM (power, CPU, RAM). What each login can and cannot do, with the privileges, is one page: [hypervisor-privileges.md](hypervisor-privileges.md).

**Tabs.** Each host has a row of tabs for what its type supports: VMs, New VM from template, ISO files, Networking, Health (ESXi); Node status, Networks, Task log, Community Scripts (Proxmox); Storage, Networks (Hyper-V). A tab only shows when the type can do it.

The login you enter is saved encrypted on the Tether server (Menu, Credentials explains the storage) and is never shown again. Always make a **separate read-only account** for Tether, never your admin login. Set `TETHER_SECRET_KEY` outside the data folder so a stolen copy of `data/` is not enough to read it.

"Accept a self-signed certificate" skips certificate checking for that one connection. Home-lab hosts nearly always need it. Leave it off when the host has a proper certificate.

**Test status.** ESXi was tested against a real host (listing, Show screen) and against VMware's simulator (the actions). Proxmox, Hyper-V and KVM were only tested against mocked or fake answers, because no such host was available: the first real use may need a fix. Please report what you see.

## Proxmox VE (port 8006)
1. In the Proxmox web page: Datacenter, Permissions, Users, Add: user `tether`, realm `Proxmox VE authentication server` (or any realm you use).
2. Datacenter, Permissions, API Tokens, Add: user `tether@pve`, token ID `ro`, leave "Privilege Separation" ticked. Copy the secret now, it is shown once.
3. Datacenter, Permissions, Add, **API Token Permission** (not "User Permission"): path `/`, token `tether@pve!ro`, role **PVEAuditor**, tick Propagate. With Privilege Separation ticked the token has no rights of its own until this step; Tether then says "Proxmox gave the token an empty list".
4. In Tether: type Proxmox, address the host name or IP (add `:port` only if it is not 8006), username `tether@pve!ro`, secret the token secret. Tick "Accept a self-signed certificate" unless you gave Proxmox a real certificate.

The same check from a shell, to see what Tether sees:

    curl -k -H 'Authorization: PVEAPIToken=tether@pve!ro=<secret>' https://<proxmox>:8006/api2/json/cluster/resources?type=vm

**Cluster:** add one node; `cluster/resources` lists every node and every VM in the cluster. Add a second node as a second connection only if you want a fallback when the first is down (VMs would then show twice).

**What shows:** each node (CPU, RAM, online/offline) and each VM and LXC container (power, CPU, RAM). Templates are hidden. A machine card whose name matches a VM name gets a small "Proxmox VM · running" line. With `TETHER_VM_NAME_PREFIX` ([configuration](configuration.md)) a VM called `lab-web` also matches the card `web`.

**VM actions on Proxmox (optional, second login).** Make a second API token, e.g. `tether-ops@pve!ops`, with its own role holding `VM.Audit`, `VM.PowerMgmt`, `VM.Snapshot`, `VM.Snapshot.Rollback`, `VM.Config.CPU`, `VM.Config.Memory`, `VM.Config.Disk`, `Sys.Audit`, `Datastore.Audit` (path `/`, token permission, propagate). Then Hypervisors, the host's menu, "Turn on VM actions", and give the token id and secret (stored encrypted). Actions: start, guest shut down, restart, **hard power off and hard reset**, snapshots (create, roll back, delete), CPU count, memory, grow a disk. Not on Proxmox: add a disk, move a network card, console picture. Each action asks you to type the VM's name, takes a safety snapshot first on player-gated VMs, and works from the LAN only (restart, power and snapshot-create also remotely). Two VMs with the same name are refused. The VM panel has an "Open in the host's own page" link. Tested on mocked answers only.

**Community Scripts (Proxmox).** Hosts, the Proxmox host, tab "Community Scripts": the Proxmox VE Community Scripts library (github.com/community-scripts/ProxmoxVE). Save an SSH login (root) for the host first: the API token cannot run a shell. Pick a script, read its details, tap Run, check the exact command, tap "Yes, run it on <host>". Output shows live. It is third-party code running as root, unattended with the script's defaults. Tether only fetches from the pinned official repo, pins the host key on first use, runs one script per host at a time, and logs each run in the audit log. The flow builder has a matching "Community script" step (put an Ask first step before it). Mock-tested only.

**Clone, status, networks, tasks (0.2.78).** With the actions token, the hypervisor menu has **New VM from template**: pick a template, a new name, memory, CPUs, storage and Power on; Tether makes a full copy (no first-boot hostname or IP: that needs cloud-init). The read token also gives **Node status** (uptime, version, load, swap, cluster quorum), **Networks** (read only) and **Task log** (the last tasks per node). Extra privileges for the clone: [hypervisor-privileges.md](hypervisor-privileges.md).

**Untested on a real host.** The code follows the Proxmox API documentation and is tested against recorded answers. If the first real connection fails, send the error text from the Hypervisors page and the output of the curl line above (with the secret removed).

## VMware ESXi or vCenter (port 443)
1. ESXi: Host, Manage, Security & users, Users, Add user `readonly-user` with a password. Then right-click the host in the inventory, Permissions, Add user, role **Read-only**, tick "Propagate to all children".
   vCenter: Administration, Single Sign On, Users and Groups, add the user; then Hosts and Clusters, right-click the vCenter, Add Permission, role **Read-only**, propagate.
2. In Tether: type ESXi, address the host or vCenter name, username `readonly-user` (vCenter: `readonly-user@vsphere.local`), the password.

## Datastores and storage
Every ESXi and Proxmox connection also lists its datastores (Proxmox: storage) under the host tiles: used bar, free space, type, and the hosts that use it. Under 10% free is a warning and under 5% free, or a datastore the host cannot reach, is a failure; the host tile takes the same colour and the "Needs a look" box names the datastore. Read-only, needs no extra privilege. Snapshots growing is the usual cause of a full datastore: see the snapshot list for dates and sizes. Hyper-V has its own Storage tab (below); KVM does not list storage.

## VM actions on ESXi (optional: the `tether-ops` login)
Tether stays read-only unless you save a second login on an ESXi connection. With it each VM row gets an **Actions** button:

| Action | What it does | ESXi privilege it needs |
|---|---|---|
| Restart | Guest restart (VMware Tools); if the guest does not answer, a hard reset | `VirtualMachine.Interact.Reset` |
| Power on | Starts the VM | `VirtualMachine.Interact.PowerOn` |
| Shut down | Guest shut down (needs VMware Tools) | `VirtualMachine.Interact.PowerOff` |
| Snapshots | Create, delete and **Revert**. The list shows each snapshot's date (older than 7 days is marked old), size (approximate: the snapshot's data files plus the disk changes it froze) and description. Create takes a description and, on a running VM, optionally the memory state and quiesce. **Delete all** and **Suspend** are separate buttons; a VM with a snapshot older than 7 days gets an "old snapshot" badge. Revert throws away everything since the snapshot, so it asks for the typed name and a second OK, works on the LAN only, and on a player-gated VM waits for no players and takes a safety snapshot first | `VirtualMachine.State.CreateSnapshot`, `VirtualMachine.State.RemoveSnapshot`, `VirtualMachine.State.RevertToSnapshot` |
| Network | Each network card with its port group, MAC and connected state, and a drop-down to **move a card to another port group** (typed name and a second OK, LAN only; a player-gated VM waits for no players). Use it when a clone has no network: a clone keeps the template's network. No vSwitch editing | `VirtualMachine.Config.EditDevice`, `Network.Assign` |
| Memory | Change the size. If the VM is on and memory hot-add is off, Tether shuts the guest down, changes it and powers on, in one confirmed step | `VirtualMachine.Config.Memory` |
| CPU / Add disk | Change the CPU count (guest shut down and power on); add a new virtual disk | `VirtualMachine.Config.CPUCount`; `VirtualMachine.Config.AddNewDisk`, `VirtualMachine.Config.AddRemoveDevice` |
| New VM from template | Hypervisor menu (⋯), **New VM from template**: pick a template VM, type a new name (twice), optionally memory, CPUs, datastore and Power on. Tether clones it. LAN only. Needs **vCenter** or a host that allows cloning: a standalone ESXi host usually refuses and Tether says so. The form can also set the new VM's hostname and a fixed IP (Linux guests with open-vm-tools) and clone a running VM. Not built from an ISO; the agent is not installed on the new VM (use the template with the agent already in it) | See "Clone privileges" below |
| ISO / CD | Put an ISO from a datastore in the CD drive or eject it (adds a drive if none); list ISO files and upload one to `[datastore] ISO/name.iso` (LAN only, typed datastore, never overwrites) | `VirtualMachine.Interact.SetCDMedia`, `Datastore.Browse`, `Datastore.FileManagement` |
| Template | Turn a powered-off VM into a template and back (typed name, LAN only) | `VirtualMachine.Provisioning.MarkAsTemplate`, `MarkAsVM` |
| Network cards | Connect or disconnect a card, add a card on a chosen port group, read-only Networking picture | `VirtualMachine.Config.EditDevice`, `AddRemoveDevice`, `Network.Assign` |
| Edit this VM | Rename, notes, cores per socket, hot-add memory and CPU, detach a disk (the file stays on the datastore), remove from the host's list (files kept), delete the VM and its files. Most need the VM powered off. Not built: reservations, limits and shares | `VirtualMachine.Config.Rename`, `Config.Annotation`, `Config.CPUCount`, `Config.Settings`, `Config.RemoveDisk`, `VirtualMachine.Inventory.Unregister`, `Inventory.Delete` |
| Health tab | Read-only login. Per host: version, uptime, maintenance mode, active alarms; datastores (free space, thin overcommit, reachable); VMs that need a look (question pending, Tools not running, guest disk over 90%, alarm); recent warnings and errors | none (read-only login) |
| Disk grow | Larger only, never smaller. Refused while the VM has a snapshot. Afterwards the partition inside the guest OS still has to be extended | `VirtualMachine.Config.DiskExtend`, `Datastore.AllocateSpace` |

Every action asks you to **type the VM's name** first, and every action (and every refusal) is written to the audit log (Menu, Audit log) without any password.

**Player-gated VMs** (names matching `TETHER_PLAYER_GATE` in `.env`, for example `^game-`; off when empty): Restart, Shut down, Revert, Memory, Disk grow and Network moves are refused while the Tether agent on the machine of the same name reports any player connection from outside the LAN, and are also refused when that agent is offline or too old to report. Before Restart, Shut down, Revert and Memory Tether takes a snapshot named `tether-before-<action>-<time>` and stops if the snapshot fails. (Disk grow gets no snapshot because a disk cannot grow while one exists.)

### Clone privileges (New VM from template)
Extra privileges on the `tether-ops` role, on top of the table above: `VirtualMachine.Provisioning.Clone`, `VirtualMachine.Provisioning.CloneTemplate`, `VirtualMachine.Provisioning.DeployTemplate`, `VirtualMachine.Inventory.CreateFromExisting`, `VirtualMachine.Inventory.Create`, `Resource.AssignVMToPool`, plus the `Datastore.AllocateSpace` and `VirtualMachine.Config.AddNewDisk` it already has; `Network.Assign` if the clone keeps a network. `tools/esxi-ops-setup.sh` adds them when run with `CLONE=1`. If the login lacks one, ESXi's message names it and Tether shows it; add it to the role. Every clone is in the audit log (`vm.clone`, or `vm.clone-error` with the reason). Tested against VMware's simulator only; the privilege list is from VMware's documentation and not yet checked on a real host.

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
Hyper-V has no read-only role, so the account is a Windows user that can run the Hyper-V commands. Until you turn on VM actions (below), Tether sends only fixed PowerShell scripts that read (`Get-VM`, switches, volumes, system information); the account itself is more powerful than that, so use a dedicated one and keep its password in Tether only.
1. On the Hyper-V host, in an admin PowerShell: create the user and add it to the group.

       net user readonly-user "a-long-password" /add
       net localgroup "Hyper-V Administrators" readonly-user /add
       net localgroup "Remote Management Users" readonly-user /add
2. Turn on WinRM over HTTPS. `winrm quickconfig -transport:https` needs a certificate; for a home lab a self-signed one is fine:

       $c = New-SelfSignedCertificate -DnsName $env:COMPUTERNAME -CertStoreLocation Cert:\LocalMachine\My
       New-Item -Path WSMan:\LocalHost\Listener -Transport HTTPS -Address * -CertificateThumbPrint $c.Thumbprint -Force
       New-NetFirewallRule -DisplayName "WinRM HTTPS" -Direction Inbound -Protocol TCP -LocalPort 5986 -Action Allow -RemoteAddress <Tether server IP>
3. In Tether: type Hyper-V, address the host (add `:port` if not 5986), username `readonly-user` (a domain account: `DOMAIN\readonly-user`), the password, tick "Accept a self-signed certificate" if you used step 2's certificate. Authentication is NTLM.

### Hyper-V VM actions (optional)
Hosts, the Hyper-V host's menu, **Turn on VM actions**: use the same account again, or save another one in *Hyper-V Administrators*. Each VM then gets: power on, shut down (needs the Hyper-V integration services in the guest), restart, power off, reset, save, **checkpoints** (create, revert, delete, delete all), CPU count, startup memory and grow a disk (the last four need the VM off; a disk only grows, and the partition inside the guest still has to be extended). Each asks for the VM's typed name, works from the LAN only (power on, shut down, restart and checkpoint-create also remotely) and is in the audit log. Two tabs are read only: **Storage** (volumes with free space, virtual disks) and **Networks** (virtual switches, VM adapters, VLAN). Not built: cloning, adding a disk or a card. Tested on a fake WinRM only.

## KVM / libvirt (SSH, port 22)
For a Linux host running KVM with libvirt (`virsh`). Tether signs in over SSH and runs only fixed `virsh -c qemu:///system` commands (`list`, `dominfo`, `domstate`, `nodeinfo`, `snapshot-*` and the power commands); a VM or snapshot name is used only if it matches a safe pattern and virsh itself lists it.
1. On the host: create a user for Tether and add it to the `libvirt` group (`sudo usermod -aG libvirt tether-kvm`), with a password or an SSH key. Check `virsh -c qemu:///system list --all` works for that user.
2. In Tether: type KVM (libvirt), address the host (add `:port` if not 22), the user name and the password, or paste a private key as the password.
3. The host's SSH key is **pinned on first connection**; if it ever changes Tether refuses to connect.

**What shows:** each VM with state, CPUs and memory. **VM actions:** the one login does both, so **Turn on VM actions** reuses it. Power on, shut down, restart, power off, reset, pause, snapshots (create, revert, delete). Each asks for the typed name, works from the LAN only (power on, shut down, restart and snapshot-create also remotely) and is in the audit log. Not built: CPU, memory or disk edits, cloning, a CPU percentage per VM. Tested against a fake SSH host only.

## Adding another platform
One file in `internal/hv/` that implements `List(ctx)` and one line in `New`. The page, storage and tests need no change beyond a row in `HV_TYPES` in `web/hv.js` and the type list in `hv.go`.

## Backups (Proxmox)
The same API token also feeds the Backups page: newest backup per VM from the backup storages, last backup run from task history. Read-only; needs PVEAuditor on path `/`. If the token cannot see backup runs the page says it cannot tell instead of showing green.


## Hard power off, hard reset and the console picture
"Power off now" and "Hard reset" (ESXi and Proxmox) cut power like pulling the plug: the guest can lose unsaved data, so each asks you to type the VM's name and a confirm. "Show screen" (ESXi host connections only, not vCenter) shows the VM's current console picture; the ops login needs the `VirtualMachine.Interact.ConsoleInteract` privilege (in `tools/esxi-ops-setup.sh`).
