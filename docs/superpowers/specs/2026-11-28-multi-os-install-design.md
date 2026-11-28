# Space LXD — Multi-OS Install / Join / Agent Hardening

**Date:** 2026-11-28
**Status:** Proposed (awaiting approval)
**Scope:** install.sh, scripts/join.sh, cmd/agent, pkg/lxd, pkg/updater, cmd/master, pkg/config, CI, installer tests, README

## Intent

`install.sh` must turn a fresh server into a **running** Space LXD control plane
in one command, and `scripts/join.sh` must turn a fresh worker into a
**registered, working** cluster member in one command — without the operator
discovering broken assumptions halfway through.

Today the installers only work by accident on the machine where they were
developed, and the multi-node flow cannot work at all on a fresh install.

## Why (current state, verified)

1. **`install.sh` never installs the application.** The block that built the Go
   binaries, wrote the systemd unit, installed the sudoers file and the CLI was
   removed in commit `49fb555`. The installer ends after LXD + Node + Go + the
   service user. On a fresh server:
   - no dashboard (`lxd-manager-master.service` never exists),
   - `GET /join.sh` → 404 (`cmd/master/main.go:1783` reads `./scripts/join.sh`
     relative to the working directory),
   - `GET /downloads/lxd-manager-agent` → 404 (reads `bin/lxd-manager-agent`),
   - so **a worker can never join** a freshly installed master.
   The README still claims the installer does all of this.
2. **No release pipeline.** `.github/workflows/` does not exist → every server
   builds from source (Go + Node + `npm ci` + `go build`): slow, large, and it
   fails whenever npm registry or the Go proxy is unreachable.
3. **The Go installer is destructive and unverified.** Hardcodes `go1.27.4`, runs
   `rm -rf /usr/local/go` (deleting a working Go install), never verifies the
   tarball checksum, falls back to `go1.22` (cannot even build this module —
   `go.mod` requires go 1.27.4).
4. **The agent is installed unverified and non-atomically** (`join.sh:429-439`:
   `curl -o /usr/local/bin/lxd-manager-agent` → a truncated download leaves a
   broken binary that is still `chmod +x`-ed and started). The master serves the
   binary it was built as — an arm64 worker gets an amd64 binary → `exec format
   error`.
5. **OS assumptions are inconsistent and partly impossible.**
   - `install.sh` handles apt/dnf/yum only; `join.sh` handles
     apt/dnf/yum/pacman/apk/zypper. Both assume `useradd`, systemd and
     `/etc/sysctl.conf`.
   - **RHEL family has no LXD daemon package at all**: verified against the
     EPEL 8 and EPEL 9 primary indexes — no `lxd`, only `lxcfs`/`snapd`; the
     official Incus repository (Zabbly) publishes Debian/Ubuntu suites only;
     Fedora ships **Incus**, not LXD (`rpms/lxd` has no branches, `rpms/incus`
     has f41-f45).
6. **The dashboard's update path assumes a git checkout** (`updater.ApplyUpdate`
   does `git pull` + rebuild) and `CheckForUpdates` reports `v1.0.0` forever on
   a non-git deployment → the update button silently does nothing.
7. **Agent-side defects (audit of `cmd/agent`, `pkg/lxd`)** — P1:
   - terminal tunnels die instantly: `cmd/agent/main.go:235-236` defers
     `cancelTerm()` in a function that returns right after spawning the PTY →
     `exec.CommandContext` kills the shell (`:239-258`);
   - the self-healing watchdog is a no-op under the service user (it runs
     `systemctl restart` as `space-lxd`, the error is discarded → it logs
     "auto-restart" forever) and it picks the unit from the socket path prefix,
     so Incus or a fallback socket maps to a nonexistent unit;
   - the agent never replaces its own binary: it shells out to
     `sudo space-lxd update -y`, but the CLI is not installed on workers, needs
     a git checkout and needs passwordless sudo — and the RPC still answers
     `{"status":"ok"}`, so the UI reports a successful update that never
     happened;
   - the LXD socket is pinned at install time and never re-detected, so a
     daemon installed or started later is never found;
   - any RPC longer than 60 s kills the connection (read deadline vs inline
     handler) → image downloads and benchmarks drop the node mid-operation;
   - `join.sh` prints "✅ BERHASIL JOIN CLUSTER!" even when the unit never
     started.

