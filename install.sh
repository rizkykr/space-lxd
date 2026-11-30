#!/usr/bin/env bash
# ==============================================================================
# Space LXD Dashboard - Production Installation & Deployment Script
# 🚀 Automated One-Line Setup for LXD Control Plane & Worker Nodes
# ==============================================================================
set -euo pipefail

COLOR_RESET="" COLOR_GREEN="" COLOR_CYAN="" COLOR_YELLOW="" COLOR_RED=""
if [[ -t 1 && ${TERM:-dumb} != dumb && -z "${NO_COLOR:-}" ]]; then
  COLOR_RESET=$'\033[0m'
  COLOR_GREEN=$'\033[1;32m'
  COLOR_CYAN=$'\033[1;36m'
  COLOR_YELLOW=$'\033[1;33m'
  COLOR_RED=$'\033[1;31m'
fi

SPACE_USER="space-lxd"
SPACE_HOME="/home/${SPACE_USER}"
APP_DIR="/opt/space-lxd"
STATE_DIR="/var/lib/space-lxd"
MASTER_UNIT="lxd-manager-master.service"

step() {
  printf '\n%s[%s/5] %s%s\n' "$COLOR_CYAN" "$1" "$2" "$COLOR_RESET"
}

info()    { printf '  %s\n' "$1"; }
success() { printf '  %sOK%s  %s\n' "$COLOR_GREEN" "$COLOR_RESET" "$1"; }
warn()    { printf '  %sWARN%s  %s\n' "$COLOR_YELLOW" "$COLOR_RESET" "$1" >&2; }
error()   { printf '  %sFAIL%s  %s\n' "$COLOR_RED" "$COLOR_RESET" "$1" >&2; exit 1; }

check_root() {
  if [ "$EUID" -ne 0 ]; then
    error "Run the installer as root with sudo bash install.sh."
  fi
}

detect_os() {
  if [ -f /etc/os-release ]; then
    . /etc/os-release
  fi
  info "Host  ${PRETTY_NAME:-Linux} ($(uname -m))"
}

# Snap installs its CLI under /snap/bin, which is often missing from a root shell PATH
refresh_snap_path() {
  if [ -d /snap/bin ]; then
    export PATH="/snap/bin:${PATH}"
    grep -q '/snap/bin' /etc/profile.d/snap.sh 2>/dev/null || \
      echo 'export PATH="/snap/bin:${PATH}"' > /etc/profile.d/snap.sh
    chmod +x /etc/profile.d/snap.sh 2>/dev/null || true
  fi
}

# The daemon must answer, not just the client binary: `apt install lxc` ships
# the client only, and Ubuntu 22.04+ has no `lxd` deb package at all.
lxd_daemon_running() {
  command -v lxc >/dev/null 2>&1 && timeout -k 1s 5s lxc storage list >/dev/null 2>&1
}

prepare_snap_fuse() {
  if [[ "$(systemd-detect-virt --container 2>/dev/null)" == lxc && -c /dev/fuse ]] &&
     command -v apt-get >/dev/null && ! command -v squashfuse >/dev/null && ! command -v snapfuse >/dev/null; then
    echo "Installing squashfuse for Snap mounts in this LXC container..."
    apt-get install -y squashfuse && systemctl restart snapd
  fi
}

# On Ubuntu 22.04+ the LXD daemon ships as a snap (there is no `lxd` deb).
install_lxd_snap() {
  command -v snap >/dev/null 2>&1 || return 1
  prepare_snap_fuse || return 1
  info "Installing LXD via snap..."
  if ! timeout -k 5s 15m snap install lxd; then
    timeout -k 1s 10s snap list lxd >/dev/null 2>&1 || return 1
  fi
  refresh_snap_path
  success "LXD installed via snap!"
  return 0
}

