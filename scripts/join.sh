#!/usr/bin/env bash
# Space LXD Agent Installer & Multi-Node Join Script
# Hybrid connectivity: works over public IP, LAN, Tailscale, or a domain.
# Usage:
#   curl -sSL http://master-url/join.sh | sudo bash -s -- --master http://master-url --token YOUR_TOKEN --name "Worker-01"

set -e

json_str() {
  local LC_ALL=C value="$1" control escaped
  value=${value//\\/\\\\}
  value=${value//\"/\\\"}
  while [[ $value =~ [$'\001'-$'\037'] ]]; do
    control="${BASH_REMATCH[0]}"
    printf -v escaped '\\u%04x' "'$control"
    value=${value//"$control"/"$escaped"}
  done
  printf '%s' "$value"
}

registration_payload() {
  printf '{"token":"%s","node_id":"%s","node_name":"%s","custom_ip_domain":"%s","ssh_pubkey":"%s"}' \
    "$(json_str "$TOKEN")" "$(json_str "$NODE_ID")" "$(json_str "$NODE_NAME")" \
    "$(json_str "$CUSTOM_IP_DOMAIN")" "$(json_str "$SSH_PUBKEY_CONTENT")"
}

R=$'\033[0m'; BD=$'\033[1m'
GRN=$'\033[38;5;42m'; CYN=$'\033[38;5;45m'; YLW=$'\033[38;5;220m'
RED=$'\033[38;5;196m'; DIM=$'\033[38;5;240m'

MASTER_URL=""
TOKEN=""
ENDPOINTS=""
NODE_NAME="$(hostname)"
SPACE_USER="space-lxd"
SPACE_HOME="/home/space-lxd"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --master)    MASTER_URL="$2"; shift 2 ;;
    --token)     TOKEN="$2"; shift 2 ;;
    --name)      NODE_NAME="$2"; shift 2 ;;
    --endpoints) ENDPOINTS="$2"; shift 2 ;;
    *) shift ;;
  esac
done

if [[ $EUID -ne 0 ]]; then
  echo "${RED}Error: Script ini harus dijalankan sebagai root (sudo bash)${R}"
  exit 1
fi

if [[ -z "$TOKEN" ]]; then
  echo "${RED}Error: Parameter --token wajib diisi.${R}"
  echo "Penggunaan: curl -sSL http://master:9090/join.sh | sudo bash -s -- --master http://master:9090 --token <TOKEN>"
  exit 1
fi

if [[ -z "$MASTER_URL" && -z "$ENDPOINTS" ]]; then
  echo "${RED}Error: Sertakan --master <url> atau --endpoints '<url1,url2,...>' untuk mencapaikan Master.${R}"
  exit 1
fi

echo "${CYN}${BD}🪐 SPACE LXD AGENT INSTALLER (Hybrid Mesh Ready)${R}"
echo "--------------------------------------------------------"
echo "  Master URL : ${MASTER_URL:-<auto-probe endpoints>}"
echo "  Node Name  : ${NODE_NAME}"
echo "--------------------------------------------------------"

prepare_snap_fuse() {
  if [[ "$(systemd-detect-virt --container 2>/dev/null)" == lxc && -c /dev/fuse ]] &&
     command -v apt-get >/dev/null && ! command -v squashfuse >/dev/null && ! command -v snapfuse >/dev/null; then
    echo "Installing squashfuse for Snap mounts in this LXC container..."
    apt-get install -y squashfuse && systemctl restart snapd
  fi
}

