#!/usr/bin/env bash
set -uo pipefail

REAL_SOURCE="${BASH_SOURCE[0]}"
while [ -h "$REAL_SOURCE" ]; do
  DIR="$(cd -P "$(dirname "$REAL_SOURCE")" && pwd)"
  REAL_SOURCE="$(readlink "$REAL_SOURCE")"
  [[ $REAL_SOURCE != /* ]] && REAL_SOURCE="$DIR/$REAL_SOURCE"
done
SCRIPT_DIR="$(cd -P "$(dirname "$REAL_SOURCE")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." 2>/dev/null && pwd)"

# Fallback repo detection if ROOT_DIR is not a git repo or missing scripts
if [ ! -f "${ROOT_DIR}/scripts/build.sh" ]; then
  if [ -f "/opt/space-lxd/scripts/build.sh" ]; then
    ROOT_DIR="/opt/space-lxd"
  elif [ -f "/home/space-lxd/space-lxd/scripts/build.sh" ]; then
    ROOT_DIR="/home/space-lxd/space-lxd"
  elif [ -f "./scripts/build.sh" ]; then
    ROOT_DIR="$(pwd)"
  fi
fi

source "$SCRIPT_DIR/lib/terminal.sh"

PORT="${PORT:-9090}"
MASTER_UNIT=lxd-manager-master.service
if [ -f "$ROOT_DIR/.space-lxd-managed" ]; then
  PORT=9090
fi

heading() {
  if terminal_is_interactive && [ -z "${NO_COLOR:-}" ]; then
    printf '\n\033[1;36m%s\033[0m\n' "$1"
  else
    printf '\n%s\n' "$1"
  fi
}

fail() { printf '  Error  %s\n' "$1" >&2; return 1; }
field() { printf '  %-12s %s\n' "$1" "$2"; }

run_logged() {
  local label="$1" log rc
  shift
  log="$(mktemp "${TMPDIR:-/tmp}/space-lxd.XXXXXX")" || return
  if run_progress "$label" "$log" "$@"; then
    rm -f -- "$log"
  else
    rc=$?
    tail -n 10 "$log" >&2
    printf '  Log    %s\n' "$log" >&2
    return "$rc"
  fi
}

show_info() {
  local status public_url master worker revision
  status="$(curl -fsS --max-time 3 "http://127.0.0.1:$PORT/api/auth/status" 2>/dev/null)" || status=""
  public_url="$(sed -n 's/.*"master_public":"\([^"]*\)".*/\1/p' <<< "$status")"
  master="$(systemctl is-active "$MASTER_UNIT" 2>/dev/null)" || :
  worker="$(systemctl is-active lxd-manager-agent.service 2>/dev/null)" || :
  revision="$(git -C "$ROOT_DIR" -c safe.directory="$ROOT_DIR" rev-parse --short HEAD 2>/dev/null)" || :
  heading 'Space LXD / Status'
  field Dashboard "${public_url:-http://localhost:$PORT}"
  field Master "${master:-unknown}"
  field Worker "${worker:-unknown}"
  field Commit "${revision:-unknown}"
  if [[ "$status" == *'"setup_completed":true'* ]]; then
    field API Ready
    field Login 'Use your existing dashboard account.'
  elif [[ "$status" == *'"setup_completed":false'* ]]; then
    field API Ready
    field Login 'Complete setup in the dashboard.'
  else
    field API Unreachable
    return 1
  fi
}

show_help() {
  heading 'Space LXD / Commands'
  printf '  %-37s %s\n' \
    'space-lxd' 'Open the interactive menu' \
    'space-lxd info | status' 'Show dashboard and service status' \
    'space-lxd start | stop | restart' 'Control the master service' \
    'space-lxd list' 'List local instances' \
    'space-lxd shell [NAME]' 'Open an instance shell' \
    'space-lxd create [NAME [IMAGE]]' 'Launch a local container' \
    'space-lxd logs [-f]' 'Read master logs or follow them live' \
    'space-lxd rebuild' 'Build the UI and binaries, then restart' \
    'space-lxd update [-y]' 'Check and install an update' \
    'space-lxd uninstall' 'Open the uninstall menu'
}

master_service() {
  local action="$1" verb
  case "$action" in
    start) verb=Starting ;;
    stop) verb=Stopping ;;
    restart) verb=Restarting ;;
  esac
  if [ "$EUID" -eq 0 ]; then
    run_logged "$verb the master service" systemctl "$action" "$MASTER_UNIT"
  else
    sudo -v || return
    run_logged "$verb the master service" sudo -n systemctl "$action" "$MASTER_UNIT"
  fi
}

require_lxc() {
  command -v lxc >/dev/null || fail 'The lxc command is unavailable.'
}

list_containers() {
  require_lxc || return
  lxc list
}

connect_terminal() {
  local name="${1:-}"
  require_lxc || return
  if [ -z "$name" ]; then
    [ -t 0 ] || { fail 'Usage: space-lxd shell NAME'; return; }
    lxc list --columns n,s,4 -f table || return
    read -rp 'Instance name: ' name || return
  fi
  [[ "$name" =~ ^[[:alnum:]][[:alnum:]_-]*$ ]] || { fail 'Enter a valid instance name.'; return; }
  lxc exec "$name" -- /bin/sh -c 'if command -v bash >/dev/null; then exec bash; else exec sh; fi'
}