# FIX 2: LXD installation - try multiple methods in order
# 1. apt-get (lxd-installer wrapper on Ubuntu, lxd deb on Debian)
# 2. snap (Fedora and other snap-only distros)
# 3. dnf/yum (distro packages)
install_lxd() {
  info "Checking LXD daemon installation..."
  refresh_snap_path

  # Already installed? The daemon must be reachable, not just the lxc client.
  if lxd_daemon_running; then
    success "LXD daemon running: $(lxc --version 2>/dev/null || echo ok)"
    return 0
  fi

  # Method 1: apt-get (Ubuntu/Debian)
  if command -v apt-get >/dev/null 2>&1; then
    info "Installing LXD via apt-get..."
    # --allow-releaseinfo-change accepts PPA label changes (e.g. ondrej/php)
    apt-get update --allow-releaseinfo-change >/dev/null 2>&1 || apt-get update >/dev/null 2>&1 || true
    # Ubuntu 22.04+ dropped the `lxd` deb package: the daemon is the lxd snap
    # and snapd is what pulls it in.
    if ! command -v snap >/dev/null 2>&1; then
      info "Installing snapd..."
      apt-get install -y snapd || true
    fi
    # `lxd-installer` is the Ubuntu wrapper: it ships /usr/sbin/lxc shims so
    # the CLI also resolves for non-login shells (ssh, systemd services).
    if apt-get install -y lxd-installer; then
      if install_lxd_snap; then
        return 0
      fi
      if [ "$(systemd-detect-virt --container 2>/dev/null || true)" = "lxc" ]; then
        warn "This is an LXC container. Check the host's nested-container configuration and Snap mount support. A VM is simpler for hosting LXD."
      fi
      error "The lxd-installer wrapper is installed, but the LXD snap is unavailable. Check: snap changes; journalctl -u snapd -b -n 60"
    fi
    # Debian / older Ubuntu still ship the daemon as a deb package.
    if apt-get install -y lxd lvm2; then
      success "LXD installed via apt-get!"
      return 0
    fi
  fi

  # Method 2: snap (Ubuntu 22.04+, Fedora with snap)
  if install_lxd_snap; then
    return 0
  fi

  # Method 3: dnf (Fedora / RHEL 9+)
  if command -v dnf >/dev/null 2>&1; then
    info "Installing LXD via dnf..."
    if dnf install -y lxd lvm2; then
      success "LXD installed via dnf!"
      return 0
    fi
  fi

  # Method 4: yum (RHEL / CentOS)
  if command -v yum >/dev/null 2>&1; then
    info "Installing LXD via yum..."
    if yum install -y lxd lvm2; then
      success "LXD installed via yum!"
      return 0
    fi
  fi

  error "Could not install LXD. Try 'snap install lxd' on Ubuntu 22.04+ or 'apt-get install -y lxd lvm2' on Debian."
}

# FIX 3: Wait for LXD daemon to be ready
wait_lxd_ready() {
  command -v lxc >/dev/null 2>&1 || return 1
  local deadline=$((SECONDS + 60)) remaining
  while (( SECONDS < deadline )); do
    remaining=$((deadline - SECONDS))
    if timeout -k 1s "$((remaining < 5 ? remaining : 5))s" lxc storage list >/dev/null 2>&1; then
      return 0
    fi
    if (( SECONDS < deadline )); then sleep 1; fi
  done
  return 1
}

# FIX 3 continued: Detect LXD socket
detect_lxd_socket() {
  for s in /var/snap/lxd/common/lxd/unix.socket /var/lib/lxd/unix.socket /var/lib/incus/unix.socket; do
    if [ -S "$s" ]; then
      echo "$s"
      return 0
    fi
  done
  echo "/var/lib/lxd/unix.socket"
}

# Storage pool: ZFS > LVM-thin > dir.
# Created explicitly instead of through `lxd init --auto`: the auto flow also
# creates the bridge and rolls the pool back when the bridge cannot start.
# No `source=` is passed: LXD then creates its own loop file inside its data
# directory, while a custom path is rejected with
# "Custom loop file locations are not supported".
ensure_lxd_storage() {
  if lxc storage list --format=csv 2>/dev/null | grep -q .; then
    return 0
  fi

  if command -v zfs >/dev/null 2>&1 && command -v zpool >/dev/null 2>&1; then
    if lxc storage create default zfs zfs.pool_name=lxd size=10GiB; then
      info "LXD storage pool: ZFS (best performance)."
      return 0
    fi
    lxc storage delete default >/dev/null 2>&1 || true
  fi

  if command -v lvcreate >/dev/null 2>&1; then
    if lxc storage create default lvm size=10GiB lvm.vg_name=lxd lvm.thinpool_name=lxd; then
      info "LXD storage pool: LVM-thin (copy-on-write)."
      return 0
    fi
    lxc storage delete default >/dev/null 2>&1 || true
  fi

  warn "ZFS and LVM are unavailable. Using a directory storage pool."
  lxc storage create default dir
}

# Use the host's current IPv4 egress, including VPNs that carry its default route.
route_device() {
  ip -4 route get "$1" | awk '
    $1 !~ /^(local|broadcast|unreachable|blackhole|prohibit)$/ {
      for (i = 1; i < NF; i++) if ($i == "dev") { print $(i+1); exit }
    }
  '
}

