#!/usr/bin/env bash
# ==============================================================================
# Space LXD - shared installer helpers
# ==============================================================================
# Sourced by install.sh and scripts/join.sh. Never executed on its own.
#
# This file holds every step that both installers need, so the master and the
# worker cannot drift apart (they used to carry two copies of the LXD setup,
# which is how the worker ended up with a bridge the master did not have).
#
# It sets no shell options: the sourcing script owns them.
# ==============================================================================

SPACE_LXD_COMMON_LOADED=1

SL_COLOR_RESET="\033[0m"
SL_COLOR_GREEN="\033[1;32m"
SL_COLOR_CYAN="\033[1;36m"
SL_COLOR_YELLOW="\033[1;33m"
SL_COLOR_RED="\033[1;31m"

sl_info() { echo -e "${SL_COLOR_CYAN}[INFO]${SL_COLOR_RESET} $1"; }
sl_ok()   { echo -e "${SL_COLOR_GREEN}[ OK ]${SL_COLOR_RESET} $1"; }
sl_warn() { echo -e "${SL_COLOR_YELLOW}[WARN]${SL_COLOR_RESET} $1"; }
sl_die()  { echo -e "${SL_COLOR_RED}[FAIL]${SL_COLOR_RESET} $1" >&2; exit 1; }

# ── Locations (overridable so the installers can be tested) ────────────────────
SPACE_LXD_APP_DIR="${SPACE_LXD_APP_DIR:-/opt/space-lxd}"
SPACE_LXD_STATE_DIR="${SPACE_LXD_STATE_DIR:-/var/lib/space-lxd}"
SPACE_LXD_ETC_DIR="${SPACE_LXD_ETC_DIR:-/etc}"
SPACE_LXD_BIN_DIR="${SPACE_LXD_BIN_DIR:-/usr/local/bin}"
SPACE_LXD_OS_RELEASE="${SPACE_LXD_OS_RELEASE:-/etc/os-release}"
SPACE_LXD_USER="${SPACE_LXD_USER:-space-lxd}"
SPACE_LXD_RELEASE_BASE="${SPACE_LXD_RELEASE_BASE:-https://github.com/rizkykr/space-lxd/releases/latest/download}"
SPACE_LXD_REPO_URL="${SPACE_LXD_REPO_URL:-https://github.com/rizkykr/space-lxd}"

# ── Distribution detection ────────────────────────────────────────────────────
# OS_FAMILY is one of: debian | rhel | unsupported.
detect_os_family() {
  OS_ID=""; OS_VERSION_ID=""; OS_CODENAME=""; OS_NAME=""; OS_FAMILY="unsupported"

  if [ -f "$SPACE_LXD_OS_RELEASE" ]; then
    # shellcheck disable=SC1090
    . "$SPACE_LXD_OS_RELEASE"
  fi

  OS_ID="${ID:-}"
  OS_VERSION_ID="${VERSION_ID:-}"
  OS_CODENAME="${VERSION_CODENAME:-}"
  OS_NAME="${NAME:-}"

  case "$OS_ID" in
    ubuntu|debian|linuxmint|pop|elementary|raspbian)
      OS_FAMILY="debian" ;;
    rhel|rocky|almalinux|centos|fedora|ol|oracle|scientific)
      OS_FAMILY="rhel" ;;
    *)
      OS_FAMILY="unsupported" ;;
  esac
}

# detect_arch prints amd64 or arm64, empty for an unsupported architecture.
detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) echo "" ;;
  esac
}

# Snap installs its CLI under /snap/bin, which is often missing from a root
# shell PATH.
refresh_snap_path() {
  if [ -d /snap/bin ]; then
    export PATH="/snap/bin:${PATH}"
    if [ ! -f "${SPACE_LXD_ETC_DIR}/profile.d/snap.sh" ]; then
      mkdir -p "${SPACE_LXD_ETC_DIR}/profile.d" 2>/dev/null || true
      echo 'export PATH="/snap/bin:${PATH}"' > "${SPACE_LXD_ETC_DIR}/profile.d/snap.sh" 2>/dev/null || true
      chmod +x "${SPACE_LXD_ETC_DIR}/profile.d/snap.sh" 2>/dev/null || true
    fi
  fi
}

# ── LXD daemon ────────────────────────────────────────────────────────────────
# The daemon must answer, not just the client binary: `apt install lxc` ships
# the client only, and Ubuntu 22.04+ has no `lxd` deb package at all.
lxd_daemon_running() {
  command -v lxc >/dev/null 2>&1 && lxc storage list >/dev/null 2>&1
}

