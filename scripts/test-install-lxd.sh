#!/usr/bin/env bash
# Regression test for the LXD daemon installation logic in install.sh.
#
# Bug: Ubuntu 22.04 has no `lxd` apt package (the daemon ships as a snap) and
# `apt install lxc` installs the old LXC tools, not the LXD daemon. The
# installer reported success for that client-only install, so the run died
# later with "LXD daemon tidak merespons" while no daemon was ever installed.
#
# Usage: bash scripts/test-install-lxd.sh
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

# Builds a mock PATH that simulates a package manager layout.
# Env knobs: MOCK_SNAP_PRESENT (snapd already installed), MOCK_SNAPD
# (install snapd works), MOCK_LXD_DEB (lxd deb works), MOCK_LXD_INSTALLER
# (lxd-installer works), MOCK_DNF (dnf works), MOCK_NO_APT (no apt-get).
setup() {
  WORK="$(mktemp -d)"
  BIN="${WORK}/bin"
  LOG="${WORK}/calls.log"
  DAEMON="${WORK}/daemon.running"
  : > "$LOG"
  mkdir -p "$BIN"

  cat > "${BIN}/lxc" <<'EOF'
#!/bin/bash
echo "lxc $*" >> "$MOCK_LOG"
if [ "$1" = "storage" ] && [ "$2" = "list" ]; then
  [ -f "$MOCK_DAEMON" ] || exit 1
fi
exit 0
EOF

  cat > "${BIN}/snap.tmpl" <<'EOF'
#!/bin/bash
echo "snap $*" >> "$MOCK_LOG"
if [ "$1" = "install" ] && [ "$2" = "lxd" ]; then
  touch "$MOCK_DAEMON"
  exit 0
fi
if [ "$1" = "list" ]; then
  [ -f "$MOCK_DAEMON" ] && exit 0
  exit 1
fi
exit 0
EOF

  cat > "${BIN}/apt-get" <<'EOF'
#!/bin/bash
echo "apt-get $*" >> "$MOCK_LOG"
case "$*" in
  "update"*) exit 0 ;;
  "install -y snapd")
    if [ "${MOCK_SNAPD:-0}" = "1" ]; then
      cp "${MOCK_BIN}/snap.tmpl" "${MOCK_BIN}/snap"; chmod +x "${MOCK_BIN}/snap"
      exit 0
    fi
    exit 1 ;;
  "install -y lxd-installer")
    [ "${MOCK_LXD_INSTALLER:-0}" = "1" ] && exit 0
    exit 1 ;;
  "install -y lxd lvm2")
    if [ "${MOCK_LXD_DEB:-0}" = "1" ]; then
      touch "$MOCK_DAEMON"; exit 0
    fi
    exit 1 ;;
esac
exit 0
EOF

  cat > "${BIN}/dnf" <<'EOF'
#!/bin/bash
echo "dnf $*" >> "$MOCK_LOG"
if [ "${MOCK_DNF:-0}" = "1" ]; then
  touch "$MOCK_DAEMON"; exit 0
fi
exit 1
EOF

  # Never let the test touch the real package managers.
  cat > "${BIN}/yum" <<'EOF'
#!/bin/bash
echo "yum $*" >> "$MOCK_LOG"
exit 1
EOF

  chmod +x "${BIN}/lxc" "${BIN}/snap.tmpl" "${BIN}/apt-get" "${BIN}/dnf" "${BIN}/yum"
  [ "${MOCK_NO_APT:-0}" = "1" ] && rm -f "${BIN}/apt-get"
  if [ "${MOCK_SNAP_PRESENT:-0}" = "1" ]; then
    cp "${BIN}/snap.tmpl" "${BIN}/snap"
    chmod +x "${BIN}/snap"
  fi

  # install.sh without the main() call so install_lxd can be called directly.
  sed '$ d' "$INSTALL_SH" > "${WORK}/install-lib.sh"
}

run_install_lxd() {
  OUT="$(cd "$WORK" && PATH="${BIN}:/usr/bin:/bin" \
    MOCK_LOG="$LOG" MOCK_DAEMON="$DAEMON" MOCK_BIN="$BIN" \
    MOCK_SNAPD="${MOCK_SNAPD:-0}" MOCK_LXD_DEB="${MOCK_LXD_DEB:-0}" \
    MOCK_LXD_INSTALLER="${MOCK_LXD_INSTALLER:-0}" MOCK_DNF="${MOCK_DNF:-0}" \
    bash -c "source '${WORK}/install-lib.sh'; refresh_snap_path() { PATH='${BIN}':\"\$PATH\"; }; install_lxd" 2>&1)"
  RC=$?
}