host_dns_resolver() {
  local f resolver resolvers uplink
  uplink="$(route_device 1.1.1.1 2>/dev/null)" || uplink=""
  if [ "$#" -eq 0 ]; then set -- /run/systemd/resolve/resolv.conf /etc/resolv.conf; fi
  for f in "$@"; do
    [ -r "$f" ] || continue
    resolvers=""
    while IFS= read -r resolver; do
      if [ -n "$uplink" ] && [ "$(route_device "$resolver" 2>/dev/null)" != "$uplink" ]; then
        continue
      fi
      if [ -n "$resolvers" ]; then
        printf '%s,%s\n' "$resolvers" "$resolver"
        return
      fi
      resolvers="$resolver"
    done < <(awk '
      $1 == "nameserver" && $2 != "100.100.100.100" && split($2, octet, ".") == 4 && octet[1] != 127 && octet[1] != 0 {
        for (i = 1; i <= 4; i++) if (octet[i] !~ /^[0-9]+$/ || octet[i] > 255) next
        if (!seen[$2]++) print $2
      }
    ' "$f")
    if [ -n "$resolvers" ]; then
      printf '%s\n' "$resolvers"
      return
    fi
  done
  echo "1.1.1.1"
}

refresh_bridge_dns() {
  local current desired
  current="$(lxc network get lxdbr0 raw.dnsmasq)" || return 1
  # Update only the two-line DHCP fallback generated by Space LXD.
  case "$current" in
    port=0|$'port=0\ndhcp-option=option:dns-server,'*)
      [[ "$current" != *$'\n'*$'\n'* ]] || return 0
      desired="port=0
dhcp-option=option:dns-server,$(host_dns_resolver)"
      if [ "$current" != "$desired" ]; then
        lxc network set lxdbr0 "raw.dnsmasq=$desired"
      fi
      ;;
  esac
}

configure_bridge_ufw() {
  local status subnet uplink dns gateway
  command -v ufw >/dev/null || return 0
  status="$(LC_ALL=C ufw status)" || return 1
  [[ "$status" == 'Status: active'* ]] || return 0

  subnet="$(ip -4 route show dev lxdbr0 scope link | awk '$1 ~ /^[0-9.]+\/[0-9]+$/ {print $1; exit}')"
  uplink="$(route_device 1.1.1.1)" || return 1
  [ -n "$subnet" ] && [ -n "$uplink" ] && [ "$uplink" != lxdbr0 ] || return 1
  dns="$(lxc network get lxdbr0 raw.dnsmasq)" || return 1

  ufw allow in on lxdbr0 to 0.0.0.0/0 port 67 proto udp || return 1
  if ! grep -qx 'port=0' <<< "$dns"; then
    gateway="$(lxc network get lxdbr0 ipv4.address)" || return 1
    [ -n "$gateway" ] || return 1
    ufw allow in on lxdbr0 from "$subnet" to "${gateway%/*}" port 53 || return 1
  fi
  ufw route allow in on lxdbr0 out on "$uplink" from "$subnet" to any || return 1
  printf '  UFW permits LXD DHCP and outbound IPv4 via %s.\n' "$uplink"
}


# Report who owns port 53: it is the usual reason the bridge DNS fails.
show_port_53_holders() {
  if command -v ss >/dev/null 2>&1; then
    ss -ulpn 2>/dev/null | grep -E ':(53)\b' || echo "  (no UDP listener on port 53)"
  fi
}

# Create the managed bridge with one configuration; remove it again on failure.
try_lxd_network() { # $1 = label, rest = lxc network create options
  local label="$1"
  shift
  info "Creating managed bridge 'lxdbr0' (${label})..."
  if lxc network create lxdbr0 "$@"; then
    return 0
  fi
  lxc network delete lxdbr0 >/dev/null 2>&1 || true
  return 1
}