view_logs() {
  local args=(-u "$MASTER_UNIT" -n 50 --no-pager)
  case "${1:-}" in
    "") ;;
    -f|--follow) args+=(-f) ;;
    *) fail 'Usage: space-lxd logs [-f]'; return ;;
  esac
  if [ "$EUID" -eq 0 ]; then
    journalctl "${args[@]}"
  else
    sudo journalctl "${args[@]}"
  fi
}

rebuild_app() {
  if [ -f "$ROOT_DIR/.space-lxd-managed" ] && [ "$EUID" -ne 0 ]; then
    fail 'Run sudo space-lxd rebuild for a managed installation.'
    return
  fi
  run_logged 'Building the UI and binaries' env CGO_ENABLED=0 bash "$ROOT_DIR/scripts/build.sh" &&
    master_service restart
}

quick_create() {
  local name="${1:-}" image="${2:-}" ram=2 cpu=2
  require_lxc || return
  if [ -z "$name" ]; then
    [ -t 0 ] || { fail 'Usage: space-lxd create NAME [IMAGE]'; return; }
    read -rp 'Instance name: ' name || return
    read -rp 'Image [ubuntu:lts]: ' image || return
    read -rp 'Memory in GB [2]: ' ram || return
    read -rp 'CPU cores [2]: ' cpu || return
  fi
  image="${image:-ubuntu:lts}" ram="${ram:-2}" cpu="${cpu:-2}"
  if [[ ! "$name" =~ ^[[:alnum:]][[:alnum:]_-]*$ || "$image" == -* ||
      ! "$ram" =~ ^[1-9][0-9]*$ || ! "$cpu" =~ ^[1-9][0-9]*$ ]]; then
    fail 'Enter a valid instance name, image, memory size, and CPU count.'
    return
  fi
  run_logged "Launching $name from $image" lxc launch "$image" "$name" -c "limits.memory=${ram}GB" -c "limits.cpu=$cpu"
}

clean_uninstall() {
  exec bash "$ROOT_DIR/scripts/uninstall.sh"
}

check_and_update() {
  local installed available confirm worktree
  local git_cmd=(git -C "$ROOT_DIR" -c "safe.directory=$ROOT_DIR")
  if [ -f "$ROOT_DIR/.space-lxd-managed" ] && [ "$EUID" -ne 0 ]; then
    fail 'Run sudo space-lxd update for a managed installation.'
    return
  fi
  worktree="$("${git_cmd[@]}" status --porcelain)" || return
  [ -z "$worktree" ] || { fail 'Commit or stash local changes before updating.'; return; }
  run_logged 'Fetching the latest release branch' "${git_cmd[@]}" fetch --quiet origin main || return
  installed="$("${git_cmd[@]}" rev-parse --short HEAD)" || return
  available="$("${git_cmd[@]}" rev-parse --short origin/main)" || return
  field Installed "$installed"
  field Available "$available"
  if [ "$installed" = "$available" ]; then
    printf '  Space LXD is up to date.\n'
    return
  fi
  "${git_cmd[@]}" merge-base --is-ancestor HEAD origin/main ||
    { fail 'Back up local commits before updating.'; return; }
  if [[ "${1:-}" != -y && "${1:-}" != --yes && "${SPACE_LXD_UPDATE_YES:-0}" != 1 ]]; then
    [ -t 0 ] || { fail 'Use space-lxd update -y to confirm a non-interactive update.'; return; }
    read -rp 'Install this update? [y/N] ' confirm || return
    [[ "$confirm" == [yY] ]] || return 0
  fi
  if [ -f "$ROOT_DIR/.space-lxd-managed" ]; then
    "${git_cmd[@]}" show origin/main:install.sh | bash -s -- --update
  else
    run_logged 'Applying the update' "${git_cmd[@]}" merge --ff-only origin/main &&
      rebuild_app
  fi
}

interactive_menu() {
  if [ ! -t 0 ]; then
    show_help
    return
  fi
  local choice
  while true; do
    heading 'Space LXD / Control panel'
    printf '  1  Status             2  Start master\n  3  Stop master        4  Restart master\n  5  Create container   6  List instances\n  7  Instance shell     8  Follow logs\n  9  Rebuild           10  Update\n 11  Uninstall          0  Exit\n\n'
    read -rp 'Select an action: ' choice || return
    case "$choice" in
      1) show_info ;;
      2) master_service start ;;
      3) master_service stop ;;
      4) master_service restart ;;
      5) quick_create ;;
      6) list_containers ;;
      7) connect_terminal ;;
      8) view_logs -f ;;
      9) rebuild_app ;;
      10) check_and_update ;;
      11) clean_uninstall ;;
      0) return 0 ;;
      *) fail 'Choose an action from the menu.' ;;
    esac
  done
}

case "${1:-}" in
  info|status) show_info ;;
  help|-h|--help) show_help ;;
  start|stop|restart) master_service "$1" ;;
  list) list_containers ;;
  shell) connect_terminal "${2:-}" ;;
  create) quick_create "${2:-}" "${3:-}" ;;
  logs) view_logs "${2:-}" ;;
  rebuild) rebuild_app ;;
  update) check_and_update "${2:-}" ;;
  uninstall|purge) clean_uninstall ;;
  "") interactive_menu ;;
  *) printf 'Unknown command: %s\n' "$1" >&2; show_help >&2; exit 2 ;;
esac
