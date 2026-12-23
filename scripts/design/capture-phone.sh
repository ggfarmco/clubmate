#!/usr/bin/env bash
set -uo pipefail

fail() {
  echo "capture-phone.sh: $*" >&2
  exit 1
}

. "$(cd "$(dirname "$0")" && pwd)/lib.sh"

board() {
  jq -er --arg id "$1" '.shots[] | select(.id == $id and .device != "mac") | "\(.device) \(.look) \(.wait // 2) \(.args)"' "$CATALOG"
}

limited() {
  perl -e 'alarm shift; exec @ARGV or exit 127' "$@"
}

simctl() {
  limited 120 xcrun simctl "$@"
}

PAIR='clubmate://pair?v=1&c=ABCDEF&h=100.101.1.2&p=47622&id=mac-mock&n=Mac%20Studio&e=4000000000'

TREE="" OUT="" SIM="" BUILD=1 DRY=0
BOARDS=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --tree) [[ $# -ge 2 ]] || fail "--tree needs a value"; TREE="$2"; shift 2 ;;
    --out) [[ $# -ge 2 ]] || fail "--out needs a value"; OUT="$2"; shift 2 ;;
    --sim) [[ $# -ge 2 ]] || fail "--sim needs a value"; SIM="$2"; shift 2 ;;
    --no-build) BUILD=0; shift ;;
    --dry-run) DRY=1; shift ;;
    -*) fail "unknown option $1" ;;
    *) BOARDS+=("$1"); shift ;;
  esac
done

for b in ${BOARDS[@]+"${BOARDS[@]}"}; do
  if ! board "$b" >/dev/null; then
    echo "capture-phone.sh: unknown board $b" >&2
    exit 2
  fi
done
[[ -n "$TREE" ]] || fail "--tree is required"
[[ "$TREE" == /* ]] || fail "--tree must be an absolute path: $TREE"
[[ -d "$TREE" ]] || fail "--tree $TREE is not a directory"
[[ -n "$OUT" ]] || fail "--out is required"
[[ -n "$SIM" ]] || fail "--sim is required"
[[ ${#BOARDS[@]} -gt 0 ]] || fail "no boards given"

if [[ "$DRY" -eq 1 ]]; then
  for b in "${BOARDS[@]}"; do
    read -r device look wait extra <<<"$(board "$b")"
    echo "would $b $device $look ${wait}s $extra"
  done
  exit 0
fi

mkdir -p "$OUT" || fail "cannot create $OUT"
OUT="$(cd "$OUT" && pwd)" || fail "cannot enter $OUT"
APP="$TREE/build/CompanionDerivedData/Build/Products/Debug-iphonesimulator/Companion.app"
FIXTURES="$TREE/client/CompanionKit/Tests/CompanionKitTests/Fixtures"

if [[ "$BUILD" -eq 1 ]]; then
  if ! make -C "$TREE" companion >"$OUT/make-companion.log" 2>&1; then
    tail -20 "$OUT/make-companion.log" >&2
    fail "make companion failed in $TREE (log: $OUT/make-companion.log)"
  fi
fi
[[ -d "$APP" ]] || fail "no app at $APP: build it or drop --no-build"
[[ -d "$FIXTURES" ]] || fail "no fixtures at $FIXTURES"
BUNDLE="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$APP/Info.plist" 2>/dev/null)" || fail "no bundle id in $APP/Info.plist"

UDID=""
cleanup() {
  [[ -n "$UDID" ]] || return 0
  simctl shutdown "$UDID" >/dev/null 2>&1
  simctl delete "$UDID" >/dev/null 2>&1
}

simulator() {
  local name="$1" model="$2"
  UDID="$(simctl list devices | grep -F " $name (" | grep -oE '[0-9A-F-]{36}' | head -1)"
  [[ -n "$UDID" ]] || UDID="$(simctl create "$name" "$model" 2>/dev/null)" || { UDID=""; echo "cannot create simulator $name"; return 1; }
  limited 600 xcrun simctl bootstatus "$UDID" -b >/dev/null 2>&1 || { echo "simulator $name did not boot"; return 1; }
  simctl status_bar "$UDID" override --time 9:41 >/dev/null 2>&1 || { echo "status bar override on $name failed"; return 1; }
}

take() {
  local b="$1" look="$2" wait="$3" ready="$OUT/$1.ready"
  shift 3
  simctl ui "$UDID" appearance "$look" >/dev/null 2>&1 || { echo "setting $look appearance failed"; return 1; }
  simctl uninstall "$UDID" "$BUNDLE" >/dev/null 2>&1
  simctl install "$UDID" "$APP" >/dev/null 2>&1 || { echo "installing $APP failed"; return 1; }
  rm -f "$ready"
  simctl launch "$UDID" "$BUNDLE" -fixtures "$FIXTURES" -autoConfirmPairing YES -pair "$PAIR" -ready "$ready" "$@" >/dev/null 2>&1 || { echo "launching $BUNDLE failed"; return 1; }
  for _ in $(seq 1 300); do
    [[ -e "$ready" ]] && break
    sleep 0.2
  done
  [[ -e "$ready" ]] || { echo "the app was not ready in 60 s"; return 1; }
  rm -f "$ready"
  sleep "$wait"
  simctl io "$UDID" screenshot "$OUT/$b.png" >/dev/null 2>&1 || { echo "screenshot failed"; return 1; }
  simctl terminate "$UDID" "$BUNDLE" >/dev/null 2>&1
  return 0
}

capture_device() {
  local kind="$1" name="$2" model="$3" b device look wait extra why ready=0
  local args
  trap cleanup EXIT
  trap 'exit 1' INT TERM
  for b in "${BOARDS[@]}"; do
    read -r device look wait extra <<<"$(board "$b")"
    [[ "$device" == "$kind" ]] || continue
    if [[ "$ready" == 0 ]]; then
      simulator "$name" "$model" > "$OUT/$kind.err" || { ready=no; }
      [[ "$ready" == no ]] || ready=1
    fi
    if [[ "$ready" == no ]]; then
      echo "skipped $b $(cat "$OUT/$kind.err")"
      continue
    fi
    read -r -a args <<<"$extra"
    if why="$(take "$b" "$look" "$wait" "${args[@]}")"; then
      echo "shot $b $OUT/$b.png"
    else
      echo "skipped $b $why"
    fi
  done
  rm -f "$OUT/$kind.err"
}

limited 60 xcrun simctl list devices >/dev/null 2>&1 || fail "the simulator service does not answer"
"$(dirname "$0")/../sim.sh" reap >&2
(capture_device iphone "$SIM" "iPhone 18 Pro"; exit) &
(capture_device ipad "$SIM-ipad" "iPad Pro 11-inch (M5)"; exit) &
trap 'kill $(jobs -p) 2>/dev/null; wait; exit 1' INT TERM
wait
