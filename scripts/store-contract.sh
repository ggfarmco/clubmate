#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BUILDS="$ROOT/client/store-builds.json"
SOURCE="$ROOT/client/StoreContract"
OUT="$ROOT/build/store-contract"
ONLY="${1:-}"

fail() {
  echo "error: $*" >&2
  exit 1
}

command -v jq >/dev/null || fail "jq not found: brew install jq"
[[ -f "$BUILDS" ]] || fail "client/store-builds.json not found"
[[ -d "$SOURCE/Fixtures" ]] || fail "client/StoreContract/Fixtures not found; run: go test ./plugins/remote ./plugins/agents ./plugins/backlog ./plugins/voice ./internal/rpc -run 'Companion|StoreContract' -update"

builds="$(jq -r '.[].build' "$BUILDS")"
[[ -n "$ONLY" ]] && ! grep -qx "$ONLY" <<<"$builds" && fail "build $ONLY is not in client/store-builds.json"

for build in $builds; do
  [[ -n "$ONLY" && "$build" != "$ONLY" ]] && continue
  entry="$(jq -c --argjson b "$build" '.[] | select(.build == $b)' "$BUILDS")"
  commit="$(jq -r '.commit' <<<"$entry")"
  version="$(jq -r '.version' <<<"$entry")"
  git -C "$ROOT" cat-file -e "$commit^{commit}" 2>/dev/null ||
    fail "commit $commit of store build $build ($version) is not in this clone; a shallow clone lacks it: git fetch --unshallow (CI: fetch-depth: 0)"

  dir="$OUT/$build"
  mkdir -p "$dir"
  if [[ "$(cat "$dir/.commit" 2>/dev/null || true)" != "$commit" ]]; then
    rm -rf "$dir/client" "$dir/.commit"
    git -C "$ROOT" archive "$commit" client/ClubmateProtocol client/CompanionKit | tar -x -C "$dir"
    echo "$commit" >"$dir/.commit"
  fi

  cat >"$dir/Package.swift" <<'SWIFT'
// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "StoreContract",
    platforms: [.macOS("26.0")],
    dependencies: [
        .package(path: "client/CompanionKit"),
        .package(path: "client/ClubmateProtocol"),
    ],
    targets: [
        .testTarget(
            name: "StoreContractTests",
            dependencies: [
                .product(name: "CompanionKit", package: "CompanionKit"),
                .product(name: "ClubmateProtocol", package: "ClubmateProtocol"),
            ],
            resources: [.copy("Fixtures")]
        )
    ]
)
SWIFT

  target="$dir/Tests/StoreContractTests"
  rm -rf "$dir/Tests"
  mkdir -p "$target"
  cp "$SOURCE"/Tests/StoreContractTests/*.swift "$target"/
  cp -R "$SOURCE/Fixtures" "$target/Fixtures"
  jq '{version, build, gaps}' <<<"$entry" >"$target/Fixtures/build.json"

  echo "== store build $build ($version, ${commit:0:9})"
  (cd "$dir" && swift test)
done
