#!/usr/bin/env bash
# ==============================================================================
# Space LXD Dashboard - Clean Uninstall & Data Purge Script
# Opsi: Uninstall lokal saja, atau uninstall ke seluruh node cluster
# ==============================================================================

set -euo pipefail

COLOR_RESET="" COLOR_RED="" COLOR_YELLOW="" COLOR_GREEN="" COLOR_BOLD="" COLOR_CYAN=""
if [[ -t 1 && ${TERM:-dumb} != dumb && -z "${NO_COLOR:-}" ]]; then
  COLOR_RESET="\033[0m"
  COLOR_RED="\033[1;31m"
  COLOR_YELLOW="\033[1;33m"
  COLOR_GREEN="\033[1;32m"
  COLOR_BOLD="\033[1m"
  COLOR_CYAN="\033[1;36m"
fi

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." 2>/dev/null && pwd)"
MASTER_URL="http://localhost:${PORT:-9090}"

# ── Auto-elevate to root (sudo) ───────────────────────────────────────────────
if [ "$EUID" -ne 0 ]; then
  if command -v sudo >/dev/null 2>&1; then
    exec sudo bash "$0" "$@"
  else
    echo -e "${COLOR_RED}[ERROR] Run the uninstaller as root with sudo bash $0.${COLOR_RESET}"
    exit 1
  fi
fi

info()    { echo -e "${COLOR_CYAN}[INFO]${COLOR_RESET} $1"; }
warn()    { echo -e "${COLOR_YELLOW}[WARN]${COLOR_RESET} $1"; }
success() { echo -e "${COLOR_GREEN}[OK]${COLOR_RESET}   $1"; }
danger()  { echo -e "${COLOR_RED}[!!!]${COLOR_RESET} $1"; }

# ── Ambil daftar node dari API (jika master masih running) ─────────────────────
get_all_nodes() {
  # Parse custom_ip_domain first, otherwise fallback to ip from API JSON
  local tok="${SPACE_LXD_TOKEN:-}"
  if [ -n "$tok" ]; then
    curl -s --max-time 5 -H "Authorization: Bearer $tok" "${MASTER_URL}/api/nodes" 2>/dev/null
  else
    curl -s --max-time 5 "${MASTER_URL}/api/nodes" 2>/dev/null
  fi | { grep -o '{[^{}]*}' || true; } | while read -r line; do
    custom_dom=$(echo "$line" | grep -o '"custom_ip_domain":"[^"]*' | cut -d'"' -f4 || true)
    raw_ip=$(echo "$line" | grep -o '"ip":"[^"]*' | cut -d'"' -f4 || true)
    if [ -n "$custom_dom" ]; then
      echo "$custom_dom"
    elif [ -n "$raw_ip" ]; then
      echo "$raw_ip"
    fi
  done
}