## Goals

- G1: One command installs a **running, reachable** control plane.
- G2: One command registers a **working** worker node.
- G3: Installation is **fast** (prebuilt artifact, no toolchain needed) and
  **robust** (atomic writes, checksum verification, safe fallbacks).
- G4: The behaviour is **verified by tests** for every supported OS family and
  for the conditions seen in the field.
- G5: The installers stay honest — never report success for something that is
  not running.

## Non-goals

- Alpine/OpenRC, Arch, openSUSE (decided 2026-11-28): the installers fail
  **early with a clear message** instead of half-installing.
- Incus as a second daemon backend (the RHEL decision below covers RHEL
  without it).
- New dashboard features, cluster/HA features, UI redesign.
- Rewriting the Go application.

## Constraints

- `install.sh` and `join.sh` must keep working when piped:
  `curl ... | sudo bash` (no `BASH_SOURCE`, no relative paths).
- The master serves `/join.sh` and the agent binary to workers; both endpoints
  must work from the systemd service's working directory.
- The `space-lxd` service user owns the installation so the dashboard can
  update it without a second privileged path.
- Workers may only reach the master over plain HTTP on a LAN/Tailnet; the
  agent binary must be verifiable **without** TLS (checksum over the same
  channel — integrity against corruption, not against an active MITM; that is
  out of scope).

## Decisions taken with the requester (2026-11-28)

| Question | Decision |
|---|---|
| OS matrix | Debian/Ubuntu + RHEL family |
| Delivery | Hybrid: release artifact first, source build fallback |
| RHEL (no LXD package exists) | Install the **app** (dashboard/agent) and **skip the LXD daemon** with a loud warning; the node still joins the cluster as a management node, it just cannot host containers. |

## Approaches considered

### Delivery model

| Option | Trade-off |
|---|---|
| **A. Release artifact first, source build fallback (chosen)** | Fast (seconds), no Go/Node on the server. Needs a CI workflow that has never run here; the fallback covers the gap until the first release exists. |
| B. Release only | Fastest, but installation impossible without a published release (forks, private mirrors, air-gapped). |
| C. Build on the server (status quo) | No CI needed, but 5-15 min/server and fails on locked-down networks. |

### OS matrix

| Option | Trade-off |
|---|---|
| **A. Debian/Ubuntu (daemon + app) + RHEL family (app only) (chosen)** | Covers the realistic fleet; every target uses systemd. |
| B. + Arch/openSUSE | More package/path variants, little added value. |
| C. + Alpine | Different init system → different service model; large rework. |
| D. + Incus backend | Would cover Fedora, but not RHEL/Rocky/Alma (no Incus in EPEL). |

## Design

### 1. Deployment layout

```
/opt/space-lxd/                 # the application tree (owned by space-lxd)
  bin/lxd-manager-master
  bin/lxd-manager-agent
  web/dist/                     # built UI
  scripts/join.sh               # served to workers
  scripts/space-lxd-cli.sh
  scripts/{start,stop,status,uninstall}.sh
  scripts/build.sh              # marker for getRepoPath(); stub in release trees
  VERSION                       # installed version

/var/lib/space-lxd/             # persistent state (never swapped on upgrade)
  lxd-manager.db
  .jwt_secret                   # resolveJWTSecret puts it next to the DB
  backups/
```

The systemd unit sets `DB_PATH=/var/lib/space-lxd/lxd-manager.db` and
`DB_BACKUP_DIR=/var/lib/space-lxd/backups`, so node registrations, sessions
and the JWT secret survive every upgrade. **Upgrades swap per entry**
(`bin/`, `web/dist/`, `scripts/`, `VERSION`), never the whole tree — a whole
directory rename would take the database with it.

