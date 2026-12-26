#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BUILDS="$ROOT/client/store-builds.json"
SOURCE="$ROOT/client/StoreContract"
OUT="${STORE_CONTRACT_DIR:-$HOME/Library/Caches/clubmate/store-contract}"
LOCK="$OUT/.flock"
ONLY="${1:-}"

fail() {
  echo "error: $*" >&2
  exit 1
}

lock() {
  mkdir -p "$OUT"
  exec 9>"$LOCK"
  perl -MFcntl=:flock -e 'open(my $f, ">&=", 9) or die "store-contract lock: $!\n"; flock($f, LOCK_EX) or die "store-contract lock: $!\n"'
}

command -v jq >/dev/null || fail "jq not found: brew install jq"
[[ -f "$BUILDS" ]] || fail "client/store-builds.json not found"
[[ -d "$SOURCE/Fixtures" ]] || fail "client/StoreContract/Fixtures not found; run: go test ./plugins/remote ./plugins/agents ./plugins/backlog ./plugins/voice ./internal/rpc ./internal/sdui -run 'Companion|StoreContract|OldClient|FallBack|FallsBack|AgentTimesReach|OfferEntry|OldQuiz|PhoneWord|SecretAskShows|PluginAsk' -update"

builds="$(jq -r '.[].build' "$BUILDS")"
[[ -n "$ONLY" ]] && ! grep -qx "$ONLY" <<<"$builds" && fail "build $ONLY is not in client/store-builds.json"

lock
rm -rf "$ROOT/build/store-contract"
for old in "$OUT"/*/; do
  [[ -d "$old" ]] || continue
  grep -qx "$(basename "$old")" <<<"$builds" || rm -rf "$old"
done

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
    packages=(client/ClubmateProtocol client/CompanionKit)
    git -C "$ROOT" cat-file -e "$commit:client/ClubmateClient" 2>/dev/null && packages+=(client/ClubmateClient)
    git -C "$ROOT" archive -o "$dir/client.tar" "$commit" "${packages[@]}"
    tar -x -f "$dir/client.tar" -C "$dir"
    rm "$dir/client.tar"
    echo "$commit" >"$dir/.commit"
  fi

  defines=""
  [[ -f "$dir/client/CompanionKit/Sources/CompanionKit/SessionPlaces.swift" ]] && defines='.define("SESSION_PLACES")'

  cat >"$dir/Package.swift" <<SWIFT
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
            resources: [.copy("Fixtures")],
            swiftSettings: [$defines]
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
  (cd "$dir" && swift test 9>&-)
done
