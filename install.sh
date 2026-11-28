#!/usr/bin/env bash
# ==============================================================================
# Space LXD Dashboard - Production Installation & Deployment Script
# 🚀 Automated One-Line Setup for LXD Control Plane & Worker Nodes
# ==============================================================================
# Note: no apostrophes allowed in comments on this line (bash parses quotes in comments)
set -euo pipefail

COLOR_RESET="\033[0m"
COLOR_GREEN="\033[1;32m"
COLOR_CYAN="\033[1;36m"
COLOR_YELLOW="\033[1;33m"
COLOR_RED="\033[1;31m"

# FIX 1: Use ${0} instead of BASH_SOURCE[0] for curl|bash compatibility
# When script is piped from curl, BASH_SOURCE[0] is unset; use ${0} with fallback
ROOT_DIR="$(cd "$(dirname "${0}")" 2>/dev/null && pwd)"
if [ -z "${ROOT_DIR}" ]; then ROOT_DIR="$(pwd)"; fi

SPACE_USER="space-lxd"
SPACE_HOME="/home/${SPACE_USER}"

banner() {
  echo -e "${COLOR_CYAN}"
  echo "        🚀 SPACE LXD DASHBOARD INSTALLER"
  echo "======================================================"
  echo " Multi-Node LXD Orchestration & Management Control Plane"
  echo -e "======================================================${COLOR_RESET}"
}

info()    { echo -e "${COLOR_CYAN}[INFO]${COLOR_RESET} $1"; }
success() { echo -e "${COLOR_GREEN}[SUCCESS]${COLOR_RESET} $1"; }
warn()    { echo -e "${COLOR_YELLOW}[WARN]${COLOR_RESET} $1"; }
error()   { echo -e "${COLOR_RED}[ERROR]${COLOR_RESET} $1"; exit 1; }

check_root() {
  if [ "$EUID" -ne 0 ]; then
    error "Installer harus dijalankan sebagai root: sudo bash install.sh"
  fi
}

detect_os() {
  info "Checking system environment and Linux distribution..."
  if [ -f /etc/os-release ]; then
    . /etc/os-release
    OS=$NAME
    VER=$VERSION_ID
    info "OS Detected: $OS $VER"
  else
    warn "Operating System info not found in /etc/os-release, proceeding with standard Linux fallback."
  fi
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
  command -v lxc >/dev/null 2>&1 && lxc storage list >/dev/null 2>&1
}

# On Ubuntu 22.04+ the LXD daemon ships as a snap (there is no `lxd` deb).
install_lxd_snap() {
  command -v snap >/dev/null 2>&1 || return 1
  info "Installing LXD via snap..."
  if ! snap install lxd && ! snap install lxd --classic; then
    snap list lxd >/dev/null 2>&1 || return 1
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
      # The wrapper pulls the snap on demand; do it now so the wait below only
      # has to cover daemon startup.
      if command -v snap >/dev/null 2>&1; then
        snap install lxd >/dev/null 2>&1 || true
      fi
      refresh_snap_path
      success "LXD installed via apt-get (lxd-installer)!"
      return 0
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

  error "Gagal menginstall daemon LXD. Jalankan manual: 'snap install lxd' (Ubuntu 22.04+) atau 'apt-get install -y lxd lvm2' (Debian)."
}

# FIX 3: Wait for LXD daemon to be ready
wait_lxd_ready() {
  command -v lxc >/dev/null 2>&1 || return 1
  for _ in $(seq 1 60); do
    if lxc storage list >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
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

  warn "ZFS/LVM tidak tersedia atau gagal; memakai storage pool dir."
  lxc storage create default dir
}

# A resolver that containers can reach: the host's real upstream when
# systemd-resolved only exposes a loopback stub (127.0.0.53).
host_dns_resolver() {
  local ns f
  for f in /run/systemd/resolve/resolv.conf /etc/resolv.conf; do
    ns="$(awk '/^nameserver/ {print $2}' "$f" 2>/dev/null | grep -v '^127\.' | head -1)"
    if [ -n "$ns" ]; then
      echo "$ns"
      return 0
    fi
  done
  echo "1.1.1.1"
}

# Report who owns port 53: it is the usual reason the bridge DNS fails.
show_port_53_holders() {
  if command -v ss >/dev/null 2>&1; then
    ss -ulpn 2>/dev/null | grep -E ':(53)\b' || echo "  (tidak ada listener UDP di port 53)"
  fi
}