# Managed bridge with NAT + DHCP.
#
# LXD starts dnsmasq for every bridge that has an IPv4 address and binds it to
# <bridge-ip>:53 ("--listen-address"), even with dns.mode=none. When the host
# already owns port 53 the listener fails with "Address already in use" and the
# bridge never starts -- for every subnet, so a different subnet does not help.
# The last fallbacks disable dnsmasq's DNS listener (port=0) and keep DHCP.
ensure_lxd_network() {
  if lxc network show lxdbr0 >/dev/null 2>&1; then
    # Keep a working network; a half-created one is recreated.
    if ! command -v ip >/dev/null 2>&1 || ip link show lxdbr0 >/dev/null 2>&1; then
      return 0
    fi
    lxc network delete lxdbr0 >/dev/null 2>&1 || true
  fi

  local resolver
  resolver="$(host_dns_resolver)"

  if try_lxd_network "auto subnet + managed DNS" \
      ipv4.address=auto ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=managed; then
    return 0
  fi

  if try_lxd_network "fixed subnet + managed DNS" \
      ipv4.address=10.10.0.1/24 ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=managed; then
    return 0
  fi

  warn "Managed DNS failed. Host processes listening on port 53:"
  show_port_53_holders

  local dhcp_only="port=0
dhcp-option=option:dns-server,${resolver}"

  if try_lxd_network "auto subnet + DHCP saja (tanpa port 53)" \
      ipv4.address=auto ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=none \
      "raw.dnsmasq=${dhcp_only}"; then
    warn "The DHCP-only bridge advertises these host DNS servers: ${resolver}"
    return 0
  fi

  if try_lxd_network "fixed subnet + DHCP saja (tanpa port 53)" \
      ipv4.address=10.10.0.1/24 ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=none \
      "raw.dnsmasq=${dhcp_only}"; then
    warn "The DHCP-only bridge advertises these host DNS servers: ${resolver}"
    return 0
  fi

  return 1
}

# Default profile devices. A root disk device must carry the pool and must not
# have a "source": LXD rejects it with
#   Device validation failed for "root": Root disk entry may not have a
#   "source" property set
ensure_default_profile() { # $1 = 1 when the lxdbr0 bridge exists
  local bridge_ready="${1:-1}"

  if ! lxc profile device get default root pool 2>/dev/null | grep -qx default; then
    lxc profile device remove default root >/dev/null 2>&1 || true
    lxc profile device add default root disk path=/ pool=default
  fi

  if [ "$bridge_ready" -eq 1 ] && ! lxc profile device get default eth0 parent 2>/dev/null | grep -qx lxdbr0; then
    lxc profile device remove default eth0 >/dev/null 2>&1 || true
    lxc profile device add default eth0 nic nictype=bridged parent=lxdbr0 name=eth0
  fi
}

# FIX 3 continued: Configure LXD after installation
configure_lxd() {
  LXD_SOCKET="$(detect_lxd_socket)"

  info "Waiting up to 60 seconds for the LXD daemon..."
  if ! wait_lxd_ready; then
    error "LXD did not respond within 60 seconds (socket: ${LXD_SOCKET}). Check journalctl -u snap.lxd.daemon or journalctl -u lxd."
  fi

  # ── 1. Storage pool (only when LXD is not initialized yet) ───────────────────
  if ! ensure_lxd_storage; then
    error "Could not create an LXD storage pool. Check the daemon logs."
  fi

  if ! lxc storage list --format=csv 2>/dev/null | grep -q .; then
    error "LXD has no storage pool. Check the daemon logs."
  fi

  # ── 2. Managed bridge with NAT + DHCP ────────────────────────────────────────
  # A missing bridge must not abort the whole install: the daemon and the
  # storage pool are already usable, only instance networking is missing.
  local bridge_ready=1
  if ! ensure_lxd_network; then
    bridge_ready=0
    warn "Could not create 'lxdbr0'. Repair the bridge and rerun the installer."
    warn "Check: journalctl -u snap.lxd.daemon | tail -30 && lxc network list"
  fi

  if [ "$bridge_ready" -eq 1 ]; then
    # Repair an existing lxdbr0: ensure NAT + DHCP (idempotent)
    lxc network set lxdbr0 ipv4.nat=true 2>/dev/null || true
    lxc network set lxdbr0 ipv4.dhcp=true 2>/dev/null || true
    refresh_bridge_dns || warn "Could not refresh DHCP DNS on lxdbr0."
    configure_bridge_ufw || error "Could not configure UFW for LXD DHCP and outbound IPv4."
  fi

  # ── 3. Default profile MUST have root disk + eth0 pointing to lxdbr0 ─────────
  ensure_default_profile "$bridge_ready"

  # ── 4. Best-performance tuning (best-effort) ──────────────────────────────────
  lxc storage set default zfs.compression=on 2>/dev/null || true
  lxc profile set default limits.memory.swap=false 2>/dev/null || true

  # ── 5. Kernel IPv4 forwarding for NAT & cross-node routing ────────────────────
  sysctl -w net.ipv4.ip_forward=1 >/dev/null 2>&1 || true
  if ! grep -q "net.ipv4.ip_forward=1" /etc/sysctl.conf 2>/dev/null; then
    echo "net.ipv4.ip_forward=1" >> /etc/sysctl.conf
  fi

  # ── 6. Self-check ─────────────────────────────────────────────────────────────
  if lxc profile device get default eth0 parent 2>/dev/null | grep -qx lxdbr0; then
    if lxc network get lxdbr0 dns.mode 2>/dev/null | grep -qx none; then
      info "lxdbr0  NAT, DHCP, host DNS, and eth0 in the default profile"
    else
      info "lxdbr0  NAT, DHCP, managed DNS, and eth0 in the default profile"
    fi
  else
    warn "The default profile has no eth0 on lxdbr0. Containers may lack connectivity."
  fi
}