# ── Uninstall agent di node worker via SSH ─────────────────────────────────────
remote_uninstall_node() {
  local NODE_IP="$1"
  local REQ_KEY="$2"

  info "Removing the agent from ${NODE_IP}..."

  SSH_OPTS="-o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=${HOME}/.ssh/known_hosts -o ConnectTimeout=8 -o BatchMode=yes"

  POSSIBLE_KEYS=(
    "$REQ_KEY"
    "/home/space-lxd/.ssh/id_ed25519"
    "/var/lib/space-lxd/.ssh/id_ed25519"
    "${HOME}/.ssh/id_ed25519"
    "${HOME}/.ssh/id_rsa"
    "/root/.ssh/id_ed25519"
    "/root/.ssh/id_rsa"
  )

  for SSH_KEY in "${POSSIBLE_KEYS[@]}"; do
    [ -z "$SSH_KEY" ] && continue
    [ ! -f "$SSH_KEY" ] && continue

    for SSH_USER in space-lxd root; do
      if ssh $SSH_OPTS -i "${SSH_KEY}" "${SSH_USER}@${NODE_IP}" "echo connected" &>/dev/null 2>&1; then

      ssh $SSH_OPTS -i "${SSH_KEY}" "${SSH_USER}@${NODE_IP}" bash <<'REMOTE_SCRIPT'
set -e
echo "  → Stopping agent service..."
systemctl stop lxd-manager-agent 2>/dev/null || true
systemctl disable lxd-manager-agent 2>/dev/null || true
rm -f /etc/systemd/system/lxd-manager-agent.service
systemctl daemon-reload

echo "  → Removing agent binary..."
rm -f /usr/local/bin/lxd-manager-agent

echo "  → Removing agent config..."
rm -rf /etc/lxd-manager

echo "  → Removing service user space-lxd..."
userdel -r space-lxd 2>/dev/null || true

echo "  Worker agent removed."
REMOTE_SCRIPT
      success "Worker ${NODE_IP} uninstalled."
      return 0
    fi
  done
  done

  # Fallback try standard SSH agent / default identities
  for SSH_USER in space-lxd root; do
    if ssh $SSH_OPTS "${SSH_USER}@${NODE_IP}" "echo connected" &>/dev/null 2>&1; then
      ssh $SSH_OPTS "${SSH_USER}@${NODE_IP}" bash <<'REMOTE_SCRIPT'
set -e
echo "  → Stopping agent service..."
systemctl stop lxd-manager-agent 2>/dev/null || true
systemctl disable lxd-manager-agent 2>/dev/null || true
rm -f /etc/systemd/system/lxd-manager-agent.service
systemctl daemon-reload

echo "  → Removing agent binary..."
rm -f /usr/local/bin/lxd-manager-agent

echo "  → Removing agent config..."
rm -rf /etc/lxd-manager

echo "  → Removing service user space-lxd..."
userdel -r space-lxd 2>/dev/null || true

echo "  Worker agent removed."
REMOTE_SCRIPT
      success "Worker ${NODE_IP} uninstalled."
      return 0
    fi
  done

  warn "Could not connect to ${NODE_IP} over SSH. Remove its agent manually."
  return 1
}

# ── Hapus semua LXD container di node worker via SSH ──────────────────────────
remote_purge_lxds() {
  local NODE_IP="$1"
  local REQ_KEY="$2"

  SSH_OPTS="-o StrictHostKeyChecking=accept-new -o UserKnownHostsFile=${HOME}/.ssh/known_hosts -o ConnectTimeout=8 -o BatchMode=yes"
  POSSIBLE_KEYS=(
    "$REQ_KEY"
    "/home/space-lxd/.ssh/id_ed25519"
    "/var/lib/space-lxd/.ssh/id_ed25519"
    "${HOME}/.ssh/id_ed25519"
    "${HOME}/.ssh/id_rsa"
    "/root/.ssh/id_ed25519"
    "/root/.ssh/id_rsa"
  )

  for SSH_KEY in "${POSSIBLE_KEYS[@]}"; do
    [ -z "$SSH_KEY" ] && continue
    [ ! -f "$SSH_KEY" ] && continue

    for SSH_USER in space-lxd root; do
      if ssh $SSH_OPTS -i "${SSH_KEY}" "${SSH_USER}@${NODE_IP}" "echo connected" &>/dev/null 2>&1; then
        ssh $SSH_OPTS -i "${SSH_KEY}" "${SSH_USER}@${NODE_IP}" bash <<'REMOTE_SCRIPT'
if command -v lxc &>/dev/null; then
  for c in $(lxc list -c n --format csv 2>/dev/null || true); do
    [ -n "$c" ] && lxc delete "$c" --force 2>/dev/null && echo "  → Deleted LXD: $c" || true
  done
fi
REMOTE_SCRIPT
        return 0
      fi
    done
  done

  # Fallback try standard SSH agent / default identities
  for SSH_USER in space-lxd root; do
    if ssh $SSH_OPTS "${SSH_USER}@${NODE_IP}" "echo connected" &>/dev/null 2>&1; then
      ssh $SSH_OPTS "${SSH_USER}@${NODE_IP}" bash <<'REMOTE_SCRIPT'
if command -v lxc &>/dev/null; then
  for c in $(lxc list -c n --format csv 2>/dev/null || true); do
    [ -n "$c" ] && lxc delete "$c" --force 2>/dev/null && echo "  → Deleted LXD: $c" || true
  done
fi
REMOTE_SCRIPT
      return 0
    fi
  done

  warn "Could not connect to ${NODE_IP} to delete its instances."
}

