#!/usr/bin/env bash
REPO=ggfarmco/clubmate
CM="${SHIP_CLUBMATE:-/Applications/Clubmate.app/Contents/Resources/bin/clubmate}"
GH="${SHIP_GH:-gh}"
ACCOUNT="${SHIP_GH_ACCOUNT:-0xnorimori}"

notify() {
  local kind="$1"
  shift
  env -i HOME="$HOME" PATH=/usr/bin:/bin "$CM" notify --workspace "$WS" --kind "$kind" --title "Clubmate release v$VERSION" "$*"
}

pause_slots() {
  env -i HOME="$HOME" PATH=/usr/bin:/bin "$CM" command run agents.slot-pause --workspace "$WS" --args "{\"label\":\"$1\",\"pid\":$$}"
}

use_ship_account() {
  [[ -z "${GH_TOKEN:-}" ]] || return 0
  if GH_TOKEN="$("$GH" auth token --user "$ACCOUNT" 2>/dev/null)" && [[ -n "$GH_TOKEN" ]]; then
    export GH_TOKEN
  else
    unset GH_TOKEN
    echo "gh has no account $ACCOUNT; using its active account, which may have no right to publish, rerun, start or cancel runs"
  fi
}

next_version() {
  local latest
  latest="$(git tag -l 'v*' --sort=-v:refname | head -1)"
  [[ "$latest" =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || {
    echo "newest tag '$latest' is not vX.Y.Z" >&2
    return 1
  }
  echo "${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.$((BASH_REMATCH[3] + 1))"
}

# A beta tag never starts with v: next_version and deltas.sh read the v tags.
next_beta() {
  local latest
  latest="$(git tag -l "beta-$1-*" --sort=-v:refname | head -1)"
  echo $((${latest##*-} + 1))
}
