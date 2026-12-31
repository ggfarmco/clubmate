#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 <Resources-dir>" >&2
  exit 2
fi

RES="$1"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE="$ROOT/build/vendor"
mkdir -p "$CACHE"
[[ -f "$ROOT/build/go.mod" ]] || echo "module clubmate.build" > "$ROOT/build/go.mod"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

verify() {
  [[ "$(shasum -a 256 "$1" | awk '{print $1}')" == "$2" ]]
}

fetch() {
  local name="$1" version="$2" sha="$3" url="$4"
  local archive="$CACHE/$name-$version.tar.gz"
  if [[ -f "$archive" ]] && ! verify "$archive" "$sha"; then
    echo "error: $name $version checksum mismatch (delete ${archive#"$ROOT/"})" >&2
    exit 1
  fi
  if [[ ! -f "$archive" ]]; then
    /usr/bin/curl -fsSL --retry 3 -o "$archive.part" "$url"
    if ! verify "$archive.part" "$sha"; then
      rm -f "$archive.part"
      echo "error: $name $version checksum mismatch" >&2
      exit 1
    fi
    mv "$archive.part" "$archive"
  fi
  mkdir -p "$TMP/$name"
  tar -xzf "$archive" -C "$TMP/$name"
}

while read -r name version sha url; do
  [[ -z "$name" || "$name" == \#* ]] && continue
  fetch "$name" "$version" "$sha" "$url"
done < "$ROOT/scripts/tools.lock"

RG="$(find "$TMP/ripgrep" -type f -name rg | head -n 1)"
if [[ -z "$RG" ]]; then
  echo "error: rg not found in the ripgrep archive" >&2
  exit 1
fi

rm -rf "$RES/tools" "$RES/nvim" "$RES/nvim-distro"
mkdir -p "$RES/tools" "$RES/nvim"
cp "$RG" "$RES/tools/rg"

FORK="$(find "$TMP/diffview.nvim" -mindepth 1 -maxdepth 1 -type d | head -n 1)"
if [[ ! -f "$FORK/lua/diffview/clubmate.lua" ]]; then
  echo "error: lua/diffview/clubmate.lua not found in the diffview.nvim archive" >&2
  exit 1
fi
mkdir -p "$RES/nvim/diffview.nvim"
rm -rf "$FORK/lua/diffview/tests"
cp -R "$FORK/lua" "$FORK/plugin" "$FORK/doc" "$FORK/LICENSE" "$RES/nvim/diffview.nvim/"
cp "$ROOT"/nvim/*.lua "$RES/nvim/"
