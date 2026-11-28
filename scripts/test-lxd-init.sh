#!/usr/bin/env bash
# Regression test for the LXD initialization helpers in install.sh.
#
# Bug 1: `lxd init --auto` creates the bridge with managed DNS. On a host that
# already runs a resolver on port 53 (or where the auto-picked subnet is
# taken), dnsmasq cannot bind and the whole initialization fails:
#   "dnsmasq: failed to create listening socket for 10.134.85.1:
#    Address already in use"
# It also rolls the storage pool back, so a retry starts from scratch.
#
# Usage: bash scripts/test-lxd-init.sh
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
INSTALL_SH="${INSTALL_SH:-${SCRIPT_DIR}/../install.sh}"
if [ ! -f "$INSTALL_SH" ]; then
  echo "install.sh not found at ${INSTALL_SH}" >&2
  exit 1
fi

PASSED=0
FAILED=0

check() { # $1 = description, $2 = 0 when the assertion holds
  if [ "$2" -eq 0 ]; then
    PASSED=$((PASSED + 1))
    echo "  PASS  $1"
  else
    FAILED=$((FAILED + 1))
    echo "  FAIL  $1"
  fi
}

setup() { # $1 = number of network create attempts that must fail
  WORK="$(mktemp -d)"
  BIN="${WORK}/bin"
  LOG="${WORK}/calls.log"
  : > "$LOG"
  mkdir -p "$BIN"

  cat > "${BIN}/lxc" <<'EOF'
#!/bin/bash
echo "lxc $*" >> "$MOCK_LOG"
case "$1 $2" in
  "network get")
    printf '%s\n' "${MOCK_DNS_CONFIG:-}"
    exit 0 ;;
  "network set")
    exit 0 ;;
  "network show")
    [ -f "$MOCK_NETWORK" ] && exit 0
    exit 1 ;;
  "network create")
    ATTEMPTS=$(cat "$MOCK_ATTEMPTS" 2>/dev/null || echo 0)
    ATTEMPTS=${ATTEMPTS:-0}
    if [ "$ATTEMPTS" -lt "${MOCK_FAIL_CREATE:-0}" ]; then
      echo "$((ATTEMPTS + 1))" > "$MOCK_ATTEMPTS"
      exit 1
    fi
    touch "$MOCK_NETWORK"
    exit 0 ;;
  "storage list")
    [ -f "$MOCK_POOL" ] && echo "default"
    exit 0 ;;
  "storage create")
    if [ "$4" = "${MOCK_POOL_DRIVER:-dir}" ]; then
      touch "$MOCK_POOL"; exit 0
    fi
    exit 1 ;;
  "storage delete")
    rm -f "$MOCK_POOL"; exit 0 ;;
  "profile device")
    case "$3 $4" in
      "get default")
        if [ "$5" = "root" ] && [ -f "$MOCK_PROFILE_ROOT" ]; then echo "default"; exit 0; fi
        if [ "$5" = "eth0" ] && [ -f "$MOCK_PROFILE_ETH0" ]; then echo "lxdbr0"; exit 0; fi
        exit 1 ;;
      "add default")
        # The CLI requires the device type as the third positional argument
        # (lxc profile device add <profile> <device> <type> [key=value...]).
        case "$6" in
          "" | *=*)
            echo "Error: Invalid device type \"$6\": the device type must be specified as the third positional argument" >&2
            exit 1 ;;
        esac
        # LXD rejects a root disk device that carries a "source"
        if [ "$5" = "root" ]; then
          for arg in "$@"; do
            case "$arg" in
              source=*)
                echo "Error: Device validation failed for \"root\": Root disk entry may not have a \"source\" property set" >&2
                exit 1 ;;
            esac
          done
          touch "$MOCK_PROFILE_ROOT"
        fi
        if [ "$5" = "eth0" ]; then touch "$MOCK_PROFILE_ETH0"; fi
        exit 0 ;;
    esac
    exit 0 ;;
esac
exit 0
EOF

  cat > "${BIN}/ip" <<'EOF'