# ── Step 0: Deteksi & Self-Healing Inisialisasi LXD Daemon ──────────────────────
echo "${DIM}[1/6] Memeriksa keberadaan daemon LXD...${R}"
export PATH="/snap/bin:${PATH}"
if ! lxc storage list >/dev/null 2>&1; then
  echo "${YLW}⚠ LXD daemon belum aktif di node ini. Menginstall...${R}"
  # Ubuntu 22.04+ tidak punya paket `lxd` (daemonnya berupa snap);
  # `apt install lxc` hanya memasang tool LXC yang lama, bukan daemon LXD.
  INSTALLED=0
  if command -v apt-get &>/dev/null; then
    apt-get update >/dev/null 2>&1 || true
    command -v snap &>/dev/null || apt-get install -y snapd >/dev/null 2>&1 || true
    # lxd-installer membungkus snap lxd dan menyediakan shim /usr/sbin/lxc
    if apt-get install -y lxd-installer >/dev/null 2>&1; then
      if command -v snap &>/dev/null && prepare_snap_fuse; then
        timeout -k 5s 15m snap install lxd || true
      fi
    else
      # Debian / Ubuntu lama masih punya paket daemon `lxd`
      apt-get install -y lxd lvm2 >/dev/null 2>&1 || true
    fi
    lxc storage list >/dev/null 2>&1 && INSTALLED=1
  fi
  if [ "$INSTALLED" -ne 1 ] && command -v snap &>/dev/null; then
    if prepare_snap_fuse; then
      timeout -k 5s 15m snap install lxd || true
    fi
    lxc storage list >/dev/null 2>&1 && INSTALLED=1
  fi
  if [ "$INSTALLED" -ne 1 ] && command -v dnf &>/dev/null; then
    dnf install -y lxd lvm2 >/dev/null 2>&1 || true
    lxc storage list >/dev/null 2>&1 && INSTALLED=1
  fi
  if [ "$INSTALLED" -ne 1 ] && command -v yum &>/dev/null; then
    yum install -y lxd lvm2 >/dev/null 2>&1 || true
    lxc storage list >/dev/null 2>&1 && INSTALLED=1
  fi
  if [ "$INSTALLED" -ne 1 ] && command -v pacman &>/dev/null; then
    pacman -Sy --noconfirm lxd lvm2 >/dev/null 2>&1 || true
    lxc storage list >/dev/null 2>&1 && INSTALLED=1
  fi
  if [ "$INSTALLED" -ne 1 ] && command -v apk &>/dev/null; then
    apk add --no-cache lxd lvm2 >/dev/null 2>&1 || true
    lxc storage list >/dev/null 2>&1 && INSTALLED=1
  fi
  if [ "$INSTALLED" -ne 1 ] && command -v zypper &>/dev/null; then
    zypper --non-interactive install lxd lvm2 >/dev/null 2>&1 || true
    lxc storage list >/dev/null 2>&1 && INSTALLED=1
  fi

  if [ "$INSTALLED" -ne 1 ]; then
    echo "${RED}✗ Gagal menginstall daemon LXD. Jalankan manual: snap install lxd${R}"
    exit 1
  fi
else
  LXC_VER=$(lxc --version 2>/dev/null || echo "ok")
  echo "${GRN}✓ LXD Daemon terdeteksi (${LXC_VER}).${R}"
fi

# ── Best-Performance Storage Pool (ZFS > LVM-thin > dir, verified) ──────────────
# Pool dibuat eksplisit (bukan lewat `lxd init --auto`): alur auto ikut
# membuat bridge dan memundurkan pool kalau bridge gagal start.
# Tanpa `source=`: LXD membuat file loop sendiri di data directory-nya, sedangkan
# path loop custom ditolak ("Custom loop file locations are not supported").
if ! lxc storage list --format=csv 2>/dev/null | grep -q .; then
  POOL_OK=0
  if command -v zfs >/dev/null 2>&1 && command -v zpool >/dev/null 2>&1; then
    if lxc storage create default zfs zfs.pool_name=lxd size=10GiB >/dev/null 2>&1; then
      echo "${CYN}⚙ LXD storage pool: ZFS (best performance).${R}"
      POOL_OK=1
    fi
    lxc storage delete default >/dev/null 2>&1 || true
  fi
  if [ "$POOL_OK" -eq 0 ] && command -v lvcreate >/dev/null 2>&1; then
    if lxc storage create default lvm size=10GiB lvm.vg_name=lxd lvm.thinpool_name=lxd >/dev/null 2>&1; then
      echo "${CYN}⚙ LXD storage pool: LVM-thin (copy-on-write).${R}"
      POOL_OK=1
    fi
    lxc storage delete default >/dev/null 2>&1 || true
  fi
  if [ "$POOL_OK" -eq 0 ]; then
    echo "${YLW}⚠ ZFS/LVM unavailable or failed; using default (dir) storage.${R}"
    lxc storage create default dir >/dev/null 2>&1 || true
  fi
fi

if ! lxc storage list --format=csv 2>/dev/null | grep -q .; then
  echo "${RED}✗ LXD tidak memiliki storage pool. Periksa daemon LXD.${R}"
  exit 1
