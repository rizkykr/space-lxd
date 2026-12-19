#!/usr/bin/env bash
# Regression test for the multi-OS installation matrix of install.sh.
#
# What it protects:
#   1. The app itself is installed (binary, UI, systemd unit, CLI). Before the
#      fix the installer stopped after LXD + Node + Go, so a fresh server had no
#      dashboard, GET /join.sh 404'd and GET /downloads/lxd-manager-agent 404'd:
#      a worker could never join.
#   2. The distro matrix: Debian/Ubuntu install the LXD daemon, the RHEL family
#      has no LXD package at all (verified against the EPEL 8/9 primary
#      indexes) so only the app is installed there, and anything else fails
#      early instead of half-installing.
#   3. The release artifact is checksum verified, and a broken or missing
#      artifact falls back to building from source.
#   4. The installer never reports success when the service is not running.
#
# Usage: bash scripts/test-install-matrix.sh
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
INSTALL_SH="${INSTALL_SH:-${SCRIPT_DIR}/../install.sh}"
if [ ! -f "$INSTALL_SH" ]; then
  echo "install.sh not found at ${INSTALL_SH}" >&2
  exit 1
fi

# Refuse to run a production installer that ignores the fixture paths.
for setting in SPACE_LXD_APP_DIR SPACE_LXD_STATE_DIR SPACE_LXD_ETC_DIR SPACE_LXD_BIN_DIR SPACE_LXD_OS_RELEASE; do
  if ! grep -qw "$setting" "$INSTALL_SH"; then
    echo "Unsafe installer test: $INSTALL_SH does not support $setting" >&2
    exit 1
  fi
done

# The installer needs root (it writes to /opt, /etc and systemd). When we are
# not root, retry inside a user namespace where we are root.
if [ "$(id -u)" -ne 0 ]; then
  if command -v unshare >/dev/null 2>&1 && unshare -rm true 2>/dev/null; then
    exec unshare -rm bash "$0" "$@"
  fi
  echo "SKIP: suite needs root or user namespaces"
  exit 0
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

# ── Mock environment ──────────────────────────────────────────────────────────
# Every command the installer touches is replaced by a mock that records its
# arguments, so the test asserts on real behaviour (which command ran, which
# files were written) instead of on mock internals.

write_mocks() {
  BIN="${WORK}/bin"
  mkdir -p "$BIN"

  cat > "${BIN}/lxc" <<'EOF'
#!/bin/bash
echo "lxc $*" >> "$MOCK_LOG"
case "$1 $2" in
  "storage list")
    [ -f "$MOCK_STATE/daemon" ] || exit 1
    [ -f "$MOCK_STATE/pool" ] && echo "default"
    exit 0 ;;
  "network show") [ -f "$MOCK_STATE/network" ]; exit $? ;;
  "network create") touch "$MOCK_STATE/network"; exit 0 ;;
  "network delete") rm -f "$MOCK_STATE/network"; exit 0 ;;
  "network set") exit 0 ;;
  "storage create") touch "$MOCK_STATE/pool"; exit 0 ;;
  "storage delete") rm -f "$MOCK_STATE/pool"; exit 0 ;;
  "storage set") exit 0 ;;
  "profile set") exit 0 ;;
  "profile device")
    case "$3 $4" in
      "get default")
        if [ "$5" = "root" ] && [ -f "$MOCK_STATE/profile-root" ]; then echo "default"; exit 0; fi
        if [ "$5" = "eth0" ] && [ -f "$MOCK_STATE/profile-eth0" ]; then echo "lxdbr0"; exit 0; fi
        exit 1 ;;
      "add default")
        [ "$5" = "root" ] && touch "$MOCK_STATE/profile-root"
        [ "$5" = "eth0" ] && touch "$MOCK_STATE/profile-eth0"
        exit 0 ;;
      "remove default") rm -f "$MOCK_STATE/profile-root" "$MOCK_STATE/profile-eth0"; exit 0 ;;
    esac ;;
esac
exit 0
EOF

  cat > "${BIN}/apt-get" <<'EOF'
