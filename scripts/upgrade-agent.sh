#!/usr/bin/env bash
set -euo pipefail

if [[ "$EUID" != 0 || "$#" != 1 ]]; then
  echo "Usage: sudo bash upgrade-agent.sh /path/to/trusted/lxd-manager-agent" >&2
  exit 1
fi

binary=/usr/local/bin/lxd-manager-agent
unit=lxd-manager-agent.service
if [[ ! -f "$1" || ! -x "$binary" || ! -s /etc/lxd-manager/agent.env ]] ||
   [[ "$(systemctl show --property=LoadState --value "$unit")" != loaded ]]; then
  echo "A downloaded agent binary and an existing registered worker are required." >&2
  exit 1
fi

exec 9>/run/lock/space-lxd-agent-upgrade.lock
flock -n 9 || { echo "Another worker upgrade is running." >&2; exit 1; }
stage=$(mktemp -d /usr/local/bin/.space-lxd-agent-upgrade.XXXXXX)
pending=0
cleanup() {
  if [[ "$pending" == 1 ]]; then
    if ! mv -T -- "$stage/previous" "$binary"; then
      echo "Could not restore the previous agent. Backup retained at $stage/previous." >&2
      return
    fi
    if systemctl restart "$unit"; then
      echo "Previous worker agent restored." >&2
    else
      echo "Previous binary restored, but the worker service could not start." >&2
    fi
  fi
  rm -rf -- "$stage"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

install -m 0755 -o root -g root -- "$1" "$stage/next"
version=$(timeout 5s "$stage/next" --version)
if [[ ! "$version" =~ ^space-lxd-agent\ ([a-f0-9]{40}|development)$ ]]; then
  echo "Unexpected worker binary version output." >&2
  exit 1
fi
if cmp -s "$binary" "$stage/next"; then
  systemctl is-active --quiet "$unit" || systemctl start "$unit"
  printf '%s is already installed.\n' "$version"
  exit 0
fi

cp -p -- "$binary" "$stage/previous"
pending=1
mv -T -- "$stage/next" "$binary"
if systemctl restart "$unit" && systemctl is-active --quiet "$unit"; then
  pid=$(systemctl show --property=MainPID --value "$unit" || true)
  sleep 3
  if [[ "$pid" =~ ^[1-9][0-9]*$ ]] && systemctl is-active --quiet "$unit" &&
     [[ "$(systemctl show --property=MainPID --value "$unit")" == "$pid" ]]; then
    pending=0
    printf 'Installed %s. Confirm the worker reconnects in the dashboard.\n' "$version"
    exit 0
  fi
fi

echo "New worker agent failed to stay active." >&2
exit 1
