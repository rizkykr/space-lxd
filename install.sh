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

# FIX 2: LXD installation - try multiple methods in order
# 1. snap (preferred if available)
# 2. dnf/yum (distro packages)
# 3. Fallback with warning
install_lxd() {
  info "Checking LXD daemon installation..."

  # Check if already installed
  if command -v lxc >/dev/null 2>&1; then
    LXC_VER=$(lxc --version 2>/dev/null || echo "ok")
    success "LXD CLI (lxc) found: ${LXC_VER}"
    return 0
  fi

  # Method 1: snap (Ubuntu/Fedora with snap)
  if command -v snap >/dev/null 2>&1; then
    info "Installing LXD via snap..."
    if snap install lxd 2>/dev/null; then
      success "LXD installed via snap!"
      refresh_snap_path
      return 0
    else
      warn "snap install failed, trying --classic..."
      if snap install lxd --classic 2>/dev/null; then
        success "LXD installed via snap (classic)!"
        refresh_snap_path
        return 0
      fi
    fi
  fi

  # Method 2: dnf (Fedora / RHEL 9+)
  if command -v dnf >/dev/null 2>&1; then
    info "Installing LXD via dnf..."
    if dnf install -y lxd lvm2 2>/dev/null; then
      success "LXD installed via dnf!"
      return 0
    fi
  fi

  # Method 3: yum (RHEL / CentOS)
  if command -v yum >/dev/null 2>&1; then
    info "Installing LXD via yum..."
    if yum install -y lxd lvm2 2>/dev/null; then
      success "LXD installed via yum!"
      return 0
    fi
  fi

  # Method 4: apt-get (Ubuntu/Debian) - with PPA label change handling
  if command -v apt-get >/dev/null 2>&1; then
    info "Installing LXD via apt-get..."
    # lxd lives in the universe repo on Ubuntu, enable it first
    if command -v add-apt-repository >/dev/null 2>&1; then
      add-apt-repository -y universe >/dev/null 2>&1 || true
    fi
    # --allow-releaseinfo-change accepts PPA label changes (e.g. ondrej/php)
    apt-get update --allow-releaseinfo-change 2>/dev/null || apt-get update 2>/dev/null || true
    if apt-get install -y lxd lvm2 2>/dev/null; then
      success "LXD installed via apt-get!"
      return 0
    fi
    if apt-get install -y lxc lvm2 2>/dev/null; then
      success "LXD client installed via apt-get!"
      return 0
    fi
  fi

  warn "LXD not auto-installable via package manager - will configure later if already present"
  return 1
}

# FIX 3: Wait for LXD daemon to be ready
wait_lxd_ready() {
  for _ in $(seq 1 30); do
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

# FIX 3 continued: Configure LXD after installation
configure_lxd() {
  LXD_SOCKET="$(detect_lxd_socket)"

  if ! wait_lxd_ready; then
    error "LXD daemon tidak merespons setelah 30 detik (socket: ${LXD_SOCKET}). Periksa: journalctl -u lxd"
  fi

  # ── 1. Storage pool (only when LXD is not initialized yet) ───────────────────
  if ! lxc storage list --format=csv 2>/dev/null | grep -q .; then
    # Try ZFS first (best performance)
    if command -v zfs >/dev/null 2>&1 && command -v zpool >/dev/null 2>&1 &&
       lxd init --auto --storage-backend=zfs --storage-create-loop=10GB --storage-pool=default >/dev/null 2>&1 &&
       lxc storage list --format=csv 2>/dev/null | grep -q .; then
      info "LXD initialized with ZFS storage pool (best performance)."
    elif command -v lvcreate >/dev/null 2>&1 &&
         lxd init --auto --storage-backend=lvm --storage-create-loop=10GB --storage-pool=default >/dev/null 2>&1 &&
         lxc storage list --format=csv 2>/dev/null | grep -q .; then
      info "LXD initialized with LVM-thin storage pool (copy-on-write)."
    else
      warn "ZFS/LVM tidak tersedia atau gagal; menginisialisasi LXD dengan storage default (dir)."
      if ! lxd init --auto; then
        error "Gagal menginisialisasi LXD (lxd init --auto). Periksa daemon LXD."
      fi
    fi
  fi

  if ! lxc storage list --format=csv 2>/dev/null | grep -q .; then
    error "LXD tidak memiliki storage pool. Periksa daemon LXD."
  fi

  # ── 2. Managed bridge with NAT + DHCP (auto subnet, avoids collisions) ────────
  if ! lxc network show lxdbr0 >/dev/null 2>&1; then
    info "Membuat managed bridge 'lxdbr0' (NAT + DHCP + DNS)..."
    if ! lxc network create lxdbr0 \
        ipv4.address=auto \
        ipv4.nat=true \
        ipv4.dhcp=true \
        ipv6.address=auto \
        ipv6.nat=true \
        dns.mode=managed; then
      error "Gagal membuat network 'lxdbr0'. Periksa daemon LXD."
    fi
  fi

  # Repair an existing lxdbr0: ensure NAT + DHCP + managed DNS (idempotent)
  lxc network set lxdbr0 ipv4.nat=true 2>/dev/null || true
  lxc network set lxdbr0 ipv4.dhcp=true 2>/dev/null || true
  lxc network set lxdbr0 dns.mode=managed 2>/dev/null || true

  # ── 3. Default profile MUST have eth0 pointing to lxdbr0 ─────────────────────
  if ! lxc profile device get default eth0 parent 2>/dev/null | grep -qx lxdbr0; then
    lxc profile device remove default eth0 >/dev/null 2>&1 || true
    lxc profile device add default eth0 nictype=bridged parent=lxdbr0 name=eth0
  fi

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
    info "Jaringan LXD siap: lxdbr0 (NAT+DHCP+DNS) + default profile eth0 ✓"
  else
    warn "Profile 'default' tidak memiliki eth0 di lxdbr0 — container mungkin tanpa jaringan."
  fi
}

check_lxd() {
  info "Checking LXD daemon installation..."
  if ! install_lxd; then
    error "Gagal menginstall LXD. Install manual: snap install lxd | atau tambahkan repo LXD untuk distro Anda."
  fi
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
