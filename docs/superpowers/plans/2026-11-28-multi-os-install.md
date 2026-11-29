# Implementation Plan — Space LXD multi-OS install / join / agent hardening

**Date:** 2026-11-28
**Spec:** `docs/superpowers/specs/2026-11-28-multi-os-install-design.md`
**Branch:** `main` (work directly; repo is a single-main project, user pushes to `origin/main`)

## Ground rules

- TDD: every shell helper gets an assertion in a `scripts/test-*.sh` suite; every Go change gets a `*_test.go`.
- One commit per stage, pushed to `origin/main` after the stage's verification passes.
- Never claim "installed/working" without evidence: the installers must verify and exit non-zero otherwise.
- Evidence rule for this project: LXD CLI behaviour is verified against upstream source, not guessed.

## Stage 0 — The app is actually installed (critical path)

**Why first:** today `install.sh` never installs the dashboard, so `GET /join.sh` and
`GET /downloads/lxd-manager-agent` 404 and no worker can ever join.

### 0.1 `scripts/lib/space-lxd-common.sh` (new)

Shared, testable helpers. No `set -e`/`set -u` inside (it is sourced). Ends with
`SPACE_LXD_COMMON_LOADED=1` so a double source is a no-op.

Functions (exact names, used by the tests):

| Function | Behaviour |
|---|---|
| `sl_info` / `sl_ok` / `sl_warn` / `sl_die` | coloured output; `sl_die` exits 1 |
| `detect_os_family` | reads `/etc/os-release`; sets `OS_ID`, `OS_VERSION_ID`, `OS_CODENAME`, `OS_FAMILY` ∈ `debian\|rhel\|unsupported` |
| `detect_arch` | `uname -m` → `amd64` (x86_64/amd64) or `arm64` (aarch64/arm64); empty for anything else |
| `refresh_snap_path` | prepends `/snap/bin` to PATH, writes `/etc/profile.d/snap.sh` |
| `lxd_daemon_running` | `lxc storage list` succeeds (daemon must answer, not just the client) |
| `install_lxd` | family aware: debian → `apt-get lxd-installer` (Ubuntu 22.04+) then `apt-get lxd lvm2` (Debian/older Ubuntu); rhel → **no LXD package exists** → returns 2 (skip) with a loud warning; unsupported → returns 1 |
| `wait_lxd_ready` | 60 × 1 s poll of `lxc storage list` |
| `detect_lxd_socket` | first existing socket of `/var/snap/lxd/common/lxd/unix.socket`, `/var/lib/lxd/unix.socket`, `/var/lib/incus/unix.socket` |
| `ensure_lxd_storage` | ZFS → LVM-thin → `dir`; never passes `source=`; keeps an existing pool |
| `host_dns_resolver` | first non-loopback nameserver of `/run/systemd/resolve/resolv.conf` then `/etc/resolv.conf`, else `1.1.1.1` |
| `show_port_53_holders` | `ss -ulpn` lines on port 53 |
| `try_lxd_network` / `ensure_lxd_network` | the existing 4-step fallback chain (auto/fixed subnet × managed DNS/DHCP-only `raw.dnsmasq=port=0`) |
| `ensure_default_profile` | root disk (`path=/ pool=default`, no `source`) + `eth0 nic nictype=bridged parent=lxdbr0`; device type as the **third positional argument** |
| `configure_lxd` | wait → storage → bridge → profile → tuning → self-check; returns 1 when the daemon never answers |
| `enable_ip_forwarding` | `sysctl -w` + persist to `/etc/sysctl.d/99-space-lxd.conf` (and `/etc/sysctl.conf` when that is the only sysctl dir) |
| `setup_service_user` | creates `space-lxd` (system user, home `/var/lib/space-lxd`), SSH key, `authorized_keys`, `/etc/lxd-manager/service-user.env`; adds the user to the `lxd` group (creating the group if missing) |
| `http_download` | `http_download <url> <dest>` — curl with `--fail --location --retry 3` |
| `verify_sha256` | `verify_sha256 <file> <expected-hex>` — compares `sha256sum` output, case-insensitive |
| `install_agent_binary` | `install_agent_binary <base-url> <dest>` — downloads `<base>/downloads/lxd-manager-agent?arch=<arch>` + `.sha256`, verifies, installs atomically (temp file → `chmod 0755` → `mv`), returns non-zero on mismatch |

### 0.2 `install.sh` (rewrite of the flow, helpers move to the lib)

- Loads the lib: local `scripts/lib/space-lxd-common.sh` if present, otherwise
  downloaded from `${SPACE_LXD_COMMON_URL:-https://raw.githubusercontent.com/rizkykr/space-lxd/main/scripts/lib/space-lxd-common.sh}`.
  `SPACE_LXD_COMMON_PATH` overrides the location (used by the tests).
