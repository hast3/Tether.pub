# Using the dashboard: the everyday features

## Adding machines, three ways
| Way | When | How |
|---|---|---|
| **Download agent** (Endpoints page) | Normal | Linux: a command with a one-time token. Windows: a downloaded installer. [agent-linux](install/agent-linux.md), [agent-windows](install/agent-windows.md) |
| **Short line, LAN only** | Typing on a console with no copy-paste | Linux `curl -fsS http://<server>:<port>/i \| sudo sh`, Windows (admin PowerShell) `irm http://<server>:<port>/i.ps1 \| iex`. Each call makes a single-use token that lasts 10 minutes. Refused from outside the LAN; behind a proxy it needs `TETHER_TRUSTED_PROXIES`. |
| **Shared installer** `/setup` | Many PCs at once | Switch it on on the Endpoints page. Anyone on the network can open `http://<server>:<port>/setup` and download one installer (or copy a Linux line) that works for many machines. Switch it off when done: the key is revoked. |

All three use `TETHER_PUBLIC_URL` as the server address if it is set ([configuration](configuration.md)).

## Groups
Endpoints page, **Groups**: name a group, pick one of 8 colours, tick its machines (or tick groups on a machine's page). The Endpoints page is laid out by group. A group can be the target of "Run on several machines" and of Automations.

## Hide a drive
Each drive on a machine card has a small **Hide** button (for example a system drive you do not care about). Hidden drives drop out of low-space alerts and the needs-attention count. "show hidden drives" on the card brings them back.

## Exclude from backups
A machine's Backups tab, **Exclude from backups**: no backup dot, no backup lines, no backup alerts for that machine. For machines no backup job covers.

## Alerts for one machine
Open a machine's Alerts tab (or its pop-out on the Overview) to switch any of the four alert rules off for that machine and set its own limits (offline minutes, disk percent, days out of date); leave a box empty to use the standard limit. "This machine is often off (laptop)" turns the offline alert off and makes the machine show as grey "Off (as usual)" on the Overview, never as a problem. Choices are saved per machine; machines you do not touch keep the standard limits.

Each machine has a type (laptop, tablet, desktop, VM, server) shown as an icon. The agent detects it; to correct it, open the machine and use the Type box (Automatic goes back to the detected type). Machines can be filtered by type on the Endpoints page. For a laptop or tablet a one-line suggestion offers the "often off" alert preset.

## Patching
A machine's **Patching** tab lists waiting updates (checked every 6 hours, or **Check now**), with security updates marked. **Install security** or **Install all** installs them. Linux: apt, dnf, yum, zypper and pacman. Windows: Windows Update. Machines named under Settings, "Never run commands on these machines", are never patched from Tether. **Ignore update warnings** on the tab silences a machine you never plan to update.

To update every machine at once, open **Maintain > Updates** and press **Update all machines**: pick **Security updates only** or **All updates**, check the list, then **Install on N machines**. Nothing restarts; restart is a separate button.

## Read-only viewer login
For someone who may look but not touch: they can open every page but cannot run commands, patch, power, change settings, or see credentials, tokens or command output. Create or reset it on the server:

    sudo docker compose exec tether /app/tether-server --data /data --setup-viewer

It prints the viewer's password and a two-step sign-in key to add to their authenticator app.

## Hypervisors and VM icons
The Hosts tab shows Proxmox, ESXi, Hyper-V and KVM (libvirt) hosts and their VMs, read-only ([hypervisors.md](hypervisors.md)), with tabs per host type (for example Health, Storage, Networks, Task log, Community Scripts). On all four types an optional second login ("Turn on VM actions") adds power, snapshot and edit actions, also as small icons on the matching machine card on ESXi and Proxmox. Each action asks for the VM's typed name and is logged. What each login can and cannot do: [hypervisor-privileges.md](hypervisor-privileges.md).

## Automations
Automations are flows: open one to get a canvas. Add steps from the list on the left (Triggers, Actions, Logic: Schedule, Manual button, Run script, Notify, Wait, If, and steps for services, Docker containers and machine power), drag from a step's dot to the next to wire them, Save. **Notify** sends to one channel, several, or all. **Test** shows scripts as "would run" and sends notifications marked [TEST]; **Run now** really runs. Every script still goes through the normal run path (never-run list, rate limit, audit). A flow that starts itself more than 5 times an hour turns itself off and alerts.

## First sign-in and two-step sign-in
Required for every login, no way to skip it. Lost the phone: see [first-sign-in.md](install/first-sign-in.md), Troubleshooting.