# Create the managed bridge with one configuration; remove it again on failure.
try_lxd_network() { # $1 = label, rest = lxc network create options
  local label="$1"
  shift
  info "Membuat managed bridge 'lxdbr0' (${label})..."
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

  warn "Bridge dengan DNS terkelola gagal. Listener di port 53 pada host ini:"
  show_port_53_holders

  local dhcp_only="port=0
dhcp-option=option:dns-server,${resolver}"

  if try_lxd_network "auto subnet + DHCP saja (tanpa port 53)" \
      ipv4.address=auto ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=none \
      "raw.dnsmasq=${dhcp_only}"; then
    warn "Bridge memakai DHCP saja (DNS host: ${resolver}); container memakai resolver tersebut."
    return 0
  fi

  if try_lxd_network "fixed subnet + DHCP saja (tanpa port 53)" \
      ipv4.address=10.10.0.1/24 ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=none \
      "raw.dnsmasq=${dhcp_only}"; then
    warn "Bridge memakai DHCP saja (DNS host: ${resolver}); container memakai resolver tersebut."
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

  if ! wait_lxd_ready; then
    error "LXD daemon tidak merespons setelah 60 detik (socket: ${LXD_SOCKET}). Periksa: journalctl -u snap.lxd.daemon (snap) atau journalctl -u lxd (deb)."
  fi

  # ── 1. Storage pool (only when LXD is not initialized yet) ───────────────────
  if ! ensure_lxd_storage; then
    error "Gagal membuat storage pool LXD. Periksa daemon LXD."
  fi

  if ! lxc storage list --format=csv 2>/dev/null | grep -q .; then
    error "LXD tidak memiliki storage pool. Periksa daemon LXD."
  fi

  # ── 2. Managed bridge with NAT + DHCP ────────────────────────────────────────
  # A missing bridge must not abort the whole install: the daemon and the
  # storage pool are already usable, only instance networking is missing.
  local bridge_ready=1
  if ! ensure_lxd_network; then
    bridge_ready=0
    warn "Gagal membuat network 'lxdbr0'. LXD daemon tetap terinstal; perbaiki bridge lalu jalankan ulang installer."
    warn "Cek: journalctl -u snap.lxd.daemon | tail -30 && lxc network list"
  fi

  if [ "$bridge_ready" -eq 1 ]; then
    # Repair an existing lxdbr0: ensure NAT + DHCP (idempotent)
    lxc network set lxdbr0 ipv4.nat=true 2>/dev/null || true
    lxc network set lxdbr0 ipv4.dhcp=true 2>/dev/null || true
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
      info "Jaringan LXD siap: lxdbr0 (NAT+DHCP, DNS host) + default profile eth0 ✓"
    else
      info "Jaringan LXD siap: lxdbr0 (NAT+DHCP+DNS) + default profile eth0 ✓"
    fi
  else
    warn "Profile 'default' tidak memiliki eth0 di lxdbr0 — container mungkin tanpa jaringan."
  fi
}

check_lxd() {
  install_lxd
  configure_lxd
  LXD_SOCKET="$(detect_lxd_socket)"
  success "LXD siap dengan socket: ${LXD_SOCKET}"
}

# Node.js LTS installation
install_node_lts() {
  if command -v node >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
    success "Node.js terdeteksi: $(node -v)"
    return
  fi
  info "Menginstall Node.js versi LTS resmi (via NodeSource)..."
  if command -v apt-get >/dev/null 2>&1; then
    curl -fsSL https://deb.nodesource.com/setup_lts.x | bash - || true
    apt-get install -y nodejs || true
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y nodejs || true
  elif command -v yum >/dev/null 2>&1; then
    yum install -y nodejs || true
  fi
  if command -v node >/dev/null 2>&1; then
    success "Node.js berhasil terpasang: $(node -v)"
  else
    warn "Node.js gagal terpasang. Pasang manual: https://nodejs.org/en/download"
  fi
}

# Go installation - latest from go.dev
install_golang_latest() {
  if command -v go >/dev/null 2>&1; then
    success "Go compiler terdeteksi: $(go version)"
    return
  fi
  info "Menginstall Go (Golang) rilis resmi terbaru dari go.dev..."
  ARCH="amd64"
  if [ "$(uname -m)" = "aarch64" ]; then ARCH="arm64"; fi

  GO_URL="https://go.dev/dl/go1.27.4.linux-${ARCH}.tar.gz"
  GO_TAR="/tmp/go1.27.4.linux-${ARCH}.tar.gz"

  info "Mendownload Go ke ${GO_TAR}..."
  if ! curl -fsSL "${GO_URL}" -o "${GO_TAR}"; then
    # Fallback to slightly older version
    GO_URL="https://go.dev/dl/go1.22.linux-${ARCH}.tar.gz"
    if ! curl -fsSL "${GO_URL}" -o "${GO_TAR}"; then
      error "Gagal mendownload Go dari go.dev"
    fi
  fi

  info "Mengekstraksi Go ke /usr/local..."
  # Extract to a temp dir first so a failed extract cannot destroy an existing Go
  GO_TMP="$(mktemp -d)"
  tar -C "${GO_TMP}" -xzf "${GO_TAR}"
  rm -rf /usr/local/go
  mv "${GO_TMP}/go" /usr/local/go
  rm -rf "${GO_TMP}"
  export PATH="/usr/local/go/bin:${PATH}"

  # Add to PATH permanently (single quotes keep ${PATH} literal in the file)
  # shellcheck disable=SC2016
  echo 'export PATH="/usr/local/go/bin:${PATH}"' > /etc/profile.d/go.sh
  chmod +x /etc/profile.d/go.sh

  success "Go berhasil terinstall: $(go version)"
}