cleanup() { rm -rf "$WORK"; }

echo "== Scenario: Ubuntu 22.04 without snapd =="
MOCK_SNAP_PRESENT=0 MOCK_SNAPD=1 MOCK_LXD_DEB=0 MOCK_LXD_INSTALLER=1 MOCK_DNF=0 MOCK_NO_APT=0
setup
run_install_lxd
check "install_lxd succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "daemon is actually running" "$([ -f "$DAEMON" ] && echo 0 || echo 1)"
check "snapd was installed" "$(grep -q 'apt-get install -y snapd' "$LOG" && echo 0 || echo 1)"
check "lxd-installer was installed" "$(grep -q 'apt-get install -y lxd-installer' "$LOG" && echo 0 || echo 1)"
check "lxd snap was installed" "$(grep -q 'snap install lxd' "$LOG" && echo 0 || echo 1)"
check "no client-only success message" "$(echo "$OUT" | grep -qv 'LXD client installed' && echo 0 || echo 1)"
cleanup

echo "== Scenario: Ubuntu 22.04 with snapd already present =="
MOCK_SNAP_PRESENT=1 MOCK_SNAPD=0 MOCK_LXD_DEB=0 MOCK_LXD_INSTALLER=1 MOCK_DNF=0 MOCK_NO_APT=0
setup
run_install_lxd
check "install_lxd succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "daemon is actually running" "$([ -f "$DAEMON" ] && echo 0 || echo 1)"
check "lxd-installer was installed" "$(grep -q 'apt-get install -y lxd-installer' "$LOG" && echo 0 || echo 1)"
check "lxd snap was installed" "$(grep -q 'snap install lxd' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: Ubuntu LXC where Snap cannot mount SquashFS =="
MOCK_SNAP_PRESENT=1 MOCK_LXD_INSTALLER=1
setup
cat > "${BIN}/snap" <<'EOF'
#!/bin/bash
echo "snap $*" >> "$MOCK_LOG"
if [ "$1" = "install" ]; then
  echo "cannot mount squashfs image" >&2
fi
exit 1
EOF
printf '#!/bin/sh\necho lxc\n' > "${BIN}/systemd-detect-virt"
chmod +x "${BIN}/systemd-detect-virt"
run_install_lxd
check "installer fails after the missing snap" "$([ "$RC" -ne 0 ] && echo 0 || echo 1)"
check "Snap's mount error is visible" "$(echo "$OUT" | grep -q 'cannot mount squashfs image' && echo 0 || echo 1)"
check "LXC troubleshooting is shown" "$(echo "$OUT" | grep -q 'This is an LXC container' && echo 0 || echo 1)"
check "wrapper is not reported as a working install" "$(echo "$OUT" | grep -q 'OK.*LXD installed' && echo 1 || echo 0)"
cleanup

echo "== Scenario: Debian (lxd deb package, no lxd-installer) =="
MOCK_SNAP_PRESENT=0 MOCK_SNAPD=0 MOCK_LXD_DEB=1 MOCK_LXD_INSTALLER=0 MOCK_DNF=0 MOCK_NO_APT=0
setup
run_install_lxd
check "install_lxd succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "daemon is actually running" "$([ -f "$DAEMON" ] && echo 0 || echo 1)"
check "lxd deb was installed" "$(grep -q 'apt-get install -y lxd lvm2' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: Fedora (dnf, no apt) =="
MOCK_SNAP_PRESENT=0 MOCK_SNAPD=0 MOCK_LXD_DEB=0 MOCK_LXD_INSTALLER=0 MOCK_DNF=1 MOCK_NO_APT=1
setup
run_install_lxd
check "install_lxd succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "daemon is actually running" "$([ -f "$DAEMON" ] && echo 0 || echo 1)"
check "dnf was used" "$(grep -q 'dnf install -y lxd lvm2' "$LOG" && echo 0 || echo 1)"
cleanup

echo "== Scenario: no install method works =="
MOCK_SNAP_PRESENT=0 MOCK_SNAPD=0 MOCK_LXD_DEB=0 MOCK_LXD_INSTALLER=0 MOCK_DNF=0 MOCK_NO_APT=0
setup
run_install_lxd
check "install_lxd fails" "$([ "$RC" -ne 0 ] && echo 0 || echo 1)"
check "error names the manual commands" "$(echo "$OUT" | grep -q 'snap install lxd' && echo 0 || echo 1)"
cleanup

echo
echo "passed=${PASSED} failed=${FAILED}"
[ "$FAILED" -eq 0 ]