#!/bin/bash
echo "apt-get $*" >> "$MOCK_LOG"
[ "$1" = "install" ] || exit 0
for pkg in "$@"; do
  case "$pkg" in
    lxd-installer)
      [ "${MOCK_APT_LXD_INSTALLER:-1}" = "1" ] || exit 1
      touch "$MOCK_STATE/daemon" ;;
    lxd)
      touch "$MOCK_STATE/daemon" ;;
  esac
done
exit 0
EOF

  cat > "${BIN}/snap" <<'EOF'
#!/bin/bash
echo "snap $*" >> "$MOCK_LOG"
[ "$1" = "install" ] && touch "$MOCK_STATE/daemon"
exit 0
EOF

  cat > "${BIN}/dnf" <<'EOF'
#!/bin/bash
echo "dnf $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/yum" <<'EOF'
#!/bin/bash
echo "yum $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/systemctl" <<'EOF'
#!/bin/bash
echo "systemctl $*" >> "$MOCK_LOG"
case "$1" in
  is-active)
    name="$2"
    [ "${MOCK_SERVICE_ACTIVE:-1}" = "1" ] || exit 3
    [ -f "$MOCK_STATE/service-$name" ] || exit 3
    echo "active"; exit 0 ;;
  enable)
    for a in "$@"; do
      case "$a" in
        lxd-manager-*) touch "$MOCK_STATE/service-$a" ;;
      esac
    done
    exit 0 ;;
  daemon-reload|restart|start) exit 0 ;;
esac
exit 0
EOF

  cat > "${BIN}/curl" <<'EOF'
#!/bin/bash
echo "curl $*" >> "$MOCK_LOG"
url=""; out=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
[ -n "$url" ] || exit 1
case "$url" in
  *space-lxd-linux-*.tar.gz)
    [ "${MOCK_RELEASE_MISSING:-0}" = "1" ] && exit 22
    [ -n "$out" ] && cp "$MOCK_RELEASE_TARBALL" "$out" || cat "$MOCK_RELEASE_TARBALL"
    exit 0 ;;
  *space-lxd-linux-*.tar.gz.sha256)
    [ "${MOCK_RELEASE_MISSING:-0}" = "1" ] && exit 22
    [ -n "$out" ] && cp "$MOCK_RELEASE_SHA" "$out" || cat "$MOCK_RELEASE_SHA"
    exit 0 ;;
  *lxd-manager-agent*)
    [ -n "$out" ] && cp "$MOCK_AGENT_BIN" "$out" || cat "$MOCK_AGENT_BIN"
    exit 0 ;;
  *lxd-manager-agent*.sha256)
    sha256sum "$MOCK_AGENT_BIN" | cut -d' ' -f1 > "${out:-/dev/stdout}"
    exit 0 ;;
  *go.dev*) exit 22 ;;
  *) exit 0 ;;
esac
EOF

  cat > "${BIN}/go" <<'EOF'
#!/bin/bash
echo "go $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/node" <<'EOF'
#!/bin/bash
echo "node $*" >> "$MOCK_LOG"
[ "$1" = "-v" ] && echo "v20.19.0"
exit 0
EOF

  cat > "${BIN}/npm" <<'EOF'
#!/bin/bash
echo "npm $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/git" <<'EOF'
#!/bin/bash
echo "git $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/id" <<'EOF'
#!/bin/bash
if [ "${1:-}" = "-u" ]; then echo 0; exit 0; fi
[ -f "$MOCK_STATE/user" ] && exit 0
exit 1
EOF

  cat > "${BIN}/useradd" <<'EOF'
#!/bin/bash
echo "useradd $*" >> "$MOCK_LOG"
touch "$MOCK_STATE/user"
exit 0
EOF

  cat > "${BIN}/usermod" <<'EOF'
#!/bin/bash
echo "usermod $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/getent" <<'EOF'
#!/bin/bash
echo "getent $*" >> "$MOCK_LOG"
[ "$1" = "group" ] && [ "$2" = "lxd" ] && { touch "$MOCK_STATE/group-lxd"; exit 0; }
exit 2
EOF

  cat > "${BIN}/chown" <<'EOF'
#!/bin/bash
echo "chown $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/ssh-keygen" <<'EOF'
#!/bin/bash
f=""
while [ $# -gt 0 ]; do
  case "$1" in
    -f) f="$2"; shift 2 ;;
    *) shift ;;
  esac
