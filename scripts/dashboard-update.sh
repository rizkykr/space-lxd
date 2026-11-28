#!/usr/bin/env bash
set -euo pipefail

case "${1:-}" in
  running|succeeded|failed) ;;
  *) exit 2 ;;
esac
: "${INVOCATION_ID:?This script requires a systemd invocation ID}"
directory=/var/lib/space-lxd-update
status="$(mktemp "$directory/.status.XXXXXX")"
trap 'rm -f -- "$status"' EXIT
printf '%s %s\n' "$INVOCATION_ID" "$1" > "$status"
chmod 0644 "$status"
mv -T -- "$status" "$directory/status"