fi

# ── Managed bridge with NAT + DHCP ─────────────────────────────────────────────
# LXD selalu menjalankan dnsmasq untuk bridge ber-IPv4 dan bind ke
# <bridge-ip>:53 ("--listen-address"), bahkan dengan dns.mode=none. Kalau host
# sudah memakai port 53, listener gagal ("Address already in use") dan bridge
# tidak pernah start -- untuk semua subnet, jadi ganti subnet tidak menolong.
# Fallback terakhir mematikan listener DNS dnsmasq (port=0) tapi DHCP tetap jalan.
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


JOIN_RESOLVER="$(host_dns_resolver)"
JOIN_DHCP_ONLY="port=0
dhcp-option=option:dns-server,${JOIN_RESOLVER}"

join_try_network() { # $1 = label, rest = opsi lxc network create
  local label="$1"
  shift
  echo "${CYN}⚡ Constructing managed bridge 'lxdbr0' (${label})...${R}"
  if lxc network create lxdbr0 "$@" >/dev/null 2>&1; then
    return 0
  fi
  lxc network delete lxdbr0 >/dev/null 2>&1 || true
  return 1
}

if lxc network show lxdbr0 >/dev/null 2>&1; then
  if ! command -v ip >/dev/null 2>&1 || ip link show lxdbr0 >/dev/null 2>&1; then
    :
  else
    lxc network delete lxdbr0 >/dev/null 2>&1 || true
  fi
fi
if ! lxc network show lxdbr0 >/dev/null 2>&1; then
  NETWORK_OK=0
  join_try_network "auto subnet + managed DNS" \
    ipv4.address=auto ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=managed && NETWORK_OK=1
  if [ "$NETWORK_OK" -ne 1 ]; then
    join_try_network "fixed subnet + managed DNS" \
      ipv4.address=10.10.0.1/24 ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=managed && NETWORK_OK=1
  fi
  if [ "$NETWORK_OK" -ne 1 ]; then
    echo "${YLW}⚠ Bridge dengan DNS terkelola gagal. Listener di port 53 pada host ini:${R}"
    command -v ss >/dev/null 2>&1 && ss -ulpn 2>/dev/null | grep -E ':(53)\b' || true
    join_try_network "auto subnet + DHCP saja (tanpa port 53)" \
      ipv4.address=auto ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=none \
      "raw.dnsmasq=${JOIN_DHCP_ONLY}" && NETWORK_OK=1
  fi
  if [ "$NETWORK_OK" -ne 1 ]; then
    join_try_network "fixed subnet + DHCP saja (tanpa port 53)" \
      ipv4.address=10.10.0.1/24 ipv4.nat=true ipv4.dhcp=true ipv6.address=none dns.mode=none \
      "raw.dnsmasq=${JOIN_DHCP_ONLY}" && NETWORK_OK=1
  fi
  if [ "$NETWORK_OK" -ne 1 ]; then
    echo "${RED}✗ Gagal membuat network 'lxdbr0'. Periksa daemon LXD.${R}"
    exit 1
  fi
  echo "${CYN}⚙ Bridge 'lxdbr0' siap (NAT + DHCP).${R}"
fi

# Repair an existing lxdbr0: ensure NAT + DHCP (idempotent)
lxc network set lxdbr0 ipv4.nat=true 2>/dev/null || true
lxc network set lxdbr0 ipv4.dhcp=true 2>/dev/null || true
refresh_bridge_dns || echo "${YLW}⚠ Gagal memperbarui DNS DHCP lxdbr0.${R}" >&2
if ! configure_bridge_ufw; then
  echo "${RED}Could not configure UFW for LXD DHCP and outbound IPv4.${R}" >&2
  exit 1
fi

# ── Default profile MUST have root disk + eth0 pointing to lxdbr0 ─────────────
# Root disk device: pool wajib, "source" tidak boleh diisi (LXD menolaknya).
if ! lxc profile device get default root pool 2>/dev/null | grep -qx default; then
  lxc profile device remove default root >/dev/null 2>&1 || true
  lxc profile device add default root disk path=/ pool=default
fi
if ! lxc profile device get default eth0 parent 2>/dev/null | grep -qx lxdbr0; then
  lxc profile device remove default eth0 >/dev/null 2>&1 || true
  lxc profile device add default eth0 nic nictype=bridged parent=lxdbr0 name=eth0
