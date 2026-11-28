# Shared terminal progress for commands whose output is written to a log.
terminal_is_interactive() {
  [[ -t 1 && ${TERM:-dumb} != dumb ]]
}

run_progress() (
  local label="$1" log="$2" animation="" rc=0 started=$SECONDS
  shift 2

  stop_animation() {
    if [ -n "$animation" ]; then
      kill "$animation" 2>/dev/null || true
      wait "$animation" 2>/dev/null || true
      animation=""
      printf '\r\033[K'
    fi
  }

  trap stop_animation EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  if terminal_is_interactive; then
    (
      while :; do
        for frame in '|' '/' '-' '\'; do
          printf '\r\033[K  %s  %s (%ss)' "$frame" "$label" "$((SECONDS - started))"
          sleep 0.15
        done
      done
    ) &
    animation=$!
  else
    printf '  ...  %s\n' "$label"
  fi

  "$@" >>"$log" 2>&1 || rc=$?
  stop_animation
  if [ "$rc" -eq 0 ]; then
    printf '  OK   %s (%ss)\n' "$label" "$((SECONDS - started))"
  else
    printf '  FAIL %s (%ss)\n' "$label" "$((SECONDS - started))" >&2
  fi
  return "$rc"
)