# ── Uninstall lokal (Master/Agent di server ini) ───────────────────────────────
local_uninstall() {
  local PURGE_LXDS="$1"

  info "[1/5] Stop services and processes"
  systemctl stop lxd-manager-master 2>/dev/null || true
  systemctl disable lxd-manager-master 2>/dev/null || true
  systemctl stop lxd-manager-agent 2>/dev/null || true
  systemctl disable lxd-manager-agent 2>/dev/null || true

  rm -f /etc/sudoers.d/space-lxd-update /etc/systemd/system/space-lxd-update.service
  rm -f /etc/systemd/system/lxd-manager-master.service
  rm -f /etc/systemd/system/lxd-manager-agent.service
  systemctl daemon-reload
  pkill -9 -f lxd-manager-master 2>/dev/null || true
  pkill -9 -f lxd-manager-agent 2>/dev/null || true
  success "Services stopped."

  info "[2/5] Remove the CLI and agent binary"
  rm -f /usr/local/bin/space-lxd 2>/dev/null || true
  rm -f /usr/local/bin/lxd-manager-agent 2>/dev/null || true
  success "CLI and agent binary removed."

  info "[3/5] Remove the database and configuration"
  cd "${ROOT_DIR}" 2>/dev/null || true
  rm -f lxd-manager.db* 2>/dev/null || true
  rm -rf bin/ 2>/dev/null || true
  rm -f lxd-manager-agent 2>/dev/null || true
  rm -rf /etc/lxd-manager 2>/dev/null || true
  success "Database and configuration removed."

  info "[4/5] Remove the space-lxd service account"
  userdel -r space-lxd 2>/dev/null || true
  rm -rf /home/space-lxd 2>/dev/null || true
  rm -rf /var/lib/space-lxd 2>/dev/null || true
  success "Service account removed."

  if [[ "$PURGE_LXDS" == "y" || "$PURGE_LXDS" == "Y" ]]; then
    info "[5/5] Delete LXD instances on this host"
    if command -v lxc >/dev/null 2>&1; then
      for c in $(lxc list -c n --format csv 2>/dev/null || true); do
        [ -n "$c" ] && lxc delete "$c" --force 2>/dev/null && echo "  → Deleted: $c" || true
      done
    fi
    success "Local instance deletion finished."
  else
    info "[5/5] Keep local LXD instances"
  fi

  printf '\n%bLocal uninstall complete%b\n' "$COLOR_GREEN" "$COLOR_RESET"
}

