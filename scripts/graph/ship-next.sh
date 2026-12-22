#!/usr/bin/env bash
set -uo pipefail

fail() {
  echo "ship-next.sh: $*" >&2
  exit 1
}

cd "$(dirname "$0")/../.." || exit 1
[[ -n "${CLUBMATE_WORKSPACE_ID:-}" ]] || fail "CLUBMATE_WORKSPACE_ID is not set"
git fetch -q --tags origin || fail "fetching tags from origin failed"
source scripts/release/common.sh
SHA="$(git rev-parse origin/main)" || fail "no origin/main to release"
TAGGED="$(git tag -l 'v*' --points-at "$SHA")"
if [[ -n "$TAGGED" ]]; then
  echo "$SHA, the tip of origin/main, is already tagged $TAGGED: nothing new to release"
  exit 0
fi
VERSION="$(next_version)" || fail "no version for the release"
echo "shipping $VERSION on $SHA"
scripts/release/ship.sh "$VERSION" "$SHA" "$CLUBMATE_WORKSPACE_ID" || exit
scripts/release/flaky-backlog.sh "$SHA" "$CLUBMATE_WORKSPACE_ID" || echo "ship-next.sh: filing flaky tests failed" >&2