fi

# ── Best-Performance Tuning: ZFS compression & no swap thrashing ──────────────
lxc storage set default zfs.compression=on 2>/dev/null || true
lxc profile set default limits.memory.swap=false 2>/dev/null || true

# Enable Kernel IPv4 Forwarding for NAT / Cross-Node / Tailscale Mesh Routing
sysctl -w net.ipv4.ip_forward=1 &>/dev/null || true
if ! grep -q "net.ipv4.ip_forward=1" /etc/sysctl.conf 2>/dev/null; then
  echo "net.ipv4.ip_forward=1" >> /etc/sysctl.conf
fi

# Self-check
if lxc profile device get default eth0 parent 2>/dev/null | grep -qx lxdbr0; then
  echo "${GRN}✓ Jaringan LXD siap: lxdbr0 (NAT+DHCP+DNS) + default profile eth0.${R}"
else
  echo "${YLW}⚠ Profile 'default' tidak memiliki eth0 di lxdbr0 — container mungkin tanpa jaringan.${R}"
fi

# ── Step 0b: Buat Dedicated Service User ────────────────────────────────────────
echo "${DIM}[2/6] Menyiapkan dedicated service user '${SPACE_USER}'...${R}"

if id "${SPACE_USER}" &>/dev/null; then
  echo "${GRN}✓ User '${SPACE_USER}' sudah ada.${R}"
else
  useradd --system \
          --home-dir "${SPACE_HOME}" \
          --create-home \
          --shell /bin/bash \
          --comment "Space LXD Agent Service User" \
          "${SPACE_USER}"
  echo "${GRN}✓ User '${SPACE_USER}' berhasil dibuat.${R}"
fi

# Setup home dir & permissions
mkdir -p "${SPACE_HOME}/.ssh"
chmod 750 "${SPACE_HOME}"
chmod 700 "${SPACE_HOME}/.ssh"
chown -R "${SPACE_USER}:${SPACE_USER}" "${SPACE_HOME}"

SSH_KEY="${SPACE_HOME}/.ssh/id_ed25519"

# Generate SSH key pair
if [ ! -f "${SSH_KEY}" ]; then
  sudo -u "${SPACE_USER}" ssh-keygen -t ed25519 \
    -C "space-lxd@${NODE_NAME}" \
    -f "${SSH_KEY}" \
    -N "" -q
  echo "${GRN}✓ SSH key pair dibuat: ${SSH_KEY}${R}"
else
  echo "${GRN}✓ SSH key pair sudah ada: ${SSH_KEY}${R}"
fi

# Tambahkan public key ke authorized_keys
AUTH_KEYS="${SPACE_HOME}/.ssh/authorized_keys"
PUBKEY_CONTENT=$(cat "${SSH_KEY}.pub" 2>/dev/null || echo "")
if [[ -n "${PUBKEY_CONTENT}" ]]; then
  if ! grep -qF "${PUBKEY_CONTENT}" "${AUTH_KEYS}" 2>/dev/null; then
    echo "${PUBKEY_CONTENT}" >> "${AUTH_KEYS}"
  fi
  chmod 600 "${AUTH_KEYS}"
  chown "${SPACE_USER}:${SPACE_USER}" "${AUTH_KEYS}"
fi

# Tambahkan ke grup lxd
if getent group lxd &>/dev/null; then
  usermod -aG lxd "${SPACE_USER}" 2>/dev/null || true
fi

# Simpan info
mkdir -p /etc/lxd-manager
cat > /etc/lxd-manager/service-user.env << ENVEOF
SPACE_USER="${SPACE_USER}"
SPACE_HOME="${SPACE_HOME}"
SSH_KEY="${SSH_KEY}"
SSH_PUBKEY="${SSH_KEY}.pub"
ENVEOF
chmod 600 /etc/lxd-manager/service-user.env

echo "${GRN}✓ Service user siap. SSH Public Key:${R}"
echo "  ${DIM}$(cat "${SSH_KEY}.pub" 2>/dev/null || echo 'N/A')${R}"

NODE_ID="node_$(cat /etc/machine-id 2>/dev/null || date +%s | cut -c1-10)"

