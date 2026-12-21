#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

GHOSTTY_REPO="https://github.com/ghostty-org/ghostty"
GHOSTTY_REV="83fb95624b0439ee660c2679b43b38c8b63769cd"
GHOSTTY_PREBUILT_SHA256="d5ecd9323657e767fdcf7b70944f323ee95522f21f4191dab922356c77e095c0"
PREBUILT_URL="${GHOSTTYKIT_URL:-https://github.com/ggfarmco/clubmate/releases/download/ghosttykit}"
ZIG_FORMULA="zig"
ZIG_VERSION="0.17."
SRC_DIR="build/ghostty-src"
XCFRAMEWORK_DIR="client/GhosttyKit.xcframework"
RESOURCES_DIR="client/Clubmate/Resources"
STAMP_FILE=".ghostty-build-stamp"
STAMP="$GHOSTTY_REV $GHOSTTY_PREBUILT_SHA256"
OWN_THEMES_DIR="client/ghostty-themes"

stage_own_themes() {
  cp "$OWN_THEMES_DIR"/* "$RESOURCES_DIR/ghostty/themes/"
}

prebuilt() {
  [[ -n "$GHOSTTY_PREBUILT_SHA256" ]] || return 1
  local name="GhosttyKit-${GHOSTTY_REV:0:12}-${GHOSTTY_PREBUILT_SHA256:0:12}.tar.gz" tmp
  mkdir -p build
  tmp="$(mktemp -d build/ghosttykit.XXXXXX)"
  echo "downloading $name..."
  if ! curl -fsSL --retry "${GHOSTTYKIT_RETRIES:-5}" --retry-all-errors --retry-delay 5 -o "$tmp/$name" "$PREBUILT_URL/$name"; then
    rm -rf "$tmp"
    echo "prebuilt GhosttyKit $name not downloaded from $PREBUILT_URL" >&2
    return 1
  fi
  if ! echo "$GHOSTTY_PREBUILT_SHA256  $tmp/$name" | shasum -a 256 -c - >/dev/null; then
    rm -rf "$tmp"
    echo "error: $name does not match the sha256 in scripts/build-ghostty.sh; not used (GHOSTTYKIT_SOURCE=1 builds from source)" >&2
    exit 1
  fi
  if ! { mkdir "$tmp/tree" && tar -xzf "$tmp/$name" -C "$tmp/tree" &&
    rm -rf "$XCFRAMEWORK_DIR" "$RESOURCES_DIR/ghostty" "$RESOURCES_DIR/terminfo" &&
    mkdir -p "$RESOURCES_DIR" &&
    mv "$tmp/tree/$XCFRAMEWORK_DIR" "$XCFRAMEWORK_DIR" &&
    mv "$tmp/tree/$RESOURCES_DIR/ghostty" "$RESOURCES_DIR/ghostty" &&
    mv "$tmp/tree/$RESOURCES_DIR/terminfo" "$RESOURCES_DIR/terminfo"; }; then
    rm -rf "$tmp"
    echo "error: unpacking $name failed" >&2
    exit 1
  fi
  rm -rf "$tmp"
}

if [[ -z "${GHOSTTYKIT_SOURCE:-}" && -f "$STAMP_FILE" && "$(cat "$STAMP_FILE")" == "$STAMP" && -d "$XCFRAMEWORK_DIR" && -d "$RESOURCES_DIR/ghostty" && -d "$RESOURCES_DIR/terminfo" ]]; then
  stage_own_themes
  echo "GhosttyKit $GHOSTTY_REV already built"
  exit 0
fi

rm -f "$STAMP_FILE"

if [[ -z "${GHOSTTYKIT_SOURCE:-}" ]] && prebuilt; then
  stage_own_themes
  printf '%s\n' "$STAMP" > "$STAMP_FILE"
  echo "GhosttyKit $GHOSTTY_REV staged from the prebuilt archive"
  exit 0
fi

ZIG="$(brew --prefix "$ZIG_FORMULA" 2>/dev/null || true)/bin/zig"
if [[ ! -x "$ZIG" ]]; then
  echo "error: no prebuilt GhosttyKit for $GHOSTTY_REV (scripts/ghosttykit-publish.sh makes one) and $ZIG_FORMULA is not installed for a build from source (brew install $ZIG_FORMULA)" >&2
  exit 1
fi
if [[ "$("$ZIG" version)" != "$ZIG_VERSION"* ]]; then
  echo "error: ghostty $GHOSTTY_REV needs zig ${ZIG_VERSION}x, $ZIG is $("$ZIG" version)" >&2
  exit 1
fi

if ! xcrun metal --version >/dev/null 2>&1; then
  echo "error: Metal Toolchain missing (xcodebuild -downloadComponent MetalToolchain)" >&2
  exit 1
fi

if [[ "$(git -C "$SRC_DIR" rev-parse HEAD 2>/dev/null || true)" != "$GHOSTTY_REV" ]]; then
  echo "fetching ghostty $GHOSTTY_REV..."
  rm -rf "$SRC_DIR"
  mkdir -p "$SRC_DIR"
  git init -q "$SRC_DIR"
  git -C "$SRC_DIR" remote add origin "$GHOSTTY_REPO"
  git -C "$SRC_DIR" fetch -q --depth 1 origin "$GHOSTTY_REV"
  git -C "$SRC_DIR" -c advice.detachedHead=false checkout -q FETCH_HEAD
fi

echo "building GhosttyKit.xcframework with zig (a few minutes)..."
(
  cd "$SRC_DIR"
  if [[ -n "${CLUBMATE_CA_BUNDLE:-}" ]]; then
    export SSL_CERT_FILE="$CLUBMATE_CA_BUNDLE"
  fi
  "$ZIG" build -Doptimize=ReleaseFast -Demit-xcframework=true \
    -Dxcframework-target=native -Demit-macos-app=false -Dsentry=false
)

echo "staging GhosttyKit.xcframework and resources..."
rm -rf "$XCFRAMEWORK_DIR" "$RESOURCES_DIR/ghostty" "$RESOURCES_DIR/terminfo"
cp -R "$SRC_DIR/macos/GhosttyKit.xcframework" "$XCFRAMEWORK_DIR"
mkdir -p "$RESOURCES_DIR/ghostty"
cp -R "$SRC_DIR/zig-out/share/ghostty/shell-integration" "$RESOURCES_DIR/ghostty/"
cp -R "$SRC_DIR/zig-out/share/ghostty/themes" "$RESOURCES_DIR/ghostty/"
stage_own_themes
cp -R "$SRC_DIR/zig-out/share/terminfo" "$RESOURCES_DIR/terminfo"
printf '%s\n' "$STAMP" > "$STAMP_FILE"
echo "GhosttyKit $GHOSTTY_REV staged"
