#!/usr/bin/env bash
set -euo pipefail

: "${INVOCATION_ID:?This script requires a systemd invocation ID}"
directory=/var/lib/space-lxd-update

write_status() (
  status="$(mktemp "$directory/.status.XXXXXX")"
  trap 'rm -f -- "$status"' EXIT
  printf '%s %s %s\n' "$INVOCATION_ID" "$1" "${2:-}" > "$status"
  chmod 0644 "$status"
  mv -T -- "$status" "$directory/status"
)

case "${1:-}" in
  run)
    rm -f -- "$directory/"*.log
    log="$directory/$INVOCATION_ID.log"
    install -m 0640 -g space-lxd /dev/null "$log"
    write_status running
    /usr/local/bin/space-lxd update -y 2>&1 | tee -a "$log"
    ;;
  running|succeeded|failed)
    write_status "$1" "${2:-}"
    ;;
  *) exit 2 ;;
esac