`getRepoPath()` already prefers `/opt/space-lxd` when `scripts/build.sh`
exists, so release trees ship a stub `build.sh` (prints "source deployment
only") to keep that detection working.

### 2. Release artifacts (CI)

New workflow `.github/workflows/release.yml`:
- trigger: tag `v*` → the **stable** release; pushes to `main` → the rolling
  **edge** release;
- build the UI with Node 22 (`npm ci && npm run build`);
- build `cmd/master` and `cmd/agent` with Go for `linux/amd64` and
  `linux/arm64`, `CGO_ENABLED=0`;
- publish **fixed asset names** (no version in the name, so the installer never
  needs the GitHub API, and no rate limit / api.github.com dependency):
  - `space-lxd-linux-amd64.tar.gz` + `space-lxd-linux-amd64.tar.gz.sha256`
  - `space-lxd-linux-arm64.tar.gz` + `space-lxd-linux-arm64.tar.gz.sha256`
  - `lxd-manager-agent-linux-amd64` + `.sha256`, `lxd-manager-agent-linux-arm64`
    + `.sha256` (standalone agent binaries for workers)
- the tarball contains the layout of §1; the checksum file is a **separate
  asset** (it cannot live inside the archive it authenticates);
- `latest` = stable channel, `edge` = rolling channel.

New workflow `.github/workflows/ci.yml`: on PR/push — `go build/vet/test`,
`npm run build`, `shellcheck` on all shell scripts, and the installer test
suites. This is what makes G4 enforceable in CI rather than by hand.

### 3. `install.sh` — new flow

```
detect_os_family (debian | rhel | unsupported)
  → unsupported → fail early with a clear message (G5)
preflight: root, systemd present, disk ≥ 5 GiB free, arch in {amd64,arm64}
service user space-lxd (+ `lxd` group, ssh key, /etc/lxd-manager/service-user.env)
install_lxd:
   debian family → Ubuntu 22.04+: snapd + lxd-installer; Ubuntu 20.04/Debian: apt lxd + lvm2
   rhel family   → no LXD package exists (verified EPEL 8/9) → skip the daemon
                   with a loud warning, continue with the app
configure_lxd (existing: pool, bridge fallbacks, profile devices) — skipped on rhel
install_application:
   1. release artifact:
        GET https://github.com/rizkykr/space-lxd/releases/latest/download/space-lxd-linux-<arch>.tar.gz
        (fallback channel: releases/download/edge/...)
        → download to a temp file → verify against the .sha256 asset
        → extract to a temp dir → per-entry swap into /opt/space-lxd
   2. fallback: source build
        → Go: version taken from go.mod, checksum from https://go.dev/dl/?mode=json
          (per-file sha256), installed to /usr/local/go WITHOUT deleting a
          working install first (extract to a temp dir, then swap)
        → Node: NodeSource setup_20.x for Debian/Ubuntu **and** RHEL
          (Vite 8 needs node ^20.19.0 || >=22.12.0)
        → git clone --depth 1 (or use the local checkout) → scripts/build.sh
install systemd unit for the master:
   User=space-lxd, WorkingDirectory=/opt/space-lxd,
   Environment=DB_PATH=/var/lib/space-lxd/lxd-manager.db,
   Environment=DB_BACKUP_DIR=/var/lib/space-lxd/backups,
   EnvironmentFile=-/etc/lxd-manager/master.env
install sudoers (narrow: only the systemctl calls the updater needs)
install CLI symlink /usr/local/bin/space-lxd → /opt/space-lxd/scripts/space-lxd-cli.sh
firewall: best-effort open 9090/tcp (ufw / firewall-cmd), log what was done
enable --now lxd-manager-master
final self-check: systemd active? HTTP /api/auth/status reachable?
                   LXD pool+bridge+profile OK (or explicitly "daemon skipped")?
```

Re-running the installer is idempotent: it upgrades the app tree in place and
keeps the existing pool, bridge, profile, database and JWT secret.

### 4. `scripts/join.sh` — new flow

```
arg parsing → root check
preflight: OS family supported? disk/RAM? already a cluster member?
           nested container (LXD-in-LXD) warning?
install LXD per family (same matrix as §3; rhel → skip daemon + warn)
wait for the LXD daemon to answer (wait loop; reused helper)
storage pool + bridge (existing fallbacks, including the DHCP-only bridge)
service user + ssh key + add to the `lxd` group (create the group if missing)
Tailscale: repo URL per distro ID (ubuntu | debian | rhel) — the current code
            uses the ubuntu repo for every apt distro, so Debian never gets it
register with the master (existing endpoint probing)
download the agent binary for THIS architecture
   → temp file → verify sha256 (master serves .sha256) → atomic rename → chmod
install systemd unit (User/Group=space-lxd, EnvironmentFile, Restart=always)
enable --now lxd-manager-agent → VERIFY it stays active, else exit non-zero
```

### 5. Master changes (Go)

- `handleServeJoinScript` uses `s.getRepoPath()` instead of `./scripts/join.sh`
  (fixes the 404 when started by systemd from another directory).
- `handleDownloadAgent` serves the binary **for the requested architecture**
  (`?arch=arm64`) and a matching `/downloads/lxd-manager-agent.sha256`.
- Both handlers use the release tree, so a release deployment serves workers
  correctly.

### 6. Updater changes (Go)

`updater.ApplyUpdate` currently does `git pull` + rebuild. New behaviour:
- deployment has `.git` → keep the git flow;
- otherwise → download the latest release artifact, verify `SHA256SUMS`,
  replace `bin/` + `web/dist/` per entry, write `VERSION`, restart the service.

`CheckForUpdates` compares the `VERSION` file with the latest release tag
(instead of the git SHA) on non-git deployments, so the dashboard reports the
real version and a real "update available".

`scripts/space-lxd-cli.sh`: `update` follows the same two paths; `rebuild`
prints a clear "source deployment only" message instead of failing obscurely.

### 7. Agent hardening (from the audit)

P1 — must fix:
1. Terminal tunnels: move the cancel into the goroutine (or drop the deferred
   cancel) so the PTY is not killed when the handler returns.
2. Watchdog: detect the unit from the running daemon (not from the socket path
   prefix), log the exec error, and skip the restart when not privileged
   instead of looping silently.
3. Self-update: implement it in-process — download to a temp file, verify the
   sha256, atomic `rename()` over the agent binary, then exit so systemd
   restarts it. The binary lives in `/opt/space-lxd/bin` (owned by
   `space-lxd`), so no privileged path is needed. Report the real result
   instead of a hardcoded `ok`.
4. Agent binary download: per-architecture, checksum-verified, atomic (this is
   §4).
5. Socket: re-detect when the configured socket is not usable; prefer the live
   socket over the pinned env value.
6. Long RPCs: handle messages in their own goroutine so the 60 s read deadline
   cannot kill an in-flight image download or benchmark.

P2 — fix while in the area:
7. Distinguish "daemon unreachable" from "client missing" so a missing `lxc`
   binary does not trigger a restart storm.
8. Derive the CLI binary from the detected socket family (`/snap/bin/lxc` vs
   `/usr/bin/lxc`), so the CLI and the API never talk to different daemons.
9. Ensure the `lxd` group exists and that the service user can actually open
   the socket before the unit is enabled.
10. HTTP transport: use `net.Dialer.DialContext` so a hung daemon cannot
    block the telemetry goroutine forever.
11. Backoff: reset to the minimum after a successful connect, full jitter.
12. Guest provisioning: detect the guest package manager instead of always
    using `apt-get`, and surface failures instead of discarding them.
13. Tailscale repo per distro ID (also in §4).
14. Optional `AGENT_CA_FILE` for masters with a self-signed certificate.

P3 — only if cheap: CSV parsing of `lxc list` (quoted fields, instance type
column), fewer subprocesses in the 2 s host-stats loop, PTY child reaping.

### 8. Tests (G4)

`scripts/test-install-matrix.sh` runs both installers against mocked package
managers and mocked `lxc`/`systemctl`, one scenario per matrix cell:

| Family / condition | Expected |
|---|---|
| Ubuntu 22.04 (snap path) | LXD via lxd-installer, pool+bridge+profile OK, app installed, service active |
| Ubuntu 24.04 | same |
| Debian 12 (deb path) | LXD via apt `lxd`, rest OK |
| RHEL 9 / Rocky 9 | daemon skipped with a warning, **app installed and running** |
| Fedora | same as RHEL |
| unsupported (Alpine/Arch/openSUSE) | early failure with a clear message, non-zero exit |
| port 53 already taken | bridge falls back to DHCP-only, install completes |
| no ZFS, no LVM | `dir` pool, install completes |
| existing pool + bridge | reused, not recreated |
| re-run over a complete install | idempotent; database + JWT secret preserved across the upgrade |
| release artifact reachable | app installed from the artifact, no Go/Node needed |
| release artifact missing / checksum mismatch | falls back to source build / refuses the artifact |
| `lxc` missing or daemon down | clear error, non-zero exit, no false success |
| agent checksum mismatch (worker) | worker refuses to install the agent |
| arm64 worker | downloads the arm64 artifact, not the master's amd64 binary |

The existing `scripts/test-install-lxd.sh` and `scripts/test-lxd-init.sh` stay
and keep covering the LXD-specific helpers.

### 9. Documentation

README: replace the untrue "the installer does everything" wording with the
real flow, add the supported-OS matrix (including the RHEL app-only caveat),
the ports (9090/tcp), the firewall note, the state directory, and a
troubleshooting section for the failures seen in the field (port 53 occupied
by PowerDNS, no ZFS/LVM, `lxd` vs `lxc` confusion, LXD daemon unavailable on
RHEL).

## Decisions taken from the builder check

| Question | Decision |
|---|---|
| Where does state live / what does "atomic swap" replace? | State in `/var/lib/space-lxd`; the upgrade swaps per entry (`bin`, `web/dist`, `scripts`, `VERSION`) inside `/opt/space-lxd`; the DB and JWT secret are never touched. |
| How does a worker get an agent binary for its arch, and who may replace it? | Per-arch standalone agent assets + per-arch sha256; the agent binary lives in `/opt/space-lxd/bin` owned by `space-lxd`, so the agent replaces it itself (temp → verify → rename → exit → systemd restarts). |
| How is the artifact resolved, and what does `<os>` mean? | Fixed asset names, no version in the URL, no GitHub API call; `<os>` is dropped (the tarball is OS-independent: static Go binaries + UI). Channels: `latest` (stable) and `edge` (rolling). The checksum is a separate asset. |
| Does the release switch cover the version check and the CLI too? | Yes: `pkg/updater` compares the `VERSION` file, and `space-lxd update` follows the same two paths. |
| What goes into the tarball's `scripts/`? | join.sh, space-lxd-cli.sh, start/stop/status/uninstall.sh, and a stub `build.sh` (the `getRepoPath()` marker). |
| Which Go/Node versions are guaranteed? | Go = the version in `go.mod`, checksum from `go.dev/dl/?mode=json`; Node = NodeSource 20.x (≥20.19) on both Debian/Ubuntu and RHEL. The `go1.22` fallback is removed. |

## Risks

- The CI workflow has never run in this repository: until the first release
  exists, every install takes the source-build path. The fallback is therefore
  part of the first deliverable, not an afterthought.
- SHA256 verification of the agent binary protects against corruption and
  accidental substitution, not against an active MITM on the master's HTTP
  port. Serving the master over HTTPS/Tailscale is the mitigation and is out
  of scope here.
- The RHEL path deliberately installs a control plane without a local container
  daemon. Operators must understand that such a node manages other nodes only.
- The agent fixes (terminal, watchdog, self-update, long RPCs) are behavioural
  changes; they need a live LXD host to confirm, not only unit tests.