- `detect_os_family` → `unsupported` ⇒ exit 1 with: supported = Debian/Ubuntu (daemon + app) and RHEL family (app only).
- Constants: `APP_DIR=/opt/space-lxd`, `STATE_DIR=/var/lib/space-lxd`, `REPO_URL=https://github.com/rizkykr/space-lxd`,
  `RELEASE_BASE=$REPO_URL/releases/latest/download`.
- `install_application`:
  1. release artifact: `space-lxd-linux-<arch>.tar.gz` + `.sha256` → verify → extract → `install_app_tree`;
  2. fallback: install Go (version from `go.mod`, sha256 from `https://go.dev/dl/?mode=json`, extracted to a temp dir and swapped into `/usr/local/go` — never `rm -rf` a working install), install Node 20.x via NodeSource, then build from the local checkout or `git clone --depth 1`.
  3. `install_app_tree <src>` copies `bin/`, `web/dist/`, `scripts/` and writes `VERSION`; the tree is owned by `space-lxd`.
- `install_master_service` writes `/etc/systemd/system/lxd-manager-master.service`:
  `User=space-lxd`, `WorkingDirectory=/opt/space-lxd`,
  `Environment=DB_PATH=/var/lib/space-lxd/lxd-manager.db`,
  `Environment=DB_BACKUP_DIR=/var/lib/space-lxd/backups`,
  `EnvironmentFile=-/etc/lxd-manager/master.env`, `ExecStart=/opt/space-lxd/bin/lxd-manager-master`, `Restart=always`.
- `install_sudoers` writes `/etc/sudoers.d/space-lxd` (mode 0440) allowing only
  `systemctl restart lxd-manager-master` and `systemctl restart lxd-manager-agent`.
- `install_cli` symlinks `/usr/local/bin/space-lxd` → `/opt/space-lxd/scripts/space-lxd-cli.sh`.
- `open_firewall` — best effort `ufw allow 9090/tcp` / `firewall-cmd --add-port=9090/tcp`; logs which one ran.
- Final verification: `systemctl is-active lxd-manager-master` **and** `curl -fsS http://127.0.0.1:9090/api/auth/status`
  must both succeed, otherwise the installer exits non-zero.
- Idempotent: a second run keeps the pool, bridge, profile, database and JWT secret.

### 0.3 `cmd/master/main.go`

- `handleServeJoinScript`: read `scripts/join.sh` **and** `scripts/lib/space-lxd-common.sh` from
  `s.getRepoPath()` and serve `lib + "\n" + join.sh` (the worker gets one self-contained script).
- `handleDownloadAgent`: `?arch=amd64|arm64` → serve `bin/lxd-manager-agent-linux-<arch>` when present,
  else `bin/lxd-manager-agent` when the requested arch equals `runtime.GOARCH`, else 404 with a clear message.
- New `handleDownloadAgentChecksum`: `/downloads/lxd-manager-agent.sha256?arch=…` → the hex sha256 of the
  file that would be served.
- New Go test `cmd/master/main_test.go` covering: join.sh is served with the lib prepended,
  the agent is served per arch, the checksum matches the served bytes.

### 0.4 `scripts/test-install-matrix.sh` (new)

Mocked `apt-get`/`snap`/`dnf`/`yum`/`lxc`/`systemctl`/`curl`/`go`/`node`/`npm`/`git` on a fake PATH,
one scenario per cell:

| Scenario | Assertion |
|---|---|
| Ubuntu 22.04 | family `debian`; `lxd-installer` used; pool+bridge+profile created |
| Debian 12 | family `debian`; `apt-get install lxd lvm2` used |
| RHEL 9 | family `rhel`; **no** LXD package command is executed; the app is still installed |
| Alpine | family `unsupported`; exit non-zero; message names Debian/Ubuntu + RHEL |
| release artifact reachable | app installed from the tarball; no `go`/`npm` call |
| release artifact 404 | falls back to the source build |
| release checksum mismatch | the artifact is rejected, the build fallback is used |
| re-run | the database file and `.jwt_secret` survive |
| master service | the unit file contains `WorkingDirectory=/opt/space-lxd` and `DB_PATH=/var/lib/space-lxd/…` |

`scripts/test-lxd-init.sh` is updated to source the new lib instead of `install.sh`
(`COMMON_LIB` env override) — all 33 existing assertions stay valid.

## Stage 1 — join.sh is safe and honest

### 1.1 `scripts/join.sh`

- Sources the lib the same way `install.sh` does (the master prepends it when serving).
- LXD install per family (debian: snap/`lxd-installer` → deb; rhel: skip the daemon with a warning).
- `install_agent_binary "${MASTER_URL}" /opt/space-lxd/bin/lxd-manager-agent` — per arch, checksum verified,
  atomic. The agent lives in the app tree (owned by `space-lxd`) so it can replace itself later.
- Tailscale repository per distro ID: `ubuntu` → `pkgs.tailscale.com/stable/ubuntu/<codename>`,
  `debian` → `pkgs.tailscale.com/stable/debian`, RHEL → `pkgs.tailscale.com/stable/rhel/<major>`.
