#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$ROOT/build"
TMP="$(mktemp -d "$ROOT/build/ghosttykit-test.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

REV="$(sed -n 's/^GHOSTTY_REV="\(.*\)"$/\1/p' "$ROOT/scripts/build-ghostty.sh")"
SRC="$TMP/src"
mkdir -p "$SRC/client/GhosttyKit.xcframework" "$SRC/client/Clubmate/Resources/ghostty/themes" "$SRC/client/Clubmate/Resources/terminfo" "$TMP/assets" "$TMP/bin"
echo plist >"$SRC/client/GhosttyKit.xcframework/Info.plist"
echo upstream >"$SRC/client/Clubmate/Resources/ghostty/themes/Upstream"
echo terminfo >"$SRC/client/Clubmate/Resources/terminfo/x"
tar -czf "$TMP/a.tar.gz" -C "$SRC" client
SHA="$(shasum -a 256 "$TMP/a.tar.gz" | cut -d' ' -f1)"
ASSET="$TMP/assets/GhosttyKit-${REV:0:12}-${SHA:0:12}.tar.gz"
printf '#!/bin/sh\nexit 1\n' >"$TMP/bin/brew"
chmod +x "$TMP/bin/brew"

repo() {
  REPO="$TMP/$1"
  mkdir -p "$REPO/scripts" "$REPO/client/ghostty-themes"
  sed "s/^GHOSTTY_PREBUILT_SHA256=.*/GHOSTTY_PREBUILT_SHA256=\"$SHA\"/" "$ROOT/scripts/build-ghostty.sh" >"$REPO/scripts/build-ghostty.sh"
  chmod +x "$REPO/scripts/build-ghostty.sh"
  echo own >"$REPO/client/ghostty-themes/Own"
}

build() {
  PATH="$TMP/bin:$PATH" GHOSTTYKIT_URL="file://$TMP/assets" GHOSTTYKIT_RETRIES=0 "$REPO/scripts/build-ghostty.sh" >"$TMP/out" 2>&1
}

repo staged
cp "$TMP/a.tar.gz" "$ASSET"
build || fail "a matching archive was not staged: $(cat "$TMP/out")"
[[ "$(cat "$REPO/.ghostty-build-stamp")" == "$REV $SHA" ]] || fail "no stamp for $REV $SHA"
for f in client/GhosttyKit.xcframework/Info.plist client/Clubmate/Resources/ghostty/themes/Upstream client/Clubmate/Resources/ghostty/themes/Own client/Clubmate/Resources/terminfo/x; do
  [[ -f "$REPO/$f" ]] || fail "$f not staged"
done

printf '%s\n' "$REV 0000" >"$REPO/.ghostty-build-stamp"
echo old >"$REPO/client/GhosttyKit.xcframework/Info.plist"
build || fail "the archive of another sha256 was not staged: $(cat "$TMP/out")"
[[ "$(cat "$REPO/client/GhosttyKit.xcframework/Info.plist")" == plist ]] || fail "the library of another archive of $REV was kept"

repo changed
echo more >>"$ASSET"
build && fail "an archive that does not match the sha256 was accepted"
grep -q 'does not match the sha256' "$TMP/out" || fail "no sha256 error: $(cat "$TMP/out")"
[[ ! -e "$REPO/.ghostty-build-stamp" && ! -e "$REPO/client/GhosttyKit.xcframework" ]] || fail "an archive that does not match was staged"

repo missing
rm "$ASSET"
build && fail "a missing archive did not fail without zig"
grep -q 'no prebuilt GhosttyKit' "$TMP/out" || fail "no missing-archive error: $(cat "$TMP/out")"

echo "ghosttykit ok"