# ── Menu Utama Uninstall ───────────────────────────────────────────────────────
main() {
  printf '\n%bSpace LXD / Uninstall%b\n' "$COLOR_RED$COLOR_BOLD" "$COLOR_RESET"
  echo "Choose an uninstall mode."
  echo ""
  echo -e "  ${COLOR_BOLD}[1]${COLOR_RESET} Local uninstall"
  echo -e "      Remove this server’s services, binaries, database, and account"
  echo ""
  echo -e "  ${COLOR_BOLD}[2]${COLOR_RESET} Cluster-wide uninstall"
  echo -e "      Remove worker agents over SSH, then uninstall this server"
  echo ""
  echo -e "  ${COLOR_BOLD}[0]${COLOR_RESET} Cancel"
  echo ""
  read -rp "Select an option [0-2]: " MODE || true

  MODE="${MODE:-}"
  case "$MODE" in
    0)
      echo "Cancelled."
      exit 0
      ;;

    1)
      # ── Mode: Uninstall Lokal ───────────────────────────────────────────────
      echo ""
      echo -e "${COLOR_YELLOW}${COLOR_BOLD}Local uninstall${COLOR_RESET}"
      echo "This removes the following from this server"
      echo "  - Service lxd-manager-master & lxd-manager-agent"
      echo "  - Binaries, database, and configuration (/etc/lxd-manager)"
      echo "  - Service user 'space-lxd' & home directory"
      echo "  - CLI /usr/local/bin/space-lxd"
      echo ""
      read -rp "Also delete all LXD instances on this host? [y/N] " PURGE_LXDS || true
      PURGE_LXDS="${PURGE_LXDS:-N}"
      read -rp "Type UNINSTALL to continue: " CONFIRM || true
      CONFIRM="${CONFIRM:-}"

      if [ "$CONFIRM" != "UNINSTALL" ]; then
        echo "Cancelled."
        exit 0
      fi

      local_uninstall "$PURGE_LXDS"
      ;;

    2)
      # ── Mode: Cluster-Wide Uninstall ────────────────────────────────────────
      echo ""
      echo -e "${COLOR_RED}${COLOR_BOLD}Cluster-wide uninstall${COLOR_RESET}"
      echo ""

      # Ambil daftar node dari API
      info "Fetching worker nodes from the master API..."
      ALL_NODE_IPS=$(get_all_nodes) || true

      if [ -z "$ALL_NODE_IPS" ]; then
        warn "No worker addresses were returned by the master API."
        echo ""
        echo "Enter worker addresses separated by spaces, or leave blank."
        read -rp "Worker IPs: " MANUAL_IPS || true
        MANUAL_IPS="${MANUAL_IPS:-}"
        ALL_NODE_IPS="$MANUAL_IPS"
      fi
      NODE_COUNT=$(wc -w <<< "$ALL_NODE_IPS")

      echo ""
      echo "Selected worker nodes"
      for ip in $ALL_NODE_IPS; do
        echo "  • $ip"
      done
      echo ""

      # Auto-detect SSH Key (smart resolution)
      SSH_KEY=""
      POSSIBLE_KEYS=(
        "/home/space-lxd/.ssh/id_ed25519"
        "/var/lib/space-lxd/.ssh/id_ed25519"
        "${HOME}/.ssh/id_ed25519"
        "${HOME}/.ssh/id_rsa"
        "/root/.ssh/id_ed25519"
        "/root/.ssh/id_rsa"
      )
      for k in "${POSSIBLE_KEYS[@]}"; do
        if [ -f "$k" ]; then
          SSH_KEY="$k"
          break
        fi
      done

      read -rp "Also delete all LXD instances on this host and the selected workers? [y/N] " PURGE_LXDS || true
      PURGE_LXDS="${PURGE_LXDS:-N}"
      echo ""
      echo -e "${COLOR_RED}Warning: This removes agents from ${NODE_COUNT} selected worker(s).${COLOR_RESET}"
      read -rp "Type UNINSTALL-ALL to continue: " CONFIRM || true
      CONFIRM="${CONFIRM:-}"

      if [ "$CONFIRM" != "UNINSTALL-ALL" ]; then
        echo "Cancelled."
        exit 0
      fi

      echo ""
      info "Uninstalling the selected workers..."

      for NODE_IP in $ALL_NODE_IPS; do
        echo ""
        echo -e "${COLOR_BOLD}── Node: ${NODE_IP} ──${COLOR_RESET}"
        # Skip IP lokal (master sendiri)
        LOCAL_IPS=$(hostname -I 2>/dev/null || echo "")
        if echo "$LOCAL_IPS" | grep -qw "$NODE_IP"; then
          info "Skipping the local master address ${NODE_IP}."
          continue
        fi

        if [[ "$PURGE_LXDS" == "y" || "$PURGE_LXDS" == "Y" ]]; then
          remote_purge_lxds "$NODE_IP" "$SSH_KEY"
        fi
        remote_uninstall_node "$NODE_IP" "$SSH_KEY"
      done

      echo ""
      info "Uninstalling the local master..."
      local_uninstall "$PURGE_LXDS"

      printf '\n%bCluster-wide uninstall complete%b\n' "$COLOR_GREEN" "$COLOR_RESET"
      ;;

    *)
      echo "Invalid option."
      exit 1
      ;;
  esac
}

main "$@"