done
[ -n "$f" ] && { echo "ssh-ed25519 AAAAtest space-lxd" > "$f"; echo "ssh-ed25519 AAAAtest space-lxd" > "$f.pub"; }
exit 0
EOF

  cat > "${BIN}/sudo" <<'EOF'
#!/bin/bash
echo "sudo $*" >> "$MOCK_LOG"
if [ "$1" = "-u" ]; then shift 2; fi
exec "$@"
EOF

  cat > "${BIN}/sysctl" <<'EOF'
#!/bin/bash
echo "sysctl $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/ss" <<'EOF'
#!/bin/bash
exit 0
EOF

  cat > "${BIN}/ufw" <<'EOF'
#!/bin/bash
echo "ufw $*" >> "$MOCK_LOG"
exit 0
EOF

  cat > "${BIN}/firewall-cmd" <<'EOF'
#!/bin/bash
echo "firewall-cmd $*" >> "$MOCK_LOG"
exit 0
EOF

  chmod +x "${BIN}"/*
}

# Build the release artifact the mocked curl serves.
make_release() {
  REL="${WORK}/release"
  mkdir -p "$REL/space-lxd/bin" "$REL/space-lxd/web/dist" "$REL/space-lxd/scripts/lib"
  printf '#!/bin/sh\necho master\n' > "$REL/space-lxd/bin/lxd-manager-master"
  printf '#!/bin/sh\necho agent\n' > "$REL/space-lxd/bin/lxd-manager-agent"
  printf '#!/bin/sh\necho cli\n' > "$REL/space-lxd/scripts/space-lxd-cli.sh"
  printf 'stub\n' > "$REL/space-lxd/scripts/build.sh"
  printf 'stub\n' > "$REL/space-lxd/scripts/lib/space-lxd-common.sh"
  printf '<html>ui</html>\n' > "$REL/space-lxd/web/dist/index.html"
  printf 'v9.9.9\n' > "$REL/space-lxd/VERSION"
  tar -C "$REL" -czf "${WORK}/space-lxd-linux-amd64.tar.gz" space-lxd
  MOCK_RELEASE_TARBALL="${WORK}/space-lxd-linux-amd64.tar.gz"
  MOCK_RELEASE_SHA="${WORK}/space-lxd-linux-amd64.tar.gz.sha256"
  sha256sum "$MOCK_RELEASE_TARBALL" | cut -d' ' -f1 > "$MOCK_RELEASE_SHA"
  MOCK_AGENT_BIN="${WORK}/agent.bin"
  printf '#!/bin/sh\necho agent\n' > "$MOCK_AGENT_BIN"
}

# A fake source checkout: scripts/build.sh fakes the compile step.
make_source() {
  SRC="${WORK}/src"
  mkdir -p "$SRC/scripts"
  printf 'module fake\n' > "$SRC/go.mod"
  cat > "$SRC/scripts/build.sh" <<'EOF'
#!/usr/bin/env bash
set -e
mkdir -p bin web/dist
printf '#!/bin/sh\necho master\n' > bin/lxd-manager-master
printf '#!/bin/sh\necho agent\n' > bin/lxd-manager-agent
printf '<html>built</html>\n' > web/dist/index.html
EOF
  chmod +x "$SRC/scripts/build.sh"
}

setup() { # $1 = os-release content
  WORK="$(mktemp -d)"
  export MOCK_LOG="${WORK}/calls.log"
  export MOCK_STATE="${WORK}/state"
  mkdir -p "$MOCK_STATE" "$WORK/root"
  : > "$MOCK_LOG"

  export SPACE_LXD_OS_RELEASE="${WORK}/os-release"
  printf '%s\n' "$1" > "$SPACE_LXD_OS_RELEASE"

  export SPACE_LXD_APP_DIR="${WORK}/root/opt/space-lxd"
  export SPACE_LXD_STATE_DIR="${WORK}/root/var/lib/space-lxd"
  export SPACE_LXD_ETC_DIR="${WORK}/root/etc"
  export SPACE_LXD_BIN_DIR="${WORK}/root/usr/local/bin"
  export SPACE_LXD_SOURCE_DIR="${WORK}/src"
  export SPACE_LXD_COMMON_PATH="${SCRIPT_DIR}/lib/space-lxd-common.sh"
  export SPACE_LXD_RELEASE_BASE="https://example.invalid/releases/latest/download"

  write_mocks
  make_release
  make_source
  export MOCK_RELEASE_TARBALL MOCK_RELEASE_SHA MOCK_AGENT_BIN
}

cleanup() { rm -rf "$WORK"; }

run_installer() {
  OUT="$(cd "$WORK" && PATH="${WORK}/bin:/usr/bin:/bin:/usr/sbin:/sbin" \
    bash "$INSTALL_SH" 2>&1)"
  RC=$?
}

log_has() { grep -qF "$1" "$MOCK_LOG"; }

echo "== Scenario: Ubuntu 22.04 installs the daemon, the app and the service =="
setup 'NAME="Ubuntu"
VERSION_ID="22.04"
ID=ubuntu
ID_LIKE=debian
VERSION_CODENAME=jammy'
run_installer
check "installer succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "the lxd-installer wrapper was used" "$(log_has 'apt-get install -y lxd-installer' && echo 0 || echo 1)"
check "the app tree was created" "$([ -x "${SPACE_LXD_APP_DIR}/bin/lxd-manager-master" ] && echo 0 || echo 1)"
check "the UI was installed" "$([ -f "${SPACE_LXD_APP_DIR}/web/dist/index.html" ] && echo 0 || echo 1)"
check "the join script was installed" "$([ -f "${SPACE_LXD_APP_DIR}/scripts/join.sh" ] && echo 0 || echo 1)"
check "the common lib was installed" "$([ -f "${SPACE_LXD_APP_DIR}/scripts/lib/space-lxd-common.sh" ] && echo 0 || echo 1)"
check "the version was recorded" "$([ -f "${SPACE_LXD_APP_DIR}/VERSION" ] && echo 0 || echo 1)"
check "the systemd unit was written" "$([ -f "${SPACE_LXD_ETC_DIR}/systemd/system/lxd-manager-master.service" ] && echo 0 || echo 1)"
check "the unit runs the installed binary" "$(grep -q 'ExecStart=/opt/space-lxd/bin/lxd-manager-master' "${SPACE_LXD_ETC_DIR}/systemd/system/lxd-manager-master.service" && echo 0 || echo 1)"
check "the unit works in the app directory" "$(grep -q 'WorkingDirectory=/opt/space-lxd' "${SPACE_LXD_ETC_DIR}/systemd/system/lxd-manager-master.service" && echo 0 || echo 1)"
check "the unit keeps the database outside the app tree" "$(grep -q 'DB_PATH=/var/lib/space-lxd/lxd-manager.db' "${SPACE_LXD_ETC_DIR}/systemd/system/lxd-manager-master.service" && echo 0 || echo 1)"
check "the service was enabled" "$(log_has 'systemctl enable --now lxd-manager-master' && echo 0 || echo 1)"
check "the CLI was installed" "$([ -e "${SPACE_LXD_BIN_DIR}/space-lxd" ] && echo 0 || echo 1)"
check "the pool was created" "$(log_has 'lxc storage create default' && echo 0 || echo 1)"
check "the bridge was created" "$(log_has 'lxc network create lxdbr0' && echo 0 || echo 1)"
check "the profile got the root disk" "$(log_has 'lxc profile device add default root disk' && echo 0 || echo 1)"
check "the profile got the nic device" "$(log_has 'lxc profile device add default eth0 nic' && echo 0 || echo 1)"
check "the state directory was created" "$([ -d "${SPACE_LXD_STATE_DIR}" ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: Debian 12 installs the native lxd package =="
setup 'NAME="Debian GNU/Linux"
VERSION_ID="12"
ID=debian
VERSION_CODENAME=bookworm'
MOCK_APT_LXD_INSTALLER=0 run_installer
check "installer succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "the lxd deb package was installed" "$(log_has 'apt-get install -y lxd lvm2' && echo 0 || echo 1)"
check "the app was installed" "$([ -x "${SPACE_LXD_APP_DIR}/bin/lxd-manager-master" ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: RHEL 9 installs the app but no LXD daemon =="
setup 'NAME="Rocky Linux"
VERSION_ID="9.4"
ID="rocky"
ID_LIKE="rhel centos fedora"'
run_installer
check "installer succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "no LXD package was requested" "$(! log_has 'lxd-installer' && ! log_has 'install -y lxd' && echo 0 || echo 1)"
check "the operator is warned about the missing daemon" "$(echo "$OUT" | grep -qi 'LXD' && echo 0 || echo 1)"
check "the app was installed" "$([ -x "${SPACE_LXD_APP_DIR}/bin/lxd-manager-master" ] && echo 0 || echo 1)"
check "the service was enabled" "$(log_has 'systemctl enable --now lxd-manager-master' && echo 0 || echo 1)"
cleanup

echo "== Scenario: an unsupported distro fails early =="
setup 'NAME="Alpine Linux"
VERSION_ID="3.19"
ID=alpine'
run_installer
check "installer fails" "$([ "$RC" -ne 0 ] && echo 0 || echo 1)"
check "the error names the supported distros" "$(echo "$OUT" | grep -qi 'Debian\|Ubuntu' && echo 0 || echo 1)"
check "no app was installed" "$([ ! -f "${SPACE_LXD_APP_DIR}/bin/lxd-manager-master" ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: a corrupt release artifact is rejected and the build fallback runs =="
setup 'NAME="Ubuntu"
VERSION_ID="22.04"
ID=ubuntu
ID_LIKE=debian'
printf 'deadbeef\n' > "$MOCK_RELEASE_SHA"
run_installer
check "installer still succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "the corrupt artifact was refused" "$(echo "$OUT" | grep -qi 'checksum\|sha256' && echo 0 || echo 1)"
check "the source build fallback ran" "$(log_has 'npm' || log_has 'go build' && echo 0 || echo 1)"
check "the app was installed from the build" "$([ -x "${SPACE_LXD_APP_DIR}/bin/lxd-manager-master" ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: a missing release artifact falls back to the source build =="
setup 'NAME="Ubuntu"
VERSION_ID="22.04"
ID=ubuntu
ID_LIKE=debian'
MOCK_RELEASE_MISSING=1 run_installer
check "installer still succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "the source build fallback ran" "$(log_has 'npm' || log_has 'go build' && echo 0 || echo 1)"
check "the app was installed" "$([ -x "${SPACE_LXD_APP_DIR}/bin/lxd-manager-master" ] && echo 0 || echo 1)"
cleanup

echo "== Scenario: re-running the installer keeps the state =="
setup 'NAME="Ubuntu"
VERSION_ID="22.04"
ID=ubuntu
ID_LIKE=debian'
run_installer
mkdir -p "$SPACE_LXD_STATE_DIR"
printf 'db-content' > "${SPACE_LXD_STATE_DIR}/lxd-manager.db"
printf 'secret' > "${SPACE_LXD_STATE_DIR}/.jwt_secret"
run_installer
check "installer succeeds" "$([ "$RC" -eq 0 ] && echo 0 || echo 1)"
check "the database survived" "$([ -f "${SPACE_LXD_STATE_DIR}/lxd-manager.db" ] && echo 0 || echo 1)"
check "the jwt secret survived" "$([ -f "${SPACE_LXD_STATE_DIR}/.jwt_secret" ] && echo 0 || echo 1)"
check "the pool was not recreated" "$(! log_has 'lxc storage create default' && echo 0 || echo 1)"
cleanup

echo "== Scenario: a service that does not start is a failure =="
setup 'NAME="Ubuntu"
VERSION_ID="22.04"
ID=ubuntu
ID_LIKE=debian'
MOCK_SERVICE_ACTIVE=0 run_installer
check "installer fails" "$([ "$RC" -ne 0 ] && echo 0 || echo 1)"
check "the failure is explained" "$(echo "$OUT" | grep -qi 'lxd-manager-master' && echo 0 || echo 1)"
cleanup

echo
echo "passed=${PASSED} failed=${FAILED}"
[ "$FAILED" -eq 0 ]