check_lxd() {
  install_lxd
  configure_lxd
  LXD_SOCKET="$(detect_lxd_socket)"
  success "LXD socket ${LXD_SOCKET}"
}

# Node.js LTS installation
node_ready() {
  command -v npm >/dev/null && command -v node >/dev/null &&
    node -e 'const [major, minor] = process.versions.node.split(".").map(Number); process.exit((major === 20 && minor >= 19) || (major === 22 && minor >= 12) || major > 22 ? 0 : 1)'
}

install_node_lts() {
  if node_ready; then
    success "Node.js found: $(node -v)"
    return
  fi
  info "Installing Node.js and npm..."
  if command -v apt-get >/dev/null 2>&1; then
    curl -fsSL https://deb.nodesource.com/setup_lts.x | bash - || true
    apt-get install -y nodejs || true
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y nodejs npm || true
  elif command -v yum >/dev/null 2>&1; then
    yum install -y nodejs npm || true
  elif command -v pacman >/dev/null 2>&1; then
    pacman -S --needed --noconfirm nodejs npm || true
  elif command -v apk >/dev/null 2>&1; then
    apk add nodejs npm || true
  fi
  if node_ready; then
    success "Node.js installed: $(node -v)"
  else
    error "Building the UI requires Node.js 20.19+ in the 20.x line, or Node.js 22.12+, and npm."
  fi
}