#!/bin/bash
echo "ip $*" >> "$MOCK_LOG"
[ -f "$MOCK_BRIDGE" ] && exit 0
exit 1
EOF

  # Keep the test away from the real filesystem.
  printf '#!/bin/bash\nexit 0\n' > "${BIN}/mkdir"
  printf '#!/bin/bash\nexit 0\n' > "${BIN}/truncate"
  [ "${MOCK_ZFS:-0}" = "1" ] && printf '#!/bin/bash\nexit 0\n' > "${BIN}/zfs"
  [ "${MOCK_ZFS:-0}" = "1" ] && printf '#!/bin/bash\nexit 0\n' > "${BIN}/zpool"
  [ "${MOCK_LVM:-0}" = "1" ] && printf '#!/bin/bash\nexit 0\n' > "${BIN}/lvcreate"
  chmod +x "${BIN}"/*

  export MOCK_LOG="$LOG" MOCK_ATTEMPTS="${WORK}/attempts"
  export MOCK_NETWORK="${WORK}/network" MOCK_BRIDGE="${WORK}/bridge"
  export MOCK_POOL="${WORK}/pool"
  export MOCK_PROFILE_ROOT="${WORK}/profile-root" MOCK_PROFILE_ETH0="${WORK}/profile-eth0"
  echo "0" > "$MOCK_ATTEMPTS"

  # install.sh without the main() call so the helpers can be called directly.
  sed '$ d' "$INSTALL_SH" > "${WORK}/install-lib.sh"
}

run_helper() { # $1 = helper name, rest = arguments
  OUT="$(cd "$WORK" && PATH="${BIN}:/usr/bin:/bin" \
    MOCK_FAIL_CREATE="${MOCK_FAIL_CREATE:-0}" MOCK_POOL_DRIVER="${MOCK_POOL_DRIVER:-dir}" \
    bash -c "source '${WORK}/install-lib.sh'; $*" 2>&1)"
  RC=$?
}

cleanup() { rm -rf "$WORK"; }

echo "== Scenario: managed DNS works on the first try =="
MOCK_FAIL_CREATE=0 MOCK_ZFS=0 MOCK_LVM=0 MOCK_POOL_DRIVER=dir
setup
run_helper ensure_lxd_network
check "ensure_lxd_network succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "managed DNS was requested" "$(grep -q 'dns.mode=managed' "$LOG" && echo 0 || echo 1)"
check "auto subnet was requested" "$(grep -q 'ipv4.address=auto' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: auto subnet collides, fixed subnet is used =="
MOCK_FAIL_CREATE=1 MOCK_ZFS=0 MOCK_LVM=0 MOCK_POOL_DRIVER=dir
setup
run_helper ensure_lxd_network
check "ensure_lxd_network succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "fixed subnet was tried" "$(grep -q 'ipv4.address=10.10.0.1/24' "$LOG" && echo 0 || echo 1)"
check "managed DNS was still requested" "$(grep -q 'dns.mode=managed' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: port 53 is taken, dnsmasq DNS is disabled but DHCP stays =="
MOCK_FAIL_CREATE=2 MOCK_ZFS=0 MOCK_LVM=0 MOCK_POOL_DRIVER=dir
setup
run_helper ensure_lxd_network
check "ensure_lxd_network succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "dns.mode=none was used" "$(grep -q 'dns.mode=none' "$LOG" && echo 0 || echo 1)"
check "dnsmasq DNS listener was disabled (port=0)" "$(grep -q 'raw.dnsmasq=port=0' "$LOG" && echo 0 || echo 1)"
check "DHCP still advertises a resolver" "$(grep -q 'dhcp-option=option:dns-server' "$LOG" && echo 0 || echo 1)"
check "the user is warned" "$(echo "$OUT" | grep -q 'host DNS servers' && echo 0 || echo 1)"
cleanup

echo "== Scenario: rerun refreshes an old DNS resolver on the DHCP-only bridge =="
setup
MOCK_DNS_CONFIG=$'port=0\ndhcp-option=option:dns-server,192.0.2.10' \
  run_helper 'host_dns_resolver() { echo 192.0.2.20,192.0.2.21; }; refresh_bridge_dns'
check "existing bridge advertises both current IPv4 resolvers" \
  "$(grep -qF 'dhcp-option=option:dns-server,192.0.2.20,192.0.2.21' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: existing custom dnsmasq settings are preserved =="
setup
MOCK_DNS_CONFIG=$'port=0\ndhcp-option=option:dns-server,192.0.2.10\ndhcp-lease-max=50' \
  run_helper refresh_bridge_dns
check "custom config is not rewritten" "$(! grep -qF 'network set' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: host-only Tailscale and loopback DNS are excluded =="
setup
printf 'nameserver 100.100.100.100\nnameserver 127.0.0.53\nnameserver 192.0.2.53\n' > "$WORK/resolv.conf"
run_helper 'host_dns_resolver ./resolv.conf'
check "only the reachable resolver candidate is advertised" \
  "$([ "$RC" -eq 0 ] && [ "$OUT" = 192.0.2.53 ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: DNS follows a VPN egress without depending on a VPN brand =="
setup
printf 'nameserver 192.0.2.53\nnameserver 198.51.100.53\n' > "$WORK/resolv.conf"
run_helper '
  ip() {
    case "$4" in
      192.0.2.53) echo "192.0.2.53 dev eth0";;
      *) echo "outbound dev vpn0";;
    esac
  }
  host_dns_resolver ./resolv.conf
'
check "the resolver on the VPN egress is selected" \
  "$([ "$RC" -eq 0 ] && [ "$OUT" = 198.51.100.53 ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: active UFW allows bridge DHCP and IPv4 egress =="
setup
MOCK_DNS_CONFIG=port=0 run_helper '
  ufw() {
    if [ "$1" = status ]; then echo "Status: active"; else echo "ufw $*" >> "$MOCK_LOG"; fi
  }
  ip() {
    if [ "$3" = show ]; then
      echo "10.173.108.0/24 proto kernel scope link src 10.173.108.1"
    else
      echo "1.1.1.1 via 192.0.2.1 dev eth0 src 192.0.2.20"
    fi
  }
  configure_bridge_ufw
'
check "DHCP is allowed only on the LXD bridge" \
  "$(grep -qxF 'ufw allow in on lxdbr0 to 0.0.0.0/0 port 67 proto udp' "$LOG" && echo 0 || echo 1)"
check "IPv4 forwarding is scoped to the bridge subnet and egress interface" \
  "$(grep -qxF 'ufw route allow in on lxdbr0 out on eth0 from 10.173.108.0/24 to any' "$LOG" && echo 0 || echo 1)"
check "DNS input stays closed when the bridge DNS listener is disabled" \
  "$(! grep -q 'ufw .*port 53' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: every network configuration fails =="
MOCK_FAIL_CREATE=4 MOCK_ZFS=0 MOCK_LVM=0 MOCK_POOL_DRIVER=dir
setup
run_helper ensure_lxd_network
check "ensure_lxd_network fails" "$([ "$RC" -ne 0 ] && echo 0 || echo 1)"
check "all four configurations were tried" "$([ "$(grep -c 'lxc network create' "$LOG")" -eq 4 ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: a working bridge already exists =="
MOCK_FAIL_CREATE=0 MOCK_ZFS=0 MOCK_LVM=0 MOCK_POOL_DRIVER=dir
setup
touch "$MOCK_NETWORK" "$MOCK_BRIDGE"
run_helper ensure_lxd_network
check "ensure_lxd_network succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "no network was created" "$([ "$(grep -c 'lxc network create' "$LOG")" -eq 0 ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: ZFS is available =="
MOCK_FAIL_CREATE=0 MOCK_ZFS=1 MOCK_LVM=0 MOCK_POOL_DRIVER=zfs
setup
run_helper ensure_lxd_storage
check "ensure_lxd_storage succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "a zfs pool was created" "$(grep -q 'lxc storage create default zfs' "$LOG" && echo 0 || echo 1)"
check "no custom loop file source was used" "$(! grep 'lxc storage create' "$LOG" | grep -q 'source=' && echo 0 || echo 1)"
cleanup

echo "== Scenario: only LVM is available =="
MOCK_FAIL_CREATE=0 MOCK_ZFS=0 MOCK_LVM=1 MOCK_POOL_DRIVER=lvm
setup
run_helper ensure_lxd_storage
check "ensure_lxd_storage succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "an lvm pool was created" "$(grep -q 'lxc storage create default lvm' "$LOG" && echo 0 || echo 1)"
check "no custom loop file source was used" "$(! grep 'lxc storage create' "$LOG" | grep -q 'source=' && echo 0 || echo 1)"
cleanup

echo "== Scenario: no accelerated backend, dir is used =="
MOCK_FAIL_CREATE=0 MOCK_ZFS=0 MOCK_LVM=0 MOCK_POOL_DRIVER=dir
setup
run_helper ensure_lxd_storage
check "ensure_lxd_storage succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "a dir pool was created" "$(grep -q 'lxc storage create default dir' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: an existing pool is kept =="
MOCK_FAIL_CREATE=0 MOCK_ZFS=1 MOCK_LVM=0 MOCK_POOL_DRIVER=zfs
setup
touch "$MOCK_POOL"
run_helper ensure_lxd_storage
check "ensure_lxd_storage succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "no pool was created" "$([ "$(grep -c 'lxc storage create' "$LOG")" -eq 0 ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: default profile gets a valid root disk device =="
MOCK_FAIL_CREATE=0 MOCK_ZFS=0 MOCK_LVM=0 MOCK_POOL_DRIVER=dir
setup
run_helper ensure_default_profile 1
check "ensure_default_profile succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "root disk device was added" "$(grep -q 'profile device add default root disk path=/ pool=default' "$LOG" && echo 0 || echo 1)"
check "root disk device carries no source" "$(! grep 'profile device add default root' "$LOG" | grep -q 'source=' && echo 0 || echo 1)"
check "eth0 points to lxdbr0" "$(grep -q 'profile device add default eth0 nic nictype=bridged parent=lxdbr0 name=eth0' "$LOG" && echo 0 || echo 1)"
check "the device type is a positional argument" "$(! grep 'profile device add default eth0' "$LOG" | grep -q 'eth0 nictype=' && echo 0 || echo 1)"
cleanup

echo "== Scenario: no bridge means no eth0 device =="
MOCK_FAIL_CREATE=0 MOCK_ZFS=0 MOCK_LVM=0 MOCK_POOL_DRIVER=dir
setup
run_helper ensure_default_profile 0
check "ensure_default_profile succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "root disk device was added" "$(grep -q 'profile device add default root disk path=/ pool=default' "$LOG" && echo 0 || echo 1)"
check "no eth0 device was added" "$([ "$(grep -c 'profile device add default eth0' "$LOG")" -eq 0 ] && echo 0 || echo 1)"
cleanup

echo
echo "passed=${PASSED} failed=${FAILED}"
[ "$FAILED" -eq 0 ]
