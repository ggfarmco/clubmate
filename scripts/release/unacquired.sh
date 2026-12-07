#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 <run id>" >&2
  exit 2
fi

GH="${SHIP_GH:-gh}"
TRIES="${UNACQUIRED_TRIES:-5}"
WAIT="${UNACQUIRED_WAIT:-10}"

for ((i = 1; i <= TRIES; i++)); do
  if out="$("$GH" run view "$1" --json jobs -q '[.jobs[] | select(.conclusion != "success" and .conclusion != "skipped")] | length > 0 and all(.conclusion == "cancelled" and (.steps | length) == 0)')"; then
    [[ "$out" == true ]]
    exit
  fi
  ((i < TRIES)) && sleep "$WAIT"
done
echo "error: reading the jobs of run $1 failed $TRIES times" >&2
exit 1