# Go installation - latest from go.dev
install_golang_latest() {
  export PATH="/usr/local/go/bin:${PATH}"
  if command -v go >/dev/null 2>&1; then
    success "Go compiler found: $(go version)"
    return
  fi
  info "Installing the Go version required by this release..."
  local arch go_version
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64) arch=arm64 ;;
    *) error "Unsupported Go architecture: $(uname -m)" ;;
  esac
  go_version="$(awk '$1 == "go" { print $2; exit }' "$1/go.mod")"
  [[ "$go_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || error "Invalid Go version in go.mod."
  (
    go_tmp="$(mktemp -d /usr/local/.space-lxd-go.XXXXXX)"
    trap 'rm -rf -- "$go_tmp"' EXIT
    curl -fsSL --retry 3 "https://go.dev/dl/go${go_version}.linux-${arch}.tar.gz" -o "$go_tmp/go.tar.gz"
    tar -C "$go_tmp" -xzf "$go_tmp/go.tar.gz"
    "$go_tmp/go/bin/go" version >/dev/null
    [ ! -e /usr/local/go ] || error "/usr/local/go already exists but cannot be used."
    mv -T -- "$go_tmp/go" /usr/local/go
  )

  # Add to PATH permanently (single quotes keep ${PATH} literal in the file)
  # shellcheck disable=SC2016
  echo 'export PATH="/usr/local/go/bin:${PATH}"' > /etc/profile.d/go.sh
  chmod +x /etc/profile.d/go.sh

  success "Go installed: $(go version)"
}

deploy_master() (
  local unit_path="/etc/systemd/system/$MASTER_UNIT"
  local cli_path="/usr/local/bin/space-lxd"
  local credentials="" socket_group dashboard_host master_pid status dashboard_url revision build_log
  command -v ss >/dev/null || error "Install iproute2 to verify the dashboard listener."
  if [ -e "$APP_DIR" ] || [ -L "$APP_DIR" ]; then
    [ ! -L "$APP_DIR" ] && [ -f "$APP_DIR/.space-lxd-managed" ] ||
      error "$APP_DIR contains an existing installation. Back it up and migrate it before continuing."
  elif [ -e "$unit_path" ] || [ -L "$unit_path" ]; then
    error "$MASTER_UNIT already exists. Migrate the existing installation before continuing."
  fi
  if [ -e "$cli_path" ] || [ -L "$cli_path" ]; then
    [ "$(readlink "$cli_path" || true)" = "$APP_DIR/scripts/space-lxd-cli.sh" ] ||
      error "$cli_path belongs to another installation."
  fi
  [ ! -L "$STATE_DIR" ] || error "$STATE_DIR must be a local directory."
  [ -S "$LXD_SOCKET" ] || error "LXD socket not found: $LXD_SOCKET"
  socket_group="$(stat -c %G "$LXD_SOCKET")"
  if ! runuser -u "$SPACE_USER" -- test -w "$LXD_SOCKET"; then
    [ "$socket_group" != root ] || error "Grant the service user access through the LXD socket group."
    usermod -aG "$socket_group" "$SPACE_USER"
  fi
  runuser -u "$SPACE_USER" -- test -w "$LXD_SOCKET" ||
    error "User $SPACE_USER cannot access the LXD socket."

  if ! command -v git >/dev/null; then
    if command -v apt-get >/dev/null; then
      apt-get -o APT::Update::Error-Mode=any update --allow-releaseinfo-change
      apt-get install -y git
    elif command -v dnf >/dev/null; then
      dnf install -y git
    elif command -v yum >/dev/null; then
      yum install -y git
    elif command -v pacman >/dev/null; then
      pacman -S --needed --noconfirm git
    elif command -v zypper >/dev/null; then
      zypper --non-interactive install git
    elif command -v apk >/dev/null; then
      apk add git
    else
      error "Install Git to download the Space LXD source."
    fi
  fi
  stage="$(mktemp -d /opt/.space-lxd-install.XXXXXX)"
  build_log=""
  trap '
    rc=$?
    if [ "$rc" -ne 0 ]; then
      if [ -n "$build_log" ]; then info "Install log  $build_log" >&2; fi
      if [ -n "$credentials" ]; then
        printf "\nThe initial admin was created. Save this password.\n%s\n" "$credentials" >&2
      fi
      if [ -d "$stage/previous" ]; then
        if { [ ! -e "$APP_DIR" ] || mv -T -- "$APP_DIR" "$stage/failed"; } &&
          mv -T -- "$stage/previous" "$APP_DIR"; then
          if systemctl restart "$MASTER_UNIT"; then
            info "Restored the previous application version." >&2
          else
            warn "Restored the previous version. The master service could not be restarted."
          fi
        else
          warn "The previous application is stored at $stage/previous"
          exit "$rc"
        fi
      fi
    fi
    rm -rf -- "$stage"
  ' EXIT
  build_log="$(mktemp /var/log/space-lxd-install.XXXXXX)"
  info "Install log  $build_log"
  git clone --quiet --depth 1 --branch main https://github.com/rizkykr/space-lxd.git "$stage/app" >>"$build_log" 2>&1 ||
    error "Could not fetch the Space LXD source from GitHub."
  revision="$(git -C "$stage/app" rev-parse --short HEAD)"
  info "Commit     $revision"
  install_node_lts >>"$build_log" 2>&1
  # The systemd updater can run without HOME, so Go cannot derive either cache path.
  local go_cache_dir=/var/cache/space-lxd
  install -d -m 0700 -o root -g root "$go_cache_dir" "$go_cache_dir/go-build" "$go_cache_dir/go-mod" ||
    error "Could not prepare the Go build caches in $go_cache_dir."
  export GOCACHE="$go_cache_dir/go-build" GOMODCACHE="$go_cache_dir/go-mod"
  install_golang_latest "$stage/app" >>"$build_log" 2>&1
  source "$stage/app/scripts/lib/terminal.sh"
  if [ "$verbose" -eq 1 ]; then
    info "Building the UI and binaries..."
    CGO_ENABLED=0 bash "$stage/app/scripts/build.sh" 2>&1 | tee -a "$build_log" ||
      error "Build failed."
  else
    if ! run_progress "Building the UI and binaries" "$build_log" env CGO_ENABLED=0 bash "$stage/app/scripts/build.sh"; then
      tail -n 15 "$build_log" >&2
      error "Build failed. See the install log for details."
    fi
  fi
  test -x "$stage/app/bin/lxd-manager-master" &&
    test -x "$stage/app/bin/lxd-manager-agent" &&
    test -s "$stage/app/web/dist/index.html" || error "The build did not produce the required binaries and UI."
  chmod 0755 "$stage/app/scripts/space-lxd-cli.sh"
  chmod 0755 "$stage"
  printf '\n/.space-lxd-managed\n' >> "$stage/app/.git/info/exclude"
  touch "$stage/app/.space-lxd-managed"

  step 4 "Deploy the application and configure login"
  install -d -m 0750 -o "$SPACE_USER" -g "$SPACE_USER" "$STATE_DIR"
  if [ "$updating" -eq 0 ]; then
    credentials="$(umask 077; runuser -u "$SPACE_USER" -- "$stage/app/bin/lxd-manager-master" init-admin "$STATE_DIR/lxd-manager.db")" ||
      error "Could not initialize the admin account."
  fi

  if [ -d "$APP_DIR" ]; then
    mv -T -- "$APP_DIR" "$stage/previous"
  fi
  mv -T -- "$stage/app" "$APP_DIR"
  ln -sfnT "$APP_DIR/scripts/space-lxd-cli.sh" "$cli_path"

  read -r dashboard_host _ <<< "$(hostname -I)"
  dashboard_host="${dashboard_host:-localhost}"
  [[ "$dashboard_host" != *:* ]] || dashboard_host="[$dashboard_host]"
  cat > "$unit_path" <<EOF
[Unit]
Description=Space LXD Dashboard Master
After=network-online.target
Wants=network-online.target

[Service]
User=$SPACE_USER
WorkingDirectory=$APP_DIR
UMask=0077
Environment=PORT=9090
Environment=SPACE_LXD_FIXED_PORT=1
Environment=DB_PATH=$STATE_DIR/lxd-manager.db
Environment=DB_BACKUP_DIR=$STATE_DIR/backups
Environment=LXD_SOCKET=$LXD_SOCKET
Environment=MASTER_PUBLIC_URL=http://$dashboard_host:9090
Environment=PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin:/snap/bin
ExecStart=$APP_DIR/bin/lxd-manager-master
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
  step 5 "Verify the dashboard service"
  verify_dashboard() {
    systemctl daemon-reload && systemctl enable --quiet "$MASTER_UNIT" && systemctl restart "$MASTER_UNIT" ||
      return 1
    for _ in {1..30}; do
      master_pid="$(systemctl show --property=MainPID --value "$MASTER_UNIT")" || return 1
      if systemctl is-active --quiet "$MASTER_UNIT" &&
        [[ "$master_pid" =~ ^[1-9][0-9]*$ ]] &&
        [[ "$(ss -H -ltnp 'sport = :9090')" == *"pid=$master_pid,"* ]] &&
        status="$(curl -fsS --max-time 2 http://127.0.0.1:9090/api/auth/status 2>/dev/null)" &&
        [[ "$status" == *'"setup_completed":true'* ]]; then
        printf '%s\n' "$status" > "$stage/dashboard-status"
        return
      fi
      sleep 1
    done
    return 1
  }

  run_progress "Starting the master and checking its API" "$build_log" verify_dashboard ||
    error "The dashboard did not become ready on port 9090. Check: journalctl -u $MASTER_UNIT -n 50"

  dashboard_url="$(sed -n 's/.*"master_public":"\([^"]*\)".*/\1/p' "$stage/dashboard-status")"
  printf '\n%sSpace LXD / Ready%s\n' "$COLOR_GREEN" "$COLOR_RESET"
  printf '  %-12s %s\n' Dashboard "${dashboard_url:-http://$dashboard_host:9090}" \
    Master "Active / $MASTER_UNIT" Commit "$revision" Application "$APP_DIR" \
    Database "$STATE_DIR/lxd-manager.db" 'Install log' "$build_log"
  if [ -n "$credentials" ]; then
    printf '\nInitial admin credentials. Save this password.\n%s\n' "$credentials"
  else
    printf '\nLogin  Use your existing dashboard account.\n'
  fi
  printf '\nCommands  space-lxd info | space-lxd help | space-lxd logs\n'
)

# Service user setup
setup_service_user() {
  info "Preparing service account '${SPACE_USER}'..."

  if id "${SPACE_USER}" &>/dev/null; then
    success "User '${SPACE_USER}' already exists."
  else
    useradd --system \
            --home-dir "${SPACE_HOME}" \
            --create-home \
            --shell /bin/bash \
            --comment "Space LXD Dashboard Service User" \
            "${SPACE_USER}"
    success "User '${SPACE_USER}' created."
  fi

  SPACE_HOME="$(getent passwd "$SPACE_USER" | cut -d: -f6)"
  [ -d "$SPACE_HOME" ] || error "Home directory for $SPACE_USER was not found."
  local ssh_key="$SPACE_HOME/.ssh/id_ed25519"
  runuser -u "$SPACE_USER" -- bash -euc '
    umask 077
    mkdir -p "$1/.ssh"
    chmod 700 "$1/.ssh"
    [ -f "$2" ] || ssh-keygen -t ed25519 -C "$3" -f "$2" -N "" -q
    [ -s "$2.pub" ] || ssh-keygen -y -f "$2" > "$2.pub"
    pub=$(cat "$2.pub")
    keys="$1/.ssh/authorized_keys"
    grep -qxF -- "$pub" "$keys" 2>/dev/null || printf "%s\n" "$pub" >> "$keys"
    chmod 600 "$keys"
  ' bash "$SPACE_HOME" "$ssh_key" "space-lxd@$(hostname)"

  # Simpan SSH key info ke config
  mkdir -p /etc/lxd-manager
  cat > /etc/lxd-manager/service-user.env << EOF
SPACE_USER="${SPACE_USER}"
SPACE_HOME="${SPACE_HOME}"
SSH_KEY="${ssh_key}"
SSH_PUBKEY="${ssh_key}.pub"
EOF
  chmod 600 /etc/lxd-manager/service-user.env

  success "Service account configuration saved to /etc/lxd-manager/service-user.env"
}

enable_dashboard_update() (
  command -v visudo >/dev/null && [ -x /usr/bin/sudo ] && [ -x /usr/bin/systemctl ] ||
    error "Dashboard updates require sudo, visudo, and systemctl."
  rule="$(mktemp /etc/sudoers.d/.space-lxd-update.XXXXXX)"
  trap 'rm -f -- "$rule"' EXIT
  printf '%s ALL=(root) NOPASSWD: /usr/bin/systemctl start --no-block space-lxd-update.service\n' "$SPACE_USER" > "$rule"
  chmod 0440 "$rule"
  visudo -cf "$rule" || error "Dashboard update sudo rule did not validate."

  install -m 0644 "$APP_DIR/scripts/dashboard-update.service" /etc/systemd/system/space-lxd-update.service
  systemctl daemon-reload
  mv -T -- "$rule" /etc/sudoers.d/space-lxd-update
  success "Dashboard updates enabled. Logs: journalctl -u space-lxd-update.service"
)

# Main execution
main() {
  verbose=0
  updating=0
  dashboard_updates_only=0
  for option in "$@"; do
    case "$option" in
      --verbose) verbose=1 ;;
      --update) updating=1 ;;
      --enable-dashboard-updates) ;;
      --enable-dashboard-updates-only) dashboard_updates_only=1 ;;
      --help|-h) printf 'Usage: sudo bash install.sh [--verbose] [--update]\n       sudo bash install.sh --enable-dashboard-updates-only\n'; return ;;
      *) error "Unknown option: $option. Run with --help." ;;
    esac
  done

  printf 'Space LXD Dashboard\n'
  step 1 "Check the host and prepare the service account"
  detect_os
  check_root
  umask 022
  export PATH="/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin"
  command -v systemctl >/dev/null && [ -d /run/systemd/system ] ||
    error "The installer requires a running systemd instance."
  exec 9>/run/lock/space-lxd-install.lock
  flock -n 9 || error "Another Space LXD installation is in progress."

  if [ "$dashboard_updates_only" -eq 1 ]; then
    [ "$updating" -eq 0 ] || error "--enable-dashboard-updates-only cannot be combined with --update."
    [ -f "$APP_DIR/.space-lxd-managed" ] && [ -s "$STATE_DIR/lxd-manager.db" ] &&
      [ -f "$APP_DIR/scripts/dashboard-update.sh" ] && [ -f "$APP_DIR/scripts/dashboard-update.service" ] ||
      error "A managed Space LXD installation with dashboard updater files is required."
    enable_dashboard_update
    return
  fi

  if [ "$updating" -eq 1 ]; then
    [ -f "$APP_DIR/.space-lxd-managed" ] && [ -s "$STATE_DIR/lxd-manager.db" ] ||
      error "Managed installation or database not found. Use the installer for a fresh installation."
    info "Using the existing service account and database."
    step 2 "Check the existing LXD socket"
    LXD_SOCKET="$(detect_lxd_socket)"
    [ -S "$LXD_SOCKET" ] || error "LXD socket is unavailable: $LXD_SOCKET"
  else
    setup_service_user
    step 2 "Prepare LXD networking and storage"
    check_lxd
  fi

  if [ ! -x /usr/bin/sudo ] || ! command -v visudo >/dev/null; then
    if command -v apt-get >/dev/null; then
      apt-get install -y sudo
    elif command -v dnf >/dev/null; then
      dnf install -y sudo
    elif command -v yum >/dev/null; then
      yum install -y sudo
    elif command -v pacman >/dev/null; then
      pacman -S --needed --noconfirm sudo
    elif command -v zypper >/dev/null; then
      zypper --non-interactive install sudo
    else
      error "Install sudo to enable CLI and web updates on this system."
    fi
  fi

  step 3 "Fetch and build the application"
  deploy_master
  enable_dashboard_update
}

main "$@"