# ── Step 0c: Tailscale Mesh (NAT traversal — works without a public IP) ─────────
echo "${DIM}🌐 Memeriksa Tailscale mesh (opsional)...${R}"
if ! command -v tailscale >/dev/null 2>&1; then
  echo "${YLW}⚠ Tailscale belum terpasang. Menginstall otomatis...${R}"
  if command -v apt-get >/dev/null 2>&1; then
    CODENAME=$(. /etc/os-release && echo "$VERSION_CODENAME")
    curl -fsSL "https://pkgs.tailscale.com/stable/ubuntu/${CODENAME}.noarmor.gpg" 2>/dev/null | tee /usr/share/keyrings/tailscale-archive-keyring.gpg >/dev/null 2>&1 || true
    curl -fsSL "https://pkgs.tailscale.com/stable/ubuntu/${CODENAME}.tailscale-list" 2>/dev/null | tee /etc/apt/sources.list.d/tailscale.list >/dev/null 2>&1 || true
    apt-get update >/dev/null 2>&1 || true
    apt-get install -y tailscale >/dev/null 2>&1 || true
  elif command -v dnf >/dev/null 2>&1 || command -v yum >/dev/null 2>&1; then
    dnf config-manager --add-repo https://pkgs.tailscale.com/stable/rhel/9/tailscale.repo >/dev/null 2>&1 || true
    dnf install -y tailscale >/dev/null 2>&1 || true
  elif command -v pacman >/dev/null 2>&1; then
    pacman -Sy --noconfirm tailscale >/dev/null 2>&1 || true
  elif command -v zypper >/dev/null 2>&1; then
    zypper --non-interactive install tailscale >/dev/null 2>&1 || true
  elif command -v apk >/dev/null 2>&1; then
    apk add --no-cache tailscale >/dev/null 2>&1 || true
  fi
fi

TAILSCALE_IP=""
TAILSCALE_HOST=""
if command -v tailscale >/dev/null 2>&1; then
  systemctl enable --now tailscaled >/dev/null 2>&1 || true
  if ! tailscale ip -4 >/dev/null 2>&1; then
    echo "${YLW}⏳ Tailscale perlu login sekali (one-time):${R}"
    echo "  ${CYN}  sudo tailscale up${R}"
    echo "  Setelah login, jalankan ulang perintah join ini agar node masuk tailnet."
  else
    TAILSCALE_IP=$(tailscale ip -4 2>/dev/null | head -n1)
    TS_DNS=$(tailscale status --json 2>/dev/null | grep -o '"DNSName":"[^"]*' | head -n1 | cut -d'"' -f4 | sed 's/\.$//')
    [ -n "$TS_DNS" ] && TAILSCALE_HOST="$TS_DNS"
    echo "${GRN}✓ Tailscale aktif: ${TAILSCALE_HOST:-$TAILSCALE_IP}${R}"
  fi
fi

# Auto-fill custom_ip_domain so the master can reach this node over the mesh (SSH fallback)
CUSTOM_IP_DOMAIN="${TAILSCALE_HOST:-$TAILSCALE_IP}"

# Sudo requires root-owned drop-ins to use mode 0440. Repair only root-owned
# files; fail here, before consuming the one-time join token, if the policy is invalid.
if [ -d /etc/sudoers.d ]; then
  while IFS= read -r -d '' sudoers_file; do
    if [[ "$(stat -c '%a' "$sudoers_file")" != 440 ]]; then
      chmod 0440 "$sudoers_file"
      echo "${YLW}⚠ Permission sudoers $(basename "$sudoers_file") diamankan ke 0440.${R}"
    fi
  done < <(find /etc/sudoers.d -maxdepth 1 -type f -user root -print0)
fi
if ! visudo -c; then
  echo "${RED}✗ Konfigurasi sudoers tidak valid; token join belum digunakan.${R}" >&2
  exit 1
fi

# ── Step 1: Verification & Token Exchange (auto-probe reachable master) ────────
echo "${DIM}[3/6] Verifikasi registrasi token dengan Master...${R}"

# Candidate master URLs come from --master and --endpoints.
CANDIDATES=()
[ -n "$MASTER_URL" ] && CANDIDATES+=("$MASTER_URL")
if [ -n "$ENDPOINTS" ]; then
  IFS=',' read -r -a EP_LIST <<< "$ENDPOINTS"
  for EP in "${EP_LIST[@]}"; do
    EP="$(echo "$EP" | tr -d ' \n\r')"
    [ -n "$EP" ] && CANDIDATES+=("$EP")
  done
