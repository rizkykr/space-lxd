#!/usr/bin/env bash
set -euo pipefail

if [[ "$EUID" != 0 || "$#" -gt 1 ]]; then
  echo "Usage: sudo bash upgrade-agent.sh [trusted-agent-binary]" >&2
  exit 1
fi

binary=/usr/local/bin/lxd-manager-agent
unit=lxd-manager-agent.service
request=/var/lib/lxd-manager-agent-update/target
env_file=/etc/lxd-manager/agent.env
if [[ ! -x "$binary" || ! -s "$env_file" ]] ||
   [[ "$(systemctl show --property=LoadState --value "$unit")" != loaded ]]; then
  echo "A registered worker agent and update request are required." >&2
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
    if systemctl restart "$unit" && systemctl is-active --quiet "$unit"; then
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

if [[ "$#" == 1 ]]; then
  if [[ ! -f "$1" || ! -x "$1" ]]; then
    echo "A trusted executable worker binary is required." >&2
    exit 1
  fi
  install -m 0755 -o root -g root -- "$1" "$stage/next"
  version=$(timeout 5s "$stage/next" --version)
  if [[ ! "$version" =~ ^space-lxd-agent\ ([a-f0-9]{40}|development)$ ]]; then
    echo "Unexpected worker binary version output." >&2
    exit 1
  fi

  space_user="$(sed -n 's/^SPACE_USER="\([^"]*\)"$/\1/p' "$env_file" | head -n 1)"
  if [[ ! "$space_user" =~ ^[a-z_][a-z0-9_-]*\$?$ ]]; then
    echo "Invalid service user in agent configuration." >&2
    exit 1
  fi
  install -d -o root -g root -m 0755 /usr/local/sbin
  install -o root -g root -m 0755 "$0" /usr/local/sbin/space-lxd-agent-upgrade
  install -d -o "$space_user" -g "$space_user" -m 0700 /var/lib/lxd-manager-agent-update
  sudoers_tmp=$(mktemp /etc/sudoers.d/.space-lxd-agent-update.XXXXXX)
  printf '%s ALL=(root) NOPASSWD: /usr/bin/systemd-run --quiet --wait --collect --unit=space-lxd-agent-upgrade --property=Type=oneshot /usr/local/sbin/space-lxd-agent-upgrade\n' "$space_user" > "$sudoers_tmp"
  chmod 0440 "$sudoers_tmp"
  if ! visudo -cf "$sudoers_tmp"; then
    rm -f -- "$sudoers_tmp"
    echo "Invalid worker update sudoers configuration." >&2
    exit 1
  fi
  mv -f -- "$sudoers_tmp" /etc/sudoers.d/space-lxd-agent-update
  visudo -c >/dev/null
else
  if [[ ! -f "$request" ]]; then
    echo "A worker update request is required." >&2
    exit 1
  fi
  read -r revision expected arch < "$request"
  if [[ ! "$revision" =~ ^[a-f0-9]{40}$ || ! "$expected" =~ ^[a-f0-9]{64}$ ||
        ( "$arch" != amd64 && "$arch" != arm64 ) ]]; then
    echo "Invalid worker update request." >&2
    exit 1
  fi
  case "$(uname -m)" in
    x86_64) local_arch=amd64 ;;
    aarch64|arm64) local_arch=arm64 ;;
    *) echo "Unsupported worker architecture: $(uname -m)." >&2; exit 1 ;;
  esac
  if [[ "$arch" != "$local_arch" ]]; then
    echo "Update request architecture does not match this worker." >&2
    exit 1
  fi

  master_url="$(sed -n 's/^MASTER_URL="\([^"]*\)"$/\1/p' "$env_file" | head -n 1)"
  master_url="${master_url%%,*}"
  case "$master_url" in
    http://*|https://*) ;;
    *) echo "Invalid master URL in agent configuration." >&2; exit 1 ;;
  esac
  master_url="${master_url%/}"
  if ! curl -fsSL --connect-timeout 10 --max-time 120 --retry 3 --retry-delay 2 \
    "${master_url}/downloads/lxd-manager-agent?arch=${arch}" -o "$stage/next"; then
    echo "Could not download the worker agent from the master." >&2
    exit 1
  fi
  if [[ "$(sha256sum "$stage/next" | cut -d' ' -f1)" != "$expected" ]]; then
    echo "Worker agent checksum does not match the master update request." >&2
    exit 1
  fi
  chmod 0755 "$stage/next"
  version=$(timeout 5s "$stage/next" --version)
  if [[ "$version" != "space-lxd-agent $revision" ]]; then
    echo "Downloaded worker agent revision does not match the update request." >&2
    exit 1
  fi
fi
if cmp -s "$binary" "$stage/next"; then
  exit 0
fi

cp -p -- "$binary" "$stage/previous"
pending=1
mv -T -- "$stage/next" "$binary"
old_pid=$(systemctl show --property=MainPID --value "$unit" || true)
if systemctl restart "$unit" && systemctl is-active --quiet "$unit"; then
  new_pid=""
  stable=0
  for _ in {1..30}; do
    if ! systemctl is-active --quiet "$unit"; then
      new_pid=""
      stable=0
      sleep 1
      continue
    fi
    current_pid=$(systemctl show --property=MainPID --value "$unit" || true)
    if [[ "$current_pid" =~ ^[1-9][0-9]*$ && "$current_pid" != "$old_pid" ]]; then
      if [[ "$current_pid" == "$new_pid" ]]; then
        stable=$((stable + 1))
      else
        new_pid="$current_pid"
        stable=0
      fi
    else
      new_pid=""
      stable=0
    fi
    if [[ "$stable" -ge 10 ]]; then
      pending=0
      printf 'Installed %s.\n' "$version"
      exit 0
    fi
    sleep 1
  done
fi

echo "New worker agent failed to stay active." >&2
exit 1
