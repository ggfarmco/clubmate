#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 <sha>" >&2
  exit 2
fi

SHA="$1"
APPEAR_SECONDS="${WAIT_CI_APPEAR_SECONDS:-300}"
TOTAL_SECONDS="${WAIT_CI_TOTAL_SECONDS:-3600}"
INTERVAL="${WAIT_CI_INTERVAL:-20}"
RERUNS="${WAIT_CI_RERUNS:-2}"
GH="${SHIP_GH:-gh}"

unacquired() {
  SHIP_GH="$GH" "$(dirname "$0")/unacquired.sh" "$1"
}

ci_rows() {
  local event
  for event in schedule workflow_dispatch; do
    "$GH" run list --workflow ci.yml --event "$event" --limit 50 --json databaseId,headSha,status,conclusion -q "map(select(.headSha == \"$SHA\"))[] | \"\\(.databaseId) \\(.status) \\(.conclusion)\""
  done
}

start=$SECONDS
reruns=0
while :; do
  rows="$(ci_rows | sort -rn)"
  elapsed=$((SECONDS - start))
  passed="" open="" newest=""
  while read -r id status conclusion; do
    [[ -n "$id" ]] || continue
    [[ -n "$newest" ]] || newest="$id $conclusion"
    if [[ "$status" != completed ]]; then
      open=1
    elif [[ "$conclusion" == success && -z "$passed" ]]; then
      passed="$id"
    fi
  done <<<"$rows"
  if [[ -n "$passed" ]]; then
    echo "ci run $passed passed"
    exit 0
  fi
  if [[ -z "$newest" ]]; then
    if ((elapsed >= APPEAR_SECONDS)); then
      echo "error: no ci run for $SHA after ${APPEAR_SECONDS}s" >&2
      exit 1
    fi
  elif [[ -z "$open" ]]; then
    read -r id conclusion <<<"$newest"
    if ((reruns < RERUNS)) && unacquired "$id"; then
      reruns=$((reruns + 1))
      echo "ci run $id for $SHA ended $conclusion only because no runner took some jobs; rerunning them ($reruns of $RERUNS)"
      "$GH" run rerun "$id" --failed || echo "rerun of ci run $id refused; another rerun may have started it"
      start=$SECONDS
      sleep "$INTERVAL"
      continue
    fi
    echo "error: ci run $id for $SHA ended $conclusion" >&2
    exit 1
  fi
  if ((elapsed >= TOTAL_SECONDS)); then
    echo "error: ci run for $SHA still $([[ -n "$open" ]] && echo running || echo missing) after ${TOTAL_SECONDS}s" >&2
    exit 1
  fi
  sleep "$INTERVAL"
done