fi

# Deduplicate (strip trailing slashes)
declare -A SEEN=()
DEDUPED=()
for C in "${CANDIDATES[@]}"; do
  C="$(echo "$C" | sed 's#/*$##')"
  if [ -n "$C" ] && [ -z "${SEEN[$C]}" ]; then
    SEEN["$C"]=1
    DEDUPED+=("$C")
  fi
done

# Sertakan public key saat registrasi agar Master bisa catat untuk SSH
SSH_PUBKEY_CONTENT=$(cat "${SSH_KEY}.pub" 2>/dev/null || echo "")

REG_PAYLOAD="$(registration_payload)"
REG_RESP=""
REG_MASTER=""
for CAND in "${DEDUPED[@]}"; do
  echo "${DIM}  → Mencoba Master: ${CAND}${R}"
  if REG_RESP=$(curl -fsS -m 8 -X POST "${CAND}/api/nodes/register" \
    -H "Content-Type: application/json" --data-binary "$REG_PAYLOAD") && [[ -n "$REG_RESP" ]]; then
    REG_MASTER="$CAND"
    break
  fi
done
unset REG_PAYLOAD

if [[ -z "$REG_MASTER" ]]; then
  echo "${RED}✗ Registrasi gagal di semua endpoint Master.${R}"
  echo "  Endpoint yang dicoba: ${DEDUPED[*]}"
  echo "  Pastikan token valid dan salah satu endpoint dapat dijangkau node ini."
  exit 1
fi

# MASTER_URL = the endpoint that worked (used for downloads); agent keeps all candidates
MASTER_URL="${REG_MASTER}"
AGENT_MASTER_URLS="$(IFS=','; echo "${DEDUPED[*]}")"

SECRET_TOKEN=$(echo "$REG_RESP" | grep -o '"secret_token":"[^"]*' | cut -d'"' -f4 || echo "")
if [[ -z "$SECRET_TOKEN" ]]; then
  SECRET_TOKEN="${TOKEN}"
fi

echo "${GRN}✓ Registrasi berhasil! Node ID: ${NODE_ID}${R}"
echo "${GRN}✓ Master terhubung via: ${MASTER_URL}${R}"

# ── Step 2: Directories & Agent Env Setup ─────────────────────────────────────
echo "${DIM}[4/6] Menyiapkan direktori & file konfigurasi aman...${R}"
mkdir -p /etc/lxd-manager /usr/local/bin /usr/local/sbin

# Auto-detect LXD/Incus daemon socket path
LXD_SOCKET="/var/lib/lxd/unix.socket"
for _s in /var/snap/lxd/common/lxd/unix.socket /var/lib/lxd/unix.socket /var/lib/incus/unix.socket; do
  if [ -S "$_s" ]; then
    LXD_SOCKET="$_s"
    break
  fi
done

# ── Step 3: Agent Binary Download ──────────────────────────────────────────────
echo "${DIM}[5/6] Mendownload binary lxd-manager-agent dari Master...${R}"
case "$(uname -m)" in
  x86_64) AGENT_ARCH=amd64 ;;
  aarch64|arm64) AGENT_ARCH=arm64 ;;
  *) echo "${RED}✗ Arsitektur worker tidak didukung: $(uname -m).${R}" >&2; exit 1 ;;
esac
agent_binary=/usr/local/bin/lxd-manager-agent
agent_stage="$(mktemp /usr/local/bin/.lxd-manager-agent.XXXXXX)"
upgrade_stage="${agent_stage}.upgrade"
trap 'rm -f -- "$agent_stage" "$upgrade_stage"' EXIT
if ! curl -fsSL "${MASTER_URL}/downloads/lxd-manager-agent?arch=${AGENT_ARCH}" -o "$agent_stage"; then
  echo "${RED}✗ Binary agent gagal diunduh dari master.${R}" >&2
  exit 1
fi
chmod 0755 "$agent_stage"
if ! agent_version="$(timeout 5s "$agent_stage" --version)" ||
   [[ ! "$agent_version" =~ ^space-lxd-agent\ ([a-f0-9]{40}|development)$ ]]; then
  echo "${RED}✗ Binary agent dari master tidak bisa dijalankan atau belum mendukung pelaporan versi. Periksa versi dan arsitektur master serta worker.${R}" >&2
  exit 1
