#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

REPO=ggfarmco/clubmate
RELEASE=ghosttykit
REV="$(sed -n 's/^GHOSTTY_REV="\(.*\)"$/\1/p' scripts/build-ghostty.sh)"
WORK="/private/tmp/ghosttykit-${REV:0:12}"
PARTS=(client/GhosttyKit.xcframework client/Clubmate/Resources/ghostty client/Clubmate/Resources/terminfo)

fail() {
  echo "error: $*" >&2
  exit 1
}

[[ -n "$REV" ]] || fail "no GHOSTTY_REV in scripts/build-ghostty.sh"
rm -rf "$WORK"
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/scripts" "$WORK/client" "$WORK/zig"
cp scripts/build-ghostty.sh "$WORK/scripts/"
cp -R client/ghostty-themes "$WORK/client/"
if [[ -d "$HOME/.cache/zig/p" ]]; then
  cp -R "$HOME/.cache/zig/p" "$WORK/zig/p"
fi
mkdir -p "$WORK/client/Clubmate/Resources"
GHOSTTYKIT_SOURCE=1 ZIG_GLOBAL_CACHE_DIR="$WORK/zig" "$WORK/scripts/build-ghostty.sh"

for theme in client/ghostty-themes/*; do
  rm -f "$WORK/client/Clubmate/Resources/ghostty/themes/$(basename "$theme")"
done
if LC_ALL=C grep -rqF "$HOME" "${PARTS[@]/#/$WORK/}"; then
  fail "the build holds paths under $HOME; not published"
fi

COPYFILE_DISABLE=1 tar --no-xattrs --no-mac-metadata -czf "$WORK/GhosttyKit.tar.gz" -C "$WORK" "${PARTS[@]}"
SHA="$(shasum -a 256 "$WORK/GhosttyKit.tar.gz" | cut -d' ' -f1)"
NAME="GhosttyKit-${REV:0:12}-${SHA:0:12}.tar.gz"
mv "$WORK/GhosttyKit.tar.gz" "$WORK/$NAME"

if ! gh release view "$RELEASE" -R "$REPO" >/dev/null 2>&1; then
  gh release create "$RELEASE" -R "$REPO" --prerelease --latest=false \
    --target "$(git rev-list --max-parents=0 HEAD | tail -1)" \
    --title "GhosttyKit prebuilt" \
    --notes "Prebuilt GhosttyKit archives for ci and release builds, one per Ghostty revision. scripts/build-ghostty.sh downloads the one it names and checks its sha256. scripts/ghosttykit-publish.sh adds one. Not an app release."
fi
gh release upload "$RELEASE" "$WORK/$NAME" -R "$REPO"
sed -i '' "s/^GHOSTTY_PREBUILT_SHA256=.*/GHOSTTY_PREBUILT_SHA256=\"$SHA\"/" scripts/build-ghostty.sh
echo "published $NAME; commit scripts/build-ghostty.sh"