- The unit is enabled **and verified**: `systemctl is-active lxd-manager-agent` must be `active`,
  otherwise the script prints the journal excerpt and exits non-zero (no more "BERHASIL JOIN" on a dead unit).
- The `lxd` group is created when missing so the service user can open the socket.

### 1.2 Tests

- `scripts/test-agent-install.sh` — calls `install_agent_binary` with a mocked `curl`:
  good checksum → binary installed and executable; wrong checksum → nothing installed, non-zero exit;
  truncated download → rejected.
- Extend `scripts/test-install-matrix.sh` with the join scenarios (mock master, mock `systemctl`).

### 1.3 CI

- `.github/workflows/release.yml`: on tag `v*` and on `main`; builds the UI (Node 22) and
  `cmd/master` + `cmd/agent` for `linux/amd64` and `linux/arm64` (`CGO_ENABLED=0`);
  publishes `space-lxd-linux-<arch>.tar.gz` (+ `.sha256`) and
  `lxd-manager-agent-linux-<arch>` (+ `.sha256`) as release assets.
- `.github/workflows/ci.yml`: on PR/push — `go build/vet/test ./...`, `npm ci && npm run build`,
  `shellcheck` on every shell script, `bash scripts/test-lxd-init.sh`, `bash scripts/test-install-lxd.sh`,
  `bash scripts/test-install-matrix.sh`, `bash scripts/test-agent-install.sh`.

## Stage 2 — the updater and the CLI understand release deployments

### 2.1 `pkg/updater/updater.go`

- `GetCurrentCommit`: `.git` present → short SHA; else read `<repo>/VERSION`; else `v1.0.0`.
- `CheckForUpdates`: non-git deployment → resolve the latest tag from the
  `releases/latest` redirect (no `api.github.com`, no rate limit) and compare it with `VERSION`.
- `ApplyUpdate`: non-git deployment → download `space-lxd-linux-<arch>.tar.gz` + `.sha256`, verify,
  replace `bin/`, `web/dist/`, `scripts/` and `VERSION` **per entry** (the database in
  `/var/lib/space-lxd` is never touched), then restart the service.
- New test `pkg/updater/updater_test.go`: version from the `VERSION` file; checksum mismatch refuses the update;
  a git checkout keeps the old behaviour.

### 2.2 `scripts/space-lxd-cli.sh`

- `space-lxd update` uses the release path when the tree has no `.git` and says so clearly.
- `space-lxd rebuild` prints "source deployment only" instead of failing obscurely.

## Stage 3 — agent hardening (P1 from the audit)

`cmd/agent/main.go`, `pkg/lxd/client.go`:

1. **Terminal tunnels die instantly** — `defer cancelTerm()` runs when the handler returns, killing the PTY.
   Move the cancel into the goroutine (after the read loop) and `cmd.Wait()` the child (no zombies).
2. **Long RPCs (>60 s) drop the connection** — handle `ws.MsgRPCReq` in its own goroutine;
   terminal messages stay inline so their ordering is preserved.
3. **Watchdog is a no-op** — detect the unit from the running daemon (`systemctl list-units`/socket→unit map),
   log the exec error, and skip the restart when not privileged instead of logging forever.
4. **Self-update never happens** — implement it in-process: download to a temp file, verify the sha256,
   `os.Rename` over `os.Executable()`, then exit so systemd restarts the agent. Report the real result.
5. **Socket pinned at install time** — re-detect when the configured socket cannot be opened.
6. **Backoff never resets** — reset to the minimum after a successful connect; use full jitter.
7. **Hung daemon blocks the telemetry goroutine** — `net.Dialer.DialContext` instead of `net.Dial`.
8. **Missing `lxc` client looks like a dead daemon** — distinguish "client missing" from "daemon unreachable".
9. **`AGENT_CA_FILE`** — a custom `websocket.Dialer` with the CA for masters with a self-signed certificate.
10. **Guest provisioning is Debian-only** — detect the guest package manager; surface the error instead of discarding it.

Tests: `cmd/agent/main_test.go` (terminal cancel ordering, backoff reset, arch mapping),
`pkg/lxd/client_test.go` (socket re-detection, CLI/socket family consistency, guest package manager detection).

## Stage 4 — documentation and final verification

- `README.md`: the install section is rewritten to match reality (supported matrix, RHEL app-only caveat,
  the ports, the state directory, the troubleshooting table: port 53 occupied, no ZFS/LVM, `lxd` vs `lxc`,
  no LXD package on RHEL). The service-user home is `/var/lib/space-lxd` (the README already claims that).
- Verification before the final commit:
  `bash -n` + `shellcheck -S warning` on every shell script, the four installer test suites,
  `go build ./... && go vet ./... && go test -race ./...`, `npm run build`, `npm audit`,
  `npm run test:browser` (Chromium), and an installer dry-run in an `unshare -rm` sandbox.
- Commit per stage, push `origin/main`.

## Out of scope (agreed)

Alpine/OpenRC, Arch, openSUSE, Incus as a second backend, the dashboard UI, cluster/HA features.