fi
mv -T -- "$agent_stage" "$agent_binary"
echo "  Agent version: $agent_version"

if ! curl -fsSL "${MASTER_URL}/upgrade-agent.sh" -o "$upgrade_stage"; then
  echo "${RED}✗ Helper pembaruan worker gagal diunduh dari master.${R}" >&2
  exit 1
fi
install -o root -g root -m 0755 "$upgrade_stage" /usr/local/sbin/space-lxd-agent-upgrade

cat > /etc/lxd-manager/agent.env << EOF
MASTER_URL="${AGENT_MASTER_URLS}"
NODE_ID="${NODE_ID}"
NODE_NAME="${NODE_NAME}"
AGENT_SECRET="${SECRET_TOKEN}"
LXD_SOCKET="${LXD_SOCKET}"
SPACE_USER="${SPACE_USER}"
SPACE_HOME="${SPACE_HOME}"
EOF

chmod 600 /etc/lxd-manager/agent.env

# The service account may request only the fixed, root-owned update helper.
UPDATE_DIR=/var/lib/lxd-manager-agent-update
install -d -o "${SPACE_USER}" -g "${SPACE_USER}" -m 0700 "$UPDATE_DIR"
sudoers_tmp="$(mktemp /etc/sudoers.d/.space-lxd-agent-update.XXXXXX)"
printf '%s ALL=(root) NOPASSWD: /usr/bin/systemd-run --quiet --wait --collect --unit=space-lxd-agent-upgrade --property=Type=oneshot /usr/local/sbin/space-lxd-agent-upgrade\n' "${SPACE_USER}" > "$sudoers_tmp"
chmod 0440 "$sudoers_tmp"
if ! visudo -cf "$sudoers_tmp"; then
  rm -f -- "$sudoers_tmp"
  echo "${RED}✗ Konfigurasi sudoers pembaruan worker tidak valid.${R}" >&2
  exit 1
fi
mv -f -- "$sudoers_tmp" /etc/sudoers.d/space-lxd-agent-update
visudo -c >/dev/null

# ── Step 4: Systemd Service Installation & Auto-Start ──────────────────────────
echo "${DIM}[6/6] Memasang & mengaktifkan Systemd Auto-Recovery Service...${R}"
cat > /etc/systemd/system/lxd-manager-agent.service << EOF
[Unit]
Description=Space LXD Worker Agent Node
After=network-online.target lxd.service
Wants=network-online.target lxd.service

[Service]
Type=simple
User=${SPACE_USER}
Group=${SPACE_USER}
EnvironmentFile=/etc/lxd-manager/agent.env
Environment="HOME=${SPACE_HOME}"
ExecStart=/usr/local/bin/lxd-manager-agent
Restart=always
RestartSec=5
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
if ! systemctl enable lxd-manager-agent ||
   ! systemctl restart lxd-manager-agent ||
   ! systemctl is-active --quiet lxd-manager-agent; then
  echo "${RED}✗ Service lxd-manager-agent gagal aktif. Periksa: journalctl -u lxd-manager-agent${R}" >&2
  exit 1
fi

agent_started=false
for _ in {1..10}; do
  agent_pid="$(systemctl show --property=MainPID --value lxd-manager-agent)"
  if [[ "$agent_pid" =~ ^[1-9][0-9]*$ ]] && [[ "/proc/$agent_pid/exe" -ef "$agent_binary" ]]; then
    agent_started=true
    break
  fi
  sleep .2
done
if [[ "$agent_started" != true ]]; then
  echo "${RED}✗ Service belum menjalankan binary agent yang baru dipasang.${R}" >&2
  exit 1
fi

echo "--------------------------------------------------------"
echo "${GRN}${BD}✅ WORKER TERDAFTAR DAN SERVICE AGENT AKTIF${R}"
echo "  Periksa status koneksi node '${NODE_NAME}' di dashboard Master."
echo "  Service User  : ${SPACE_USER} (Home: ${SPACE_HOME})"
echo "  SSH Public Key: $(cat "${SSH_KEY}.pub" 2>/dev/null | cut -d' ' -f1-2 | cut -c1-60)..."
echo "  Service Status: systemctl status lxd-manager-agent"
echo "--------------------------------------------------------"
