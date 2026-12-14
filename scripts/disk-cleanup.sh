#!/usr/bin/env bash
set -uo pipefail

[[ $# -eq 0 || "$1" == "--dry-run" ]] || { echo "usage: $0 [--dry-run]   free disk space: stale cm-* simulators, old go-build and Test* temp dirs, xctrace ktrace files, idle worktree build dirs, old scratchpads; the Go build cache only when space is low" >&2; exit 2; }
DRY=0
[[ "${1:-}" == "--dry-run" ]] && DRY=1

LOW_GB="${DISK_CLEANUP_LOW_GB:-80}"
WARN_GB="${DISK_CLEANUP_WARN_GB:-40}"
VOL="${DISK_CLEANUP_VOLUME:-/System/Volumes/Data}"
PTMP="${DISK_CLEANUP_PRIVATE_TMP:-/private/tmp}"
TMP="${TMPDIR:-/tmp}"
TMP="${TMP%/}"
SIMS="$HOME/Library/Developer/CoreSimulator/Devices"
HERE="$(cd "$(dirname "$0")" && pwd)"
MAIN="${DISK_CLEANUP_MAIN-$(git -C "$HERE" rev-parse --path-format=absolute --git-common-dir 2>/dev/null)}"
MAIN="${MAIN%/.git}"
SIM=0 TMPS=0 TESTS=0 KT=0 WT=0 SCRATCH=0 DD=0 GOC=no

free_gb() {
  df -g "$VOL" | awk 'NR==2 {print $4}'
}

act() {
  if [[ "$DRY" == 1 ]]; then
    echo "would $*"
  else
    "$@"
  fi
}

note() {
  eval "$1=\$(( $1 + 1 ))"
  echo "removed $2"
}

CWDS="$(lsof -d cwd -Fn 2>/dev/null | sed -n 's/^n//p')"
COMMS="$(ps -axo comm=)"

held() {
  grep -qxF "$1" <<<"$CWDS" && return 0
  grep -qF "$1/" <<<"$CWDS" && return 0
  grep -qF "$1/" <<<"$COMMS"
}

recent() {
  [[ -n "$(find "$1" -mmin "-$2" -print -quit 2>/dev/null)" ]]
}

size() {
  du -sh "$1" 2>/dev/null | awk '{print $1}'
}

old_dir() {
  [[ -d "$1" ]] || return 1
  recent "$1" "$2" && return 1
  held "$1" && return 1
  return 0
}

BEFORE="$(free_gb)"

if [[ "$DRY" == 1 ]]; then
  "$HERE/sim.sh" reap --dry-run
else
  "$HERE/sim.sh" reap
fi

while read -r line; do
  [[ "$line" == *"(Booted)"* ]] && continue
  udid="$(grep -oE '[0-9A-F-]{36}' <<<"$line")"
  name="$(sed -E 's/^ *//; s/ \([0-9A-F-]{36}\).*//' <<<"$line")"
  dir="$SIMS/$udid"
  [[ -n "$udid" && -d "$dir" ]] || continue
  recent "$dir/device.plist" 1440 && continue
  s="$(size "$dir")"
  act xcrun simctl delete "$udid" && note SIM "simulator $name ($s)"
done < <(xcrun simctl list devices 2>/dev/null | grep -E '^ +cm-')
act xcrun simctl delete unavailable 2>/dev/null

for d in "$TMP"/go-build* "$PTMP"/go-build*; do
  old_dir "$d" 1440 || continue
  s="$(size "$d")"
  act rm -rf "$d" && note TMPS "$(basename "$d") ($s)"
done

for d in "$TMP"/Test*; do
  old_dir "$d" 1440 || continue
  act rm -rf "$d" && note TESTS "$(basename "$d")"
done

if ! pgrep -x xctrace >/dev/null; then
  for f in "$TMP"/instruments*.ktrace; do
    [[ -f "$f" ]] || continue
    recent "$f" 60 && continue
    lsof "$f" >/dev/null 2>&1 && continue
    s="$(size "$f")"
    act rm -f "$f" && note KT "$(basename "$f") ($s)"
  done
fi

if [[ -n "$MAIN" ]]; then
  while read -r wt; do
    [[ "$wt" == "$MAIN" || ! -d "$wt/build" ]] && continue
    recent "$wt" 2880 && continue
    held "$wt" && continue
    s="$(size "$wt/build")"
    act rm -rf "$wt/build" && note WT "${wt#"$MAIN"/}/build ($s)"
  done < <(git -C "$MAIN" worktree list --porcelain | awk '/^worktree /{print substr($0, 10)}')
fi

for d in "$PTMP"/claude-"$(id -u)"/*/; do
  d="${d%/}"
  old_dir "$d" 4320 || continue
  s="$(size "$d")"
  act rm -rf "$d" && note SCRATCH "scratch $(basename "$d") ($s)"
done

for d in "$HOME"/Library/Developer/Xcode/DerivedData/*/; do
  d="${d%/}"
  [[ -d "$d" ]] || continue
  recent "$d" 10080 && continue
  s="$(size "$d")"
  act rm -rf "$d" && note DD "DerivedData $(basename "$d") ($s)"
done

command -v uv >/dev/null && act uv cache prune -q 2>/dev/null
command -v brew >/dev/null && act brew cleanup -q --prune=7 >/dev/null 2>&1

if (( $(free_gb) < LOW_GB )); then
  s="$(size "$(go env GOCACHE)")"
  act go clean -cache && GOC="$s" && echo "removed go build cache ($s)"
fi

AFTER="$(free_gb)"
STATUS=ok
(( AFTER < WARN_GB )) && STATUS=LOW
echo "disk $STATUS: free ${BEFORE}G -> ${AFTER}G; removed simulators $SIM, go-build dirs $TMPS, test dirs $TESTS, ktrace files $KT, worktree builds $WT, scratchpads $SCRATCH, DerivedData $DD, go cache $GOC"
[[ "$STATUS" == LOW ]] && exit 3
exit 0