# install_lxd returns 0 when the daemon is usable, 2 when this family has no
# LXD package (the RHEL family) and 1 when the install failed.
install_lxd() {
  refresh_snap_path

  if lxd_daemon_running; then
    sl_ok "LXD daemon sudah berjalan: $(lxc --version 2>/dev/null || echo ok)"
    return 0
  fi

  case "$OS_FAMILY" in
    debian)
      if command -v apt-get >/dev/null 2>&1; then
        sl_info "Menginstall LXD via apt-get..."
        # --allow-releaseinfo-change accepts PPA label changes (ondrej/php)
        apt-get update --allow-releaseinfo-change >/dev/null 2>&1 || apt-get update >/dev/null 2>&1 || true
        # Ubuntu 22.04+ dropped the `lxd` deb package: the daemon is the lxd
        # snap and snapd is what pulls it in.
        if ! command -v snap >/dev/null 2>&1; then
          apt-get install -y snapd || true
        fi
        # `lxd-installer` is the Ubuntu wrapper: it ships /usr/sbin/lxc shims so
        # the CLI also resolves for non-login shells (ssh, systemd services).
        if apt-get install -y lxd-installer; then
          if command -v snap >/dev/null 2>&1; then
            snap install lxd >/dev/null 2>&1 || true
          fi
          refresh_snap_path
          sl_ok "LXD terpasang via apt-get (lxd-installer)."
          return 0
        fi
        # Debian and older Ubuntu still ship the daemon as a deb package.
        if apt-get install -y lxd lvm2; then
          sl_ok "LXD terpasang via apt-get."
          return 0
        fi
      fi
      # Snap fallback for the remaining cases.
      if command -v snap >/dev/null 2>&1; then
        sl_info "Menginstall LXD via snap..."
        snap install lxd >/dev/null 2>&1 || snap install lxd --classic >/dev/null 2>&1 || true
        refresh_snap_path
        if lxd_daemon_running; then
          sl_ok "LXD terpasang via snap."
          return 0
        fi
      fi
      ;;
    rhel)
      # Verified against the EPEL 8 and EPEL 9 primary indexes: there is no
      # `lxd` package for the RHEL family (Fedora ships Incus, not LXD).
      sl_warn "Tidak ada paket daemon LXD untuk keluarga RHEL (EPEL 8/9 tidak memuat 'lxd')."
      sl_warn "Dashboard dan agent tetap terpasang, tetapi node ini tidak bisa menjalankan container."
      return 2
      ;;
    *)
      sl_warn "Distro '${OS_ID:-unknown}' tidak punya paket LXD yang didukung."
      return 1
      ;;
  esac

  sl_warn "Gagal menginstall daemon LXD."
  return 1
}

# Wait for the LXD daemon to be ready.
wait_lxd_ready() {
  command -v lxc >/dev/null 2>&1 || return 1
  local i
  for i in $(seq 1 60); do
    if lxc storage list >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  return 1
}

# Detect the LXD socket path.
detect_lxd_socket() {
  local s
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
      sl_info "LXD storage pool: ZFS (best performance)."
      return 0
    fi
    lxc storage delete default >/dev/null 2>&1 || true
  fi

  if command -v lvcreate >/dev/null 2>&1; then
    if lxc storage create default lvm size=10GiB lvm.vg_name=lxd lvm.thinpool_name=lxd; then
      sl_info "LXD storage pool: LVM-thin (copy-on-write)."
      return 0
    fi
    lxc storage delete default >/dev/null 2>&1 || true
  fi

  sl_warn "ZFS/LVM tidak tersedia atau gagal; memakai storage pool dir."
  lxc storage create default dir
}

