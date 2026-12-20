<p align="center"><img src="docs/logo.png" alt="Tether" width="96"></p>

# Tether

A simple dashboard that shows all your computers and virtual machines on one web page, with live numbers and a way to run a command on any of them.

## What Tether is, and is not
**Tether is** a small program you run on one computer (the **server**) plus an even smaller program you put on each computer you want to watch (an **agent**). You open the server's web page in a browser and see, for every machine: online or offline, CPU, memory and disk use, history charts for 30 days, hardware and software details, and a Commands tab to run a command on it. It also lists the VMs on your Proxmox, ESXi, Hyper-V or KVM (libvirt) hosts and, if you add a second login, can start, stop, snapshot and change them on all four (every action asks for the VM's typed name and is logged; [what each login can do](docs/hypervisor-privileges.md)), runs Proxmox Community Scripts, shows waiting updates and installs them (Linux and Windows), shows Veeam backup results, groups machines by colour, and sends alerts to Telegram, ntfy, Discord, Slack, Teams, email or any webhook (machine offline, disk full, service down, certificate expiring, backup too old). Sign-in always needs a code from your phone; an optional read-only viewer login can look but not touch.

**Tether is not** a remote-desktop program (it can open [RustDesk](docs/optional.md#rustdesk) for you if you run RustDesk yourself), not a full patch-management system (it installs waiting updates on a weekly schedule you set on the Updates page, but has no approval workflow), not a cloud service, and not made for many users or for the open internet without HTTPS. It is early software: it runs every day on one site, a fresh build from these docs was tested on Windows (server plus one agent), and the hypervisor actions have been tried on a VMware simulator only, and Proxmox, Hyper-V and KVM support has not been tried on a real host yet. Expect rough edges and please report them.

## The picture
    Your browser  ---->  Tether SERVER  <----  AGENT on machine 1 (Linux)
    (dashboard)          (one computer;        AGENT on machine 2 (Windows)
                          keeps data in         AGENT on machine 3 ...
                          its data folder)

    Agents connect OUT to the server. The server never connects in,
    so the machines you watch open no ports.

    Optional: RustDesk (your own RustDesk server + clients). Tether only shows a
    "Remote" button on a machine card that opens the RustDesk app on YOUR computer.
    Tether does not carry any remote-desktop traffic.

## The pages
The top bar has four sections: **Monitor** (Overview, Endpoints, Alerts), **Infrastructure** (Hosts, Storage, Network), **Maintain** (Updates, Backups, Scripts, Automations) and **Reference** (Knowledge, Links).

| Page | What it does |
|---|---|
| **Overview** | One picture of everything: health, hosts, VMs and machines as cards you can arrange, with what needs attention. |
| **Endpoints** | Every machine with an agent: live numbers, groups, commands, patching, drives. |
| **Storage** | A NAS (Synology, TrueNAS, any SNMP device, a Linux host): drives, volumes, shared folders, packages. Read-only. [storage.md](docs/storage.md) |
| **Network** | UniFi or OPNsense: devices, internet, clients. Read-only. [network.md](docs/network.md) |
| **Updates** | Waiting updates on all machines, install now or on a weekly schedule. |
| **Hosts** | Proxmox, ESXi, Hyper-V or KVM and their VMs, with tabs per host type (VMs, Health, Storage, Networks, Task log, Community Scripts) and optional VM actions. [hypervisors.md](docs/hypervisors.md), [what each login can do](docs/hypervisor-privileges.md) |
| **Knowledge** | Your own notes per VM, app, network or backup. |
| **Alerts** | What is firing, dismiss or bring back, and where notifications go ([optional.md](docs/optional.md)). |
| **Automations** | Flow canvas: a trigger, then steps (run a script, notify, wait, if) wired together. [using.md](docs/using.md#automations) |
| **Scripts** | A library of commands to run on one or many machines. |
| **Menu** | Audit log, API tokens, About (version and **Update now** on the Docker install), Themes, Credentials, Settings, Change password. |

## Pick your install
Do the **server** first (once), then the **agents** (one per machine). Each guide lists what you need, the exact commands, what you should see, and fixes for common problems.

| I want to... | Guide |
|---|---|
| **Start from a Proxmox host** (server VM, agents, Proxmox VMs) | [docs/install/proxmox-quickstart.md](docs/install/proxmox-quickstart.md) |
| Run the server, with Docker (easiest) | [docs/install/server-docker.md](docs/install/server-docker.md) |
| Run the server, without Docker | [docs/install/server-no-docker.md](docs/install/server-no-docker.md) |
| Sign in the first time and get the enrol token (install command) | [docs/install/first-sign-in.md](docs/install/first-sign-in.md) |
| Watch a Linux machine or LXC (64-bit Intel/AMD or ARM, systemd) | [docs/install/agent-linux.md](docs/install/agent-linux.md) |
| Watch a Windows PC or server (64-bit) | [docs/install/agent-windows.md](docs/install/agent-windows.md) |
| Machines with no agent (Alpine, 32-bit ARM, macOS, BSD/TrueNAS CORE, appliances) | [agent-linux.md](docs/install/agent-linux.md#machines-the-agent-does-not-run-on): watch them through the hypervisor |
| See and control the VMs on Proxmox, ESXi, Hyper-V or KVM | [docs/hypervisors.md](docs/hypervisors.md) |
| Groups, short install line, /setup, hide a drive, patching, viewer login | [docs/using.md](docs/using.md) |
| Notification channels, Veeam, RustDesk, Homepage (all optional) | [docs/optional.md](docs/optional.md) |
| HTTPS behind a reverse proxy | [docs/https-npm.md](docs/https-npm.md) |
| Upgrade the server | [docs/install/upgrade-server.md](docs/install/upgrade-server.md) |
| Upgrade the agents (usually automatic) | [docs/install/upgrade-agents.md](docs/install/upgrade-agents.md) |
| Remove an agent or the server | [docs/install/uninstall.md](docs/install/uninstall.md) |
| Know which file is settings, and what to back up | [docs/configuration.md](docs/configuration.md) |

## Words used in these docs
| Word | Meaning |
|---|---|
| **Server** | The one Tether program that shows the dashboard and stores everything. Runs on one computer. |
| **Agent** | The small Tether program on each machine you watch. It reports to the server. |
| **Machine** | A computer or VM that has an agent and appears as a card on the dashboard. |
| **Enrol** | Joining a machine to the server for the first time. |
| **Enrol token** | A one-time password that lets one new machine (or, for a "batch" token, several) enrol. The dashboard builds the install command with the token inside; it works for 1 hour (batch: 24 hours) and is shown once. |
| **API token** | A long-lived key, created under Menu, API tokens, that lets a program (not a person) list machines and run commands. Not the same as an enrol token. |
| **Status key** | `TETHER_API_KEY` in `.env`: a password for one read-only page that gives machine counts to dashboard tiles. Optional. |
| **Command** | A line you run on a machine from its Commands tab (or with an API token). It runs with the agent's rights: root on Linux, Local System on Windows. |
| **Remote** | The button that opens RustDesk to a machine. Needs your own RustDesk setup; optional. |
| **Data folder** | The `data/` folder holding everything the server stores. Back it up. |
| **`.env`** | Your server settings file. Not code; never committed. Template: `.env.example`. |

## Which file is config and which is code
Yours (never touched by an upgrade, never in git): `.env`, the `data/` folder, and `tether-agent.json` beside each agent. Everything else is code and is replaced by an upgrade. Details and backup steps: [docs/configuration.md](docs/configuration.md).

## More
- [CHANGELOG.md](CHANGELOG.md): what changed in each version.
- [docs/shipping-changes.md](docs/shipping-changes.md): how to ship a change (program, one-time migration, scripts) to agents already in the field, and roll back.
- [docs/api-commands.md](docs/api-commands.md): run commands from a script with an API token.
- [docs/maintainers.md](docs/maintainers.md) and [docs/design.md](docs/design.md): for people changing the code.