# Service user setup
setup_service_user() {
  info "Menyiapkan dedicated service user '${SPACE_USER}'..."

  if id "${SPACE_USER}" &>/dev/null; then
    success "User '${SPACE_USER}' sudah ada."
  else
    useradd --system \
            --home-dir "${SPACE_HOME}" \
            --create-home \
            --shell /bin/bash \
            --comment "Space LXD Dashboard Service User" \
            "${SPACE_USER}"
    success "User '${SPACE_USER}' berhasil dibuat."
  fi

  # Pastikan home dir ada dan dimiliki oleh user
  mkdir -p "${SPACE_HOME}/.ssh"
  chown -R "${SPACE_USER}:${SPACE_USER}" "${SPACE_HOME}"
  chmod 750 "${SPACE_HOME}"
  chmod 700 "${SPACE_HOME}/.ssh"

  SSH_KEY="${SPACE_HOME}/.ssh/id_ed25519"

  # Generate SSH key jika belum ada
  if [ ! -f "${SSH_KEY}" ]; then
    info "Membuat SSH key pair untuk user '${SPACE_USER}'..."
    sudo -u "${SPACE_USER}" ssh-keygen -t ed25519 \
      -C "space-lxd@$(hostname)" \
      -f "${SSH_KEY}" \
      -N "" -q
    success "SSH key pair berhasil dibuat: ${SSH_KEY}"
  else
    success "SSH key pair sudah ada: ${SSH_KEY}"
  fi

  # Tambahkan public key ke authorized_keys (untuk SSH lokal / node terminal)
  PUBKEY_FILE="${SSH_KEY}.pub"
  AUTH_KEYS="${SPACE_HOME}/.ssh/authorized_keys"

  if [ -f "${PUBKEY_FILE}" ]; then
    PUBKEY_CONTENT=$(cat "${PUBKEY_FILE}")
    if ! grep -qF "${PUBKEY_CONTENT}" "${AUTH_KEYS}" 2>/dev/null; then
      echo "${PUBKEY_CONTENT}" >> "${AUTH_KEYS}"
      success "Public key ditambahkan ke authorized_keys."
    fi
    chmod 600 "${AUTH_KEYS}"
    chown "${SPACE_USER}:${SPACE_USER}" "${AUTH_KEYS}"
  fi

  # Enable IPv4 Forwarding for Cross-Node Subnet Routing
  sysctl -w net.ipv4.ip_forward=1 &>/dev/null || true
  if ! grep -q "net.ipv4.ip_forward=1" /etc/sysctl.conf 2>/dev/null; then
    echo "net.ipv4.ip_forward=1" >> /etc/sysctl.conf
  fi

  # Simpan SSH key info ke config
  mkdir -p /etc/lxd-manager
  cat > /etc/lxd-manager/service-user.env << EOF
SPACE_USER="${SPACE_USER}"
SPACE_HOME="${SPACE_HOME}"
SSH_KEY="${SSH_KEY}"
SSH_PUBKEY="${SSH_KEY}.pub"
EOF
  chmod 600 /etc/lxd-manager/service-user.env

  success "Konfigurasi service user tersimpan di /etc/lxd-manager/service-user.env"
  if [ -f "${PUBKEY_FILE}" ]; then
    info "  📌 SSH Public Key: $(cat "${PUBKEY_FILE}")"
  fi
}

# Main execution
main() {
  detect_os
  check_root

  info "Menyiapkan service user..."
  setup_service_user

  info "Mengecek/install LXD..."
  check_lxd

  info "Menginstall Node.js LTS..."
  install_node_lts

  info "Menginstall Go terbaru..."
  install_golang_latest

  banner
  info "=== Installasi Space LXD Dashboard selesai ==="
  info "Root dir: ${ROOT_DIR}"
  info "Service user: ${SPACE_USER}"
  info "LXD socket: ${LXD_SOCKET:-not found}"
}

main "$@"
