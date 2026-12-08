#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 3 ]] || ! [[ "$2" =~ ^[1-9][0-9]*$ && "$3" =~ ^[1-9][0-9]*$ ]] || (($2 > $3)); then
  echo "usage: $0 <package dir> <part 1..count> <count>" >&2
  exit 2
fi

DIR="$1"
PART="$2"
COUNT="$3"

names="$(sed -nE 's/^func (Test[A-Za-z0-9_]*)\(.*/\1/p' "$DIR"/*_test.go | grep -vx TestMain | sort -u)"
[[ -n "$names" ]] || {
  echo "shard-tests.sh: no tests in $DIR" >&2
  exit 1
}

pick() {
  awk -v part="$1" -v count="$COUNT" '(NR - 1) % count == part - 1' <<<"$names" | paste -sd'|' -
}

if ((PART < COUNT)); then
  echo "-run=^($(pick "$PART"))\$"
  exit 0
fi
others=""
for ((i = 1; i < COUNT; i++)); do
  others+="${others:+|}$(pick "$i")"
done
if [[ -n "$others" ]]; then
  echo "-skip=^($others)\$"
fi
