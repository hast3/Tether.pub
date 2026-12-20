# What each login can do (hypervisors)

Tether never uses an admin login. Each connection has a **read-only login** (lists VMs and host health). Actions are **off by default**: they turn on only when you save a second login, the **VM actions login** (Hosts, the host's menu, Turn on VM actions; Remove login turns them off again). Both logins are stored encrypted on the Tether server and never shown again. Setup steps are in [hypervisors.md](hypervisors.md).

## At a glance

| | ESXi / vCenter | Proxmox VE | Hyper-V | KVM (libvirt) |
|---|---|---|---|---|
| **Read-only login** | A user with the **Read-only** role (propagate). VMs, host and datastore health, Health tab, Networking, snapshots list | An API token with **PVEAuditor** on `/`. VMs, containers, nodes, storage, Node status, Networks, Task log, backups list | A Windows user in *Hyper-V Administrators* and *Remote Management Users* (WinRM over HTTPS). Hyper-V has no read-only role: Tether only sends fixed read scripts, but the account itself is powerful. Storage and Networks tabs need `Get-VM`, `Get-VMSwitch`, `Get-Volume`, `Get-VHD` | An SSH login (password or pasted private key) for a user in the `libvirt` group, or root. Tether runs only the fixed `virsh -c qemu:///system` commands, so this login is the only one KVM has |
| **VM actions login (off by default)** | A second user `tether-ops` with a role of only the privileges listed below | A second API token (for example `tether-ops@pve!ops`) with the role below | The same Windows account, or another one in *Hyper-V Administrators* | **Turn on VM actions** reuses the same SSH login |
| **What it adds** | Power, restart, hard power off and reset, suspend, snapshots (create with memory or quiesce, revert, delete, delete all), memory, CPU, disk grow and add, network cards, ISO and CD, template and clone, edit (rename, notes, cores, hot-add, detach disk, unregister, delete), Show screen | Start, shut down, restart, hard power off and reset, snapshots (create, roll back, delete), CPU, memory, disk grow, clone from a template | Power on, shut down, restart, power off, reset, save, checkpoints (create, revert, delete, delete all), CPU, startup memory, disk grow (the last four need the VM off) | Power on, shut down, restart, power off, reset, pause, snapshots (create, revert, delete) |
| **Needs root or SSH** | No (the ESXi API only) | Only Community Scripts: an SSH login as **root** on the Proxmox host. The API token cannot run a shell | No (WinRM) | Always SSH. The host key is pinned on the first connection and a changed key is refused |
| **Not built** | vSwitch or port group editing, reservations, limits and shares | Add a disk, move a network card, console picture, first-boot hostname or IP on a clone | Cloning, adding a disk or network card, console picture | CPU, memory or disk edits, cloning, a CPU percentage per VM |
| **Tested on** | VMware's simulator; read side and Show screen also on a real host. The privilege lists are from VMware's documentation | Mocked answers only, never a real Proxmox | A fake WinRM only | A fake SSH host only |

## Rules that apply to every action
- **Typed name:** each action asks you to type the VM's name (clone: the new name). Two VMs with the same name are refused.
- **LAN only:** every action is refused when the request comes from outside the LAN, except restart, power on, shut down and snapshot create, which also work through the remote path. Networking, Health and the other host pictures are LAN only too. A read-only viewer login cannot use any of them.
- **Audit log:** every action and every refusal is written to the audit log (Menu, Audit log) without any password.
- **Player-gated VMs:** names matching `TETHER_PLAYER_GATE` get extra checks and a safety snapshot first ([hypervisors.md](hypervisors.md)). Off when empty.
- **Third-party code:** Community Scripts run a script from the pinned official Proxmox VE Community Scripts repository as root over SSH. Every run is in the audit log.

## ESXi privileges, by release

The `tether-ops` role on an ESXi host (made by `tools/esxi-ops-setup.sh`) needs these privileges. Each release lists what it added. Nothing here was run on a real host unless the release notes say so.

| Tether | Feature | Extra privilege |
|---|---|---|
| 0.2.71 | Network card connect or disconnect, add a card | none new: `VirtualMachine.Config.EditDevice`, `VirtualMachine.Config.AddRemoveDevice`, `Network.Assign` are already in the role |
| 0.2.71 | Networking picture (read only) | none: the read login (`System.Read`) is enough |
| 0.2.72 | Put an ISO in a VM's CD drive, eject it, add a CD drive | `VirtualMachine.Interact.SetCDMedia`, `VirtualMachine.Interact.DeviceConnection`, `Datastore.Browse` (plus `VirtualMachine.Config.AddRemoveDevice` and `EditDevice`, already there) |
| 0.2.72 | List ISO files; upload an ISO | `Datastore.Browse`, `Datastore.FileManagement` |
| 0.2.72 | Turn a VM into a template and back | `VirtualMachine.Provisioning.MarkAsTemplate`, `VirtualMachine.Provisioning.MarkAsVM`, `Resource.AssignVMToPool` |
| 0.2.72 | Clone with hostname/IP, or from a normal VM | `VirtualMachine.Provisioning.Customize`, `VirtualMachine.Provisioning.ReadCustSpecs` on top of the existing clone privileges (`CLONE=1`) |
| 0.2.75 | Snapshot create (with memory or quiesce), Delete all, Suspend, Revert | `VirtualMachine.State.CreateSnapshot`, `VirtualMachine.State.RemoveSnapshot`, `VirtualMachine.Interact.Suspend`; Revert needs `VirtualMachine.State.RevertToSnapshot` |
| 0.2.76 | Health tab | none: the read login is enough |
| 0.2.77 | Rename, notes | `VirtualMachine.Config.Rename`, `VirtualMachine.Config.Annotation` |
| 0.2.77 | Cores per socket, hot-add | `VirtualMachine.Config.CPUCount`, `VirtualMachine.Config.Settings` |
| 0.2.77 | Detach a disk; remove from the list; delete | `VirtualMachine.Config.RemoveDisk`; `VirtualMachine.Inventory.Unregister`; `VirtualMachine.Inventory.Delete` |

### Adding them to a role that already exists

`tools/esxi-ops-setup.sh` makes the role new. On a host where `tether-ops` already exists, add the missing privileges with an admin login (the exact privilege ids above, every release up to yours):

    export GOVC_URL=esx.example.org GOVC_USERNAME=root GOVC_PASSWORD=... GOVC_INSECURE=1
    govc role.update -a tether-ops PRIVILEGE [PRIVILEGE ...]

`-a` adds to the role and keeps what it has. Listing ISO files uses the `tether-ops` login (it needs `Datastore.Browse`), not the read-only login.

## Proxmox (0.2.68 and 0.2.78)

- Read-only token: role **PVEAuditor** on `/`, token permission (not user permission), propagate. Enough for Node status, Networks, Task log and the Backups page.
- VM actions token: `VM.Audit`, `VM.PowerMgmt`, `VM.Snapshot`, `VM.Snapshot.Rollback`, `VM.Config.CPU`, `VM.Config.Memory`, `VM.Config.Disk`, `Sys.Audit`, `Datastore.Audit`.
- Clone from a template adds `VM.Clone` on the template, `VM.Allocate` on `/vms` and `Datastore.AllocateSpace` on the target storage (PVEVMAdmin plus PVEDatastoreUser covers it).
- Community Scripts: an SSH login as root, saved on the Community Scripts page.

## Hyper-V (0.2.79)

The account must be in the local *Hyper-V Administrators* group on the host (and *Remote Management Users*, WinRM over HTTPS on port 5986). Names are passed to PowerShell as data and matched exactly.

## KVM / libvirt (0.2.80)

An SSH login for a user in the `libvirt` group (or root). Tether runs only `virsh -c qemu:///system` with `list`, `dominfo`, `domstate`, `nodeinfo`, `snapshot-*` and the power commands, and only on VM or snapshot names that match a safe pattern and that virsh itself lists.
