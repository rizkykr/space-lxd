# 🚀 Space LXD Dashboard

[![Go Version](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go)](https://golang.org)
[![React](https://img.shields.io/badge/React-19-61DAFB?style=flat&logo=react)](https://react.dev)
[![LXD](https://img.shields.io/badge/LXD-Container-832561?style=flat&logo=canonical)](https://ubuntu.com/lxd)
[![License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Space LXD Dashboard** is a modern, fast, and secure web platform for managing and orchestrating **multi-node LXD/Incus containers and VMs**. It is designed for developers and engineers who run their own servers — including servers **without a public IP** — and want to split them into isolated, remotely-managed LXD instances from a single central dashboard.

---

## ✨ Key Features

- 🌐 **Multi-Node Orchestration**: Connect a Master control plane with any number of Worker nodes over secure, outbound Agent WebSockets.
- 🔗 **Hybrid Plug-and-Play Connectivity**: Every host, LXD container, and the dashboard can reach each other over **public IP, LAN, Tailscale, or a custom domain** — the agent automatically probes and picks the reachable path. No public IP is required (Tailscale handles NAT traversal).
- 🧙 **6-Step LXD Creation Wizard**:
  - Node server selection & auto-slug name.
  - OS image picker populated from LXD’s `ubuntu:` and `images:` catalogs. Choose a published release, Ubuntu’s latest LTS alias, or a custom remote alias. The list is filtered by container or VM.
  - Hardware specs (RAM, CPU cores, storage quota) with presets & custom inputs, plus **storage pool** and **network bridge** selection.
  - Auto-injection of SSH public keys into `/root/.ssh/authorized_keys`.
  - Cloud-Init app templates (Docker, Nginx, Node.js + PM2, Python).
  - **Advanced options**: security nesting, privileged mode, memory swap toggle, and CPU allowance.
- 📡 **100% Realtime Data Pipeline**: live per-line streaming of host commands (`lxc image copy`, `lxc launch`, `lxc exec`) to the web terminal via `ReadableStream`, plus realtime cluster state pushed over WebSocket.
- 💻 **Embedded Web Terminal (xterm.js)**: interactive shell access from the browser — no external SSH client required.
- 📸 **Snapshot & Schedule Management**: manual and cron-based automatic snapshots with retention and one-click restore.
- 🌍 **Global Timezone Inheritance**: host timezone is synced to every LXD container automatically.
- 🔐 **JWT Authentication (REST + WebSocket)**: every API endpoint and terminal WebSocket is protected; unauthenticated requests are rejected with `401`.
- 🛡️ **Master URL & Domain Verification**: realtime detection of domain mismatch for dashboard access security.
- ⚠️ **Shadcn Danger Dialogs**: confirm destructive actions by typing the instance name.

---

## 🚀 Quick Start (One-Line Install)

Run the following on a Linux server with systemd and a working LXD installation path, such as Ubuntu 22.04 with the LXD snap:

```bash
curl -fsSL https://raw.githubusercontent.com/rizkykr/space-lxd/main/install.sh | sudo bash
```

Host requirements include systemd, a compatible LXD daemon and kernel, and working DNS. When your distribution has no automatic LXD installation path, install LXD using its supported method first. Guest OS availability depends on the image catalog, CPU architecture, and instance type.

The installer performs these steps:
1. Detects your distro and installs the **LXD daemon**: on Ubuntu 22.04+ the daemon is the `lxd` snap (installed through the `lxd-installer` wrapper), on Debian and other distros it is the native `lxd` package (`apt` / `dnf` / `yum` / `pacman` / `apk` / `zypper`). The installer verifies the daemon actually answers before continuing.
2. Auto-configures LXD with **best-performance defaults**: ZFS storage pool (fallback LVM-thin, then dir), ZFS compression, no swap thrashing, and a managed NAT bridge with a unique subnet to avoid cross-node collisions. If the host already owns port 53, the bridge falls back to DHCP-only mode (dnsmasq DNS listener disabled) so installation still completes.
3. Creates a dedicated system user `space-lxd` (home: `/var/lib/space-lxd`) with an auto-generated SSH key pair.
4. Builds the master, worker agent, and UI from the Space LXD source and installs them under `/opt/space-lxd`.
5. Configures and enables the Systemd service `lxd-manager-master` under the `space-lxd` user.
6. Installs the interactive CLI command `space-lxd` at `/usr/local/bin/space-lxd`.

The installer shows live progress in a terminal and plain status lines when redirected. After verifying the service, it prints the dashboard URL, installed commit, and useful paths. A fresh installation also prints the generated `admin` password. Save it when it appears. Reinstalling keeps existing accounts and the database at `/var/lib/space-lxd/lxd-manager.db`. Build and startup details go to a root-only log under `/var/log`. Use `sudo bash -s -- --verbose` on the receiving side of the install pipe to see live build output. The default dashboard uses HTTP on port 9090. Use a private network or an HTTPS reverse proxy for login.

If an Ubuntu guest reports `Temporary failure resolving`, renew its DHCP lease after updating the host bridge. Check resolution before installing packages:

```bash
getent hosts archive.ubuntu.com security.ubuntu.com
apt-get -o APT::Update::Error-Mode=any update
apt-cache policy speedtest-cli
```

If DNS works and APT still shows no candidate for `speedtest-cli`, check that the Ubuntu `universe` component is enabled.

> 💡 **No public IP? No problem.** Install [Tailscale](https://tailscale.com) on each host (`curl -fsSL https://tailscale.com/install.sh | sh && sudo tailscale up`) and access the dashboard at `https://master.ts.net:9090` (or add a MagicDNS cert via `sudo tailscale cert`). The join script auto-detects Tailscale and wires everything together.

### Dashboard security and telemetry

- The browser uses a host-only `HttpOnly`, `SameSite=Strict` cookie for REST and dashboard or terminal WebSockets. Existing browser users sign in again after the upgrade. `POST /api/auth/login` sets the cookie and returns the user. Integrations using the login response to obtain a Bearer token need to migrate. Worker enrollment retains its separate credentials.
- Enable HTTPS for access outside a trusted network. A TLS-terminating reverse proxy must preserve the public `Host` and forward WebSocket upgrades. The browser sends the HTTPS origin when signing in, so the master can mark the cookie `Secure` behind that proxy.
- The dashboard enforces Trusted Types in supporting browsers and sends CSP violations to `/api/csp-report`. The master limits report volume and logs the policy directive without logging URLs, snippets or other report fields. See `journalctl -u lxd-manager-master` for these messages. Reporting API delivery requires a trustworthy browser context such as HTTPS or localhost.
- Instance CPU and network rates use two LXD counter samples shared through the cluster snapshot. A warm snapshot can show all four charts immediately. A newly started instance waits for a second valid sample. Instance charts share the dashboard WebSocket.
- Host CPU usage is measured between two polls (from `/proc/stat` deltas), not since boot, so the dashboard reflects recent load. The first sample after startup shows the since-boot average until a second poll lands.

---

### Running a node on Proxmox

Use a Linux VM to run LXD without nested container UID/GID delegation. If the VM will also host LXD virtual machines, its Proxmox CPU and KVM configuration must expose virtualization to the guest.

A Proxmox CT needs nesting enabled and enough non-root user and group IDs delegated by the Proxmox host to run unprivileged child containers. A standard 65,536-ID map has only 65,535 IDs available after excluding the CT's root. On Ubuntu CTs with `/dev/fuse` enabled, the installer and worker join prepare `squashfuse` when needed for Snap. UID/GID delegation remains a Proxmox host setting. If LXD runs as a Snap, changing subordinate IDs inside the guest does not change Snap's ID allocation.

See the [LXD ID mapping documentation](https://canonical.com/lxd/docs/latest/userns-idmap/) and [Proxmox container documentation](https://github.com/proxmox/pve-docs/blob/master/pct.adoc).

### Dashboard updates on managed hosts

New managed installations and upgrades configure both CLI and web updates automatically. Use **Avatar → System Update** in the dashboard or run `sudo space-lxd update` on the master. An older managed master without the web updater gets it on its next CLI upgrade. The dashboard service can start only the dedicated update unit, which runs the same managed upgrade and reports progress across a master restart. Inspect its logs with `sudo journalctl -u space-lxd-update.service -n 100`.

Master upgrades from the dashboard and CLI now trigger worker agent updates over the existing authenticated WebSocket connection. Workers verify the target revision and SHA-256, restart the agent service, and retry after reconnect if an update fails.

### Updating an existing worker

Existing workers need a one-time bootstrap because their old agent has no updater. Copy the matching worker binary and upgrade script from the master over trusted SSH, then run the script as root. This preserves the node registration and installs the restricted update helper; later master updates are automatic.

```sh
scp SSH_USER@MASTER:/opt/space-lxd/bin/lxd-manager-agent-linux-amd64 \
    SSH_USER@MASTER:/opt/space-lxd/scripts/upgrade-agent.sh .
sudo bash ./upgrade-agent.sh ./lxd-manager-agent-linux-amd64
```

For ARM64 workers, copy `lxd-manager-agent-linux-arm64` instead. The upgrade restarts only the agent service and preserves its registration. Check **Node details → Agent revision** after the worker reconnects. A worker running an older agent may still report CPU and RAM while its instance uptime is unavailable.

## 🔗 Adding Worker Nodes (Hybrid Multi-Node Cluster)

To add a new Worker node, open the dashboard (`Node Servers` → `Add Node`) to get a Join Command / Token, then run the command on the worker as `sudo`:

```bash
curl -sSL http://<MASTER_IP>:9090/join.sh | sudo bash -s -- --master http://<MASTER_IP>:9090 --token <JOIN_TOKEN> --name "Worker-01"
```

The join script will:
1. Install LXD natively (distro auto-detected) and configure the storage pool + bridge.
2. Optionally auto-install **Tailscale** and guide you through a one-time `sudo tailscale up`.
3. **Auto-probe all reachable Master endpoints** (public IP, LAN, Tailscale, or domain) and register through whichever works.
4. Auto-fill each node's `custom_ip_domain` with its Tailscale hostname/IP so the Master can reach it over the mesh (SSH fallback, uninstall, etc.).
5. Create the `space-lxd` user + SSH key, download the agent binary, and install the `lxd-manager-agent` Systemd service.

The agent keeps **all Master endpoints** and automatically reconnects through whichever is reachable when your network changes.

---

## 💻 Interactive Terminal CLI (`space-lxd`)

Space LXD Dashboard ships an interactive CLI menu, available anywhere on the terminal:

```bash
# Open the interactive CLI menu
sudo space-lxd

# Direct commands:
space-lxd help           # List available commands
space-lxd info           # Dashboard URL, master status, and login status
sudo space-lxd status    # Health check of services & API port
sudo space-lxd start     # Start the Master service
sudo space-lxd stop      # Stop the service
sudo space-lxd restart   # Restart the service
sudo space-lxd list      # List active LXD containers
sudo space-lxd shell web # Open a shell in the web instance
sudo space-lxd create web ubuntu:lts
sudo space-lxd logs      # Show the last 50 master log entries
sudo space-lxd logs -f   # Follow master logs live
sudo space-lxd rebuild   # Rebuild React UI & Go binaries
sudo space-lxd update    # Auto-update from GitHub
sudo space-lxd uninstall # Clean uninstall (local server or cluster-wide)
```

The CLI service commands use systemd. For a manual development checkout, use the scripts below to run the application directly.

---

## 🛠️ Development & Manual Build from Source

*These steps are only needed if you want to modify or recompile the source manually.*

### Prerequisites
- **Linux OS** (Ubuntu 22.04 / 24.04 recommended, but any of the supported distros work)
- **LXD daemon** (installed via `install.sh` automatically, or manually)
- **Go 1.27+** & **Node.js 20+ / npm** (only for manual build)

### Build & Run

```bash
git clone https://github.com/rizkykr/space-lxd.git
cd space-lxd

# Build frontend UI & Go binaries
./scripts/build.sh

# Run the Master control plane
PORT=9090 ./bin/lxd-manager-master
```

---

## 📜 Utility Scripts Reference

| Script | Description |
| :--- | :--- |
| `./install.sh` | One-line automated installer (distro detection, native LXD, ZFS/LVM/bridge config, Systemd). |
| `./scripts/join.sh` | Worker node registration & agent setup (auto-probe Master endpoints, Tailscale-aware). |
| `./scripts/space-lxd-cli.sh` | Engine behind the interactive `space-lxd` CLI. |
| `./scripts/build.sh` | Compiles the React UI (`npm run build`) and Go binaries. |
| `./scripts/start.sh` | Starts the Master service (Systemd or background). |
| `./scripts/stop.sh` | Stops the Master & Worker Agent processes. |
| `./scripts/status.sh` | Checks process status, port 9090, and the Systemd service. |
| `./scripts/uninstall.sh` | Removes the installation (local server or cluster-wide across nodes). |

---

## 🏗️ System Architecture

```
 ┌───────────────────────────────────────────────────────────┐
 │              Space LXD Master Dashboard                   │
 │          (Go HTTP Server + React Web UI)                  │
 │   • JWT auth middleware (REST + WebSocket)                │
 │   • Realtime cluster snapshot broadcaster (WebSocket)     │
 └──────────────────────────────┬────────────────────────────┘
                                │ WebSocket (RPC / Status / Terminal)
       ┌────────────────────────┼────────────────────────┐
       ▼                        ▼                        ▼
  ┌───────────┐            ┌───────────┐            ┌───────────┐
  │  Local    │            │  Worker-1 │            │  Worker-2 │
  │  Master   │            │  Agent    │            │  Agent    │
  └─────┬─────┘            └─────┬─────┘            └─────┬─────┘
        │ (lxc socket)           │ (lxc socket)           │ (lxc socket)
  ┌─────▼─────┐            ┌─────▼─────┐            ┌─────▼─────┐
  │ LXD Host  │            │ LXD Host  │            │ LXD Host  │
  └───────────┘            └───────────┘            └───────────┘
        └─────────────── Hybrid Mesh (Public IP / LAN / Tailscale) ───────┘
```

### Connectivity model

- **Master ↔ Worker**: secure outbound Agent WebSockets. Workers never need inbound ports, so they work behind NAT/CGNAT.
- **Hybrid reachability**: the Master advertises every endpoint it believes it is reachable at (configured domain, Tailscale MagicDNS hostname/IP, and all local IPv4). Join scripts and agents probe them and use whichever path works — public IP, LAN, or Tailscale.
- **Container ↔ container / remote host access**: install Tailscale on each host to form a private mesh with NAT traversal; containers behind `lxdbr0` become reachable across nodes, and the dashboard's host terminals work remotely without any public exposure.

---

## ⚙️ Configuration & Database

Configuration is stored automatically in a SQLite database (`lxd-manager.db`):

- **Master Public Endpoint URL**: set from the Settings page (`/settings`) — used for domain verification and join command generation.
- **Default Timezone**: inherited by every new LXD container.
- **Default Resources**: default RAM, CPU, and storage presets for the creation wizard.

Environment variables (optional, with sensible auto-detection):

| Variable | Default | Notes |
| :-- | :-- | :-- |
| `PORT` | `9090` | Master HTTP port. |
| `DB_PATH` | `lxd-manager.db` | SQLite database path. |
| `DB_BACKUP_DIR` | `backups` | Directory for automatic daily SQLite backups (keeps the last 7). |
| `JWT_SECRET` | generated fallback | **Set a strong secret in production.** |
| `LXD_SOCKET` | auto-detected | Snap (`/var/snap/lxd/...`), native LXD (`/var/lib/lxd/...`), or Incus (`/var/lib/incus/...`). |
| `MASTER_PUBLIC_URL` | auto | Public URL / domain for join commands. |
| `MASTER_URL` (agent) | `http://localhost:9090` | Comma-separated list of Master endpoints the agent should try. |

---

## 📄 License

This project is released under the **MIT License**.
