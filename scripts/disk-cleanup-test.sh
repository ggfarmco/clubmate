#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$ROOT/build"
TMP="$(mktemp -d "$ROOT/build/disk-cleanup-test.XXXXXX")"
PIDS=()
trap 'kill "${PIDS[@]}" 2>/dev/null; rm -rf "$TMP"' EXIT

STALE=00000000-0000-0000-0000-00000000000A
BOOTED=00000000-0000-0000-0000-00000000000B
APP=00000000-0000-0000-0000-00000000000C
export HOME="$TMP/home" TMPDIR="$TMP/tmp/" STATE="$TMP/state"
export DISK_CLEANUP_PRIVATE_TMP="$TMP/ptmp" DISK_CLEANUP_MAIN="" DISK_CLEANUP_LOW_GB=0 DISK_CLEANUP_WARN_GB=0
SIMS="$HOME/Library/Developer/CoreSimulator/Devices"
mkdir -p "$TMP/bin" "$STATE" "$TMPDIR" "$DISK_CLEANUP_PRIVATE_TMP"
for u in $STALE $BOOTED $APP; do
  mkdir -p "$SIMS/$u/data/Containers/Bundle/Application"
  touch "$SIMS/$u/device.plist"
done

cat >"$TMP/bin/xcrun" <<EOF
#!/usr/bin/env bash
echo "\$*" >>"\$STATE/xcrun.log"
case "\$2" in
  list)
    [[ "\${4:-}" == booted ]] || echo "    cm-stale ($STALE) (Shutdown)"
    echo "    cm-booted ($BOOTED) (Booted)"
    echo "    cm-app ($APP) (Booted)"
    ;;
  spawn)
    [[ "\$3" == $APP ]] && echo "123 0 UIKitApplication:com.clubmate.companion[1][rb-legacy]"
    ;;
esac
exit 0
EOF
printf '#!/usr/bin/env bash\necho "Filesystem 1G-blocks Used Available"\necho "fake 100 50 50"\n' >"$TMP/bin/df"
printf '#!/usr/bin/env bash\nexit 1\n' >"$TMP/bin/uv"
cp "$TMP/bin/uv" "$TMP/bin/brew"
chmod +x "$TMP/bin/"*
export PATH="$TMP/bin:$PATH"

age() {
  find "$1" -exec touch -t 202001010000 {} +
}

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

mkdir -p "$TMPDIR/TestOld123/001" "$TMPDIR/TestNew456/001" "$TMPDIR/TestHeld789/001"
echo x >"$TMPDIR/TestOld123/001/f"
echo x >"$TMPDIR/instrumentsOld.ktrace"
age "$TMPDIR/TestOld123"
age "$TMPDIR/TestHeld789"
age "$TMPDIR/instrumentsOld.ktrace"
age "$SIMS/$STALE"
age "$SIMS/$BOOTED"
age "$SIMS/$APP"
(cd "$TMPDIR/TestHeld789/001" && exec sleep 300) &
PIDS+=($!)
printf '#include <unistd.h>\nint main(void) { for (;;) pause(); }\n' | cc -x c -o "$TMP/pause" -
(exec -a launchd_sim "$TMP/pause" "$SIMS/$BOOTED/data/var/run/launchd_bootstrap.plist") &
PIDS+=($!)

SIM_IDLE_MIN=x "$ROOT/scripts/sim.sh" reap >/dev/null 2>&1 && fail "a non-numeric SIM_IDLE_MIN must refuse, not reap every simulator"

"$ROOT/scripts/disk-cleanup.sh" --dry-run >"$STATE/dry.out"
[[ -d "$TMPDIR/TestOld123" && -f "$TMPDIR/instrumentsOld.ktrace" ]] || fail "--dry-run removed files"
grep -qE "simctl (shutdown|delete $STALE)" "$STATE/xcrun.log" && fail "--dry-run ran simctl shutdown or delete"

cp "$TMP/pause" "$TMP/bin/xctrace"
xctrace &
XP=$!
PIDS+=($XP)
"$ROOT/scripts/disk-cleanup.sh" >"$STATE/run1.out"
[[ -f "$TMPDIR/instrumentsOld.ktrace" ]] || fail "a ktrace file was removed while xctrace runs"
kill "$XP"
wait "$XP" 2>/dev/null || true

"$ROOT/scripts/disk-cleanup.sh" >"$STATE/run2.out"
[[ -e "$TMPDIR/TestOld123" ]] && fail "an old Test* dir stayed"
[[ -d "$TMPDIR/TestNew456" ]] || fail "a new Test* dir was removed"
[[ -d "$TMPDIR/TestHeld789" ]] || fail "a Test* dir that a process works in was removed"
[[ -e "$TMPDIR/instrumentsOld.ktrace" ]] && fail "an old ktrace file stayed with no xctrace running"
grep -q "simctl delete $STALE" "$STATE/xcrun.log" || fail "a stale shut-down cm-* simulator was not deleted"
grep -q "simctl delete $BOOTED" "$STATE/xcrun.log" && fail "a booted cm-* simulator was deleted"
grep -q "simctl shutdown $APP" "$STATE/xcrun.log" && fail "reap shut down a simulator with a running app"
grep -q "simctl shutdown $BOOTED" "$STATE/xcrun.log" || fail "reap did not shut down an idle booted simulator"
echo "disk-cleanup-test: ok"