# A resolver that containers can reach: the host's real upstream when
# systemd-resolved only exposes a loopback stub (127.0.0.53).
host_dns_resolver() {
  local f ns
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
  sl_info "Membuat managed bridge 'lxdbr0' (${label})..."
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

  sl_warn "Bridge dengan DNS terkelola gagal. Listener di port 53 pada host ini:"
  show_port_53_holders

  local dhcp_only="port=0
dhcp-option=option:dns-server,${resolver}"

  if try_lxd_network "auto subnet + DHCP saja (tanpa port 53)" \
      ipv4.address=auto ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=none \
      "raw.dnsmasq=${dhcp_only}"; then
    sl_warn "Bridge memakai DHCP saja (DNS host: ${resolver}); container memakai resolver tersebut."
    return 0
  fi

  if try_lxd_network "fixed subnet + DHCP saja (tanpa port 53)" \
      ipv4.address=10.10.0.1/24 ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=none \
      "raw.dnsmasq=${dhcp_only}"; then
    sl_warn "Bridge memakai DHCP saja (DNS host: ${resolver}); container memakai resolver tersebut."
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

# Configure LXD after the daemon is installed.
configure_lxd() {
  LXD_SOCKET="$(detect_lxd_socket)"

  if ! wait_lxd_ready; then
    sl_warn "LXD daemon tidak merespons setelah 60 detik (socket: ${LXD_SOCKET})."
    sl_warn "Periksa: journalctl -u snap.lxd.daemon (snap) atau journalctl -u lxd (deb)."
    return 1
  fi

  if ! ensure_lxd_storage; then
    sl_warn "Gagal membuat storage pool LXD. Periksa daemon LXD."
    return 1
  fi

  if ! lxc storage list --format=csv 2>/dev/null | grep -q .; then
    sl_warn "LXD tidak memiliki storage pool. Periksa daemon LXD."
    return 1
  fi

  # A missing bridge must not abort the whole install: the daemon and the
  # storage pool are already usable, only instance networking is missing.
  local bridge_ready=1
  if ! ensure_lxd_network; then
    bridge_ready=0
    sl_warn "Gagal membuat network 'lxdbr0'. LXD daemon tetap terinstal; perbaiki bridge lalu jalankan ulang installer."
    sl_warn "Cek: journalctl -u snap.lxd.daemon | tail -30 && lxc network list"
  fi

  if [ "$bridge_ready" -eq 1 ]; then
    lxc network set lxdbr0 ipv4.nat=true 2>/dev/null || true
    lxc network set lxdbr0 ipv4.dhcp=true 2>/dev/null || true
  fi

  ensure_default_profile "$bridge_ready"

  # Best-performance tuning (best-effort).
  lxc storage set default zfs.compression=on 2>/dev/null || true
  lxc profile set default limits.memory.swap=false 2>/dev/null || true

  enable_ip_forwarding

  if lxc profile device get default eth0 parent 2>/dev/null | grep -qx lxdbr0; then
    if lxc network get lxdbr0 dns.mode 2>/dev/null | grep -qx none; then
      sl_ok "Jaringan LXD siap: lxdbr0 (NAT+DHCP, DNS host) + default profile eth0"
    else
      sl_ok "Jaringan LXD siap: lxdbr0 (NAT+DHCP+DNS) + default profile eth0"
    fi
  else
    sl_warn "Profile 'default' tidak memiliki eth0 di lxdbr0 - container mungkin tanpa jaringan."
  fi

  return 0
}

# Kernel IPv4 forwarding for NAT and cross-node routing.
enable_ip_forwarding() {
  sysctl -w net.ipv4.ip_forward=1 >/dev/null 2>&1 || true
  local conf="${SPACE_LXD_ETC_DIR}/sysctl.d/99-space-lxd.conf"
  mkdir -p "${SPACE_LXD_ETC_DIR}/sysctl.d" 2>/dev/null || true
  if [ ! -f "$conf" ] || ! grep -q "net.ipv4.ip_forward=1" "$conf" 2>/dev/null; then
    echo "net.ipv4.ip_forward=1" >> "$conf" 2>/dev/null || true
  fi
}

# ── Service user ──────────────────────────────────────────────────────────────
setup_service_user() {
  local home="${SPACE_LXD_STATE_DIR}"
  sl_info "Menyiapkan dedicated service user '${SPACE_LXD_USER}'..."

  mkdir -p "$home"

  if ! id "${SPACE_LXD_USER}" >/dev/null 2>&1; then
    if ! useradd --system \
          --home-dir "$home" \
          --create-home \
          --shell /bin/bash \
          --comment "Space LXD Service User" \
          "${SPACE_LXD_USER}"; then
      sl_die "Gagal membuat user '${SPACE_LXD_USER}'."
    fi
    sl_ok "User '${SPACE_LXD_USER}' berhasil dibuat."
  else
    sl_ok "User '${SPACE_LXD_USER}' sudah ada."
  fi

  mkdir -p "${home}/.ssh"
  chmod 750 "$home" 2>/dev/null || true
  chmod 700 "${home}/.ssh" 2>/dev/null || true
  chown -R "${SPACE_LXD_USER}:${SPACE_LXD_USER}" "$home" 2>/dev/null || true

  local ssh_key="${home}/.ssh/id_ed25519"
  if [ ! -f "$ssh_key" ]; then
    sl_info "Membuat SSH key pair untuk user '${SPACE_LXD_USER}'..."
    if command -v ssh-keygen >/dev/null 2>&1; then
      sudo -u "${SPACE_LXD_USER}" ssh-keygen -t ed25519 \
        -C "space-lxd@$(hostname)" \
        -f "$ssh_key" \
        -N "" -q || sl_warn "Gagal membuat SSH key (terminal lokal mungkin tidak tersedia)."
    fi
  fi

  local pub="${ssh_key}.pub"
  local auth="${home}/.ssh/authorized_keys"
  if [ -f "$pub" ]; then
    if ! grep -qF "$(cat "$pub")" "$auth" 2>/dev/null; then
      cat "$pub" >> "$auth"
    fi
    chmod 600 "$auth" 2>/dev/null || true
    chown "${SPACE_LXD_USER}:${SPACE_LXD_USER}" "$auth" 2>/dev/null || true
  fi

  # The service user talks to the LXD socket through the lxd group. The group
  # must exist before the unit is enabled, otherwise every LXD call is EACCES.
  if ! getent group lxd >/dev/null 2>&1; then
    if command -v groupadd >/dev/null 2>&1; then
      groupadd -r lxd 2>/dev/null || true
    fi
  fi
  if getent group lxd >/dev/null 2>&1; then
    usermod -aG lxd "${SPACE_LXD_USER}" 2>/dev/null || true
  fi

  mkdir -p "${SPACE_LXD_ETC_DIR}/lxd-manager"
  cat > "${SPACE_LXD_ETC_DIR}/lxd-manager/service-user.env" << EOF
SPACE_USER="${SPACE_LXD_USER}"
SPACE_HOME="${home}"
SSH_KEY="${ssh_key}"
SSH_PUBKEY="${pub}"
EOF
  chmod 600 "${SPACE_LXD_ETC_DIR}/lxd-manager/service-user.env" 2>/dev/null || true

  sl_ok "Konfigurasi service user tersimpan di ${SPACE_LXD_ETC_DIR}/lxd-manager/service-user.env"
}

# ── Download helpers ──────────────────────────────────────────────────────────
# http_download <url> <dest>
http_download() {
  curl -fsSL --retry 3 --retry-delay 2 "$1" -o "$2"
}

# verify_sha256 <file> <expected-hex>
verify_sha256() {
  local actual expected
  actual="$(sha256sum "$1" 2>/dev/null | cut -d' ' -f1)"
  expected="$(printf '%s' "$2" | tr -d '\r\n' | cut -d' ' -f1)"
  [ -n "$actual" ] && [ -n "$expected" ] || return 1
  [ "$(printf '%s' "$actual" | tr 'A-Z' 'a-z')" = "$(printf '%s' "$expected" | tr 'A-Z' 'a-z')" ]
}

# install_agent_binary <base-url> <dest>
#
# The master serves the agent per architecture plus a checksum. The binary is
# written to a temp file first: a truncated download must never end up as an
# executable that systemd tries to start.
install_agent_binary() {
  local base="$1" dest="$2"
  local arch tmp sum expected
  arch="$(detect_arch)"
  if [ -z "$arch" ]; then
    sl_warn "Arsitektur tidak didukung: $(uname -m)"
    return 1
  fi

  tmp="$(mktemp)" || return 1
  sum="${tmp}.sha256"

  if ! http_download "${base}/downloads/lxd-manager-agent?arch=${arch}" "$tmp"; then
    sl_warn "Binary agent untuk ${arch} tidak tersedia di ${base}."
    rm -f "$tmp" "$sum"
    return 1
  fi

  if ! http_download "${base}/downloads/lxd-manager-agent.sha256?arch=${arch}" "$sum"; then
    sl_warn "Checksum agent tidak tersedia di ${base}."
    rm -f "$tmp" "$sum"
    return 1
  fi

  expected="$(cut -d' ' -f1 < "$sum" | tr -d '\r\n')"
  if ! verify_sha256 "$tmp" "$expected"; then
    sl_warn "Checksum agent tidak cocok - instalasi dibatalkan."
    rm -f "$tmp" "$sum"
    return 1
  fi

  mkdir -p "$(dirname "$dest")"
  chmod 0755 "$tmp"
  mv -f "$tmp" "$dest"
  rm -f "$sum"
  sl_ok "Agent terpasang: ${dest}"
  return 0
}
