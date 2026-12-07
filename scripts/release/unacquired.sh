#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 <run id>" >&2
  exit 2
fi

GH="${SHIP_GH:-gh}"
[[ "$("$GH" run view "$1" --json jobs -q '[.jobs[] | select(.conclusion != "success" and .conclusion != "skipped")] | length > 0 and all(.conclusion == "cancelled" and (.steps | length) == 0)')" == true ]]
