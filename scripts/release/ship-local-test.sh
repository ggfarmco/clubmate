#!/usr/bin/env bash
set -euo pipefail

source "$(dirname "$0")/ship-fixture.sh"

local_setup() {
  ship_setup "$1" "[]" "$2"
  cp "$ROOT/scripts/release/ship-local.sh" "$WORK/scripts/release/"
  mkdir -p "$WORK/scripts/ci" "$WORK/scripts/hooks" "$WORK/third_party/jsonrpc2" "$STATE/bin"
  echo "module stub" >"$WORK/third_party/jsonrpc2/go.mod"
  local name
  for name in ci/swift-test check-private check-private-test release/ship-test release/ship-local-test release/deltas-test ghosttykit-test disk-cleanup-test release/check-workflows hooks/pretooluse-test release/sign; do
    printf '#!/bin/bash\n' >"$WORK/scripts/$name.sh"
  done
  printf '#!/bin/bash\n[[ ! -e "$STATE/tests-fail" ]] || { echo "--- FAIL: TestBroken"; exit 1; }\n[[ -z "${GH_TOKEN:-}" ]] || { echo "tests got the publish token"; exit 1; }\n' >"$WORK/scripts/ci/go-test.sh"
  printf '#!/bin/bash\nmkdir -p dist; echo "$1" >dist/built; echo "$2" >"$STATE/build"\n' >"$WORK/scripts/release/build.sh"
  printf '#!/bin/bash\ncp dist/built "dist/Clubmate-$2.dmg"\n' >"$WORK/scripts/release/dmg.sh"
  printf '#!/bin/bash\n[[ -e "$STATE/no-ticket" ]] || touch "$1.ticket"\n' >"$WORK/scripts/release/notarize.sh"
  printf '#!/bin/bash\nprintf "a.delta\\t1\\t2\\t\\n" >dist/deltas.tsv\n' >"$WORK/scripts/release/deltas.sh"
  printf '#!/bin/bash\necho "$SPARKLE_KEY_ACCOUNT" >dist/appcast.xml\n' >"$WORK/scripts/release/appcast.sh"
  printf 'sparkle_bin() { echo "%s/bin"; }\n' "$STATE" >"$WORK/scripts/release/sparkle.sh"
  printf 'lint-tests lint-copies lint-colours nvim-test:\n\t@true\n' >"$WORK/Makefile"
  printf '#!/bin/bash\necho "  1) ABC \\"Developer ID Application: test\\""\n' >"$STATE/bin/security"
  printf '#!/bin/bash\n[[ -e "$3.ticket" ]]\n' >"$STATE/bin/xcrun"
  printf '#!/bin/bash\nexit 0\n' >"$STATE/bin/go"
  sed -n 's/^PUBLIC_KEY="\(.*\)"$/#!\/bin\/bash\necho "\1"/p' "$ROOT/scripts/release/ship-local.sh" >"$STATE/bin/generate_keys"
  chmod +x "$WORK"/scripts/*.sh "$WORK"/scripts/*/*.sh "$STATE"/bin/*
  git -C "$WORK" add .
  git -C "$WORK" commit -q -m local
  git -C "$WORK" tag v9.9.8 "$GREEN"
  git -C "$WORK" push -q origin main v9.9.8
  SHA="$(git -C "$WORK" rev-parse HEAD)"
  printf '#!/bin/sh\n[ "$ACCOUNT" = owner ] || { echo "permission denied" >&2; exit 1; }\n' >"$ORIGIN/hooks/pre-receive"
  chmod +x "$ORIGIN/hooks/pre-receive"
  printf '[remote "origin"]\n\treceivepack = env ACCOUNT=owner git-receive-pack\n' >"$STATE/account"
  printf '[includeIf "gitdir:%s/"]\n\tpath = %s\n' "$WORK" "$STATE/account" >"$STATE/gitconfig"
}

local_run() {
  local status=0
  GIT_CONFIG_GLOBAL="$STATE/gitconfig" PATH="$STATE/bin:$PATH" SHIP_AWAKE=1 SHIP_PATH="$STATE/bin" SHIP_GH="$TMP/gh" SHIP_CLUBMATE="$STATE/clubmate" SHIP_CLAUDE="$STATE/claude" SHIP_POLL_SECONDS=0.1 SHIP_CACHE="$STATE/cache" SHIP_LOGS="$STATE/logs" \
    "$WORK/scripts/release/ship-local.sh" "$@" ws_test ${BETA_SHA:+"$BETA_SHA"} >"$STATE/out" 2>&1 || status=$?
  compgen -G "$STATE/cache/build.*" >/dev/null && fail "ship-local.sh left its build directory"
  return "$status"
}

local_setup local-ok "printf '### New\\n- Voice.\\n'"
local_run --dry-run || fail "the dry run exited $?"
tag_sha >/dev/null && fail "the dry run pushed the tag v$VERSION"
grep -qs "^release create" "$STATE/gh.log" && fail "the dry run published v$VERSION"
grep -q "slot-pause .*\"label\":\"release v$VERSION-dry\",\"pid\":[0-9]" "$STATE/notify.log" || fail "the release did not make the agents' tests wait"
touch "$STATE/old-app"
local_run || fail "ship-local.sh exited $?"
[[ "$(tag_sha)" == "$SHA" ]] || fail "ship-local.sh did not tag $SHA"
grep -q "^release create v$VERSION dist/Clubmate-$VERSION.dmg dist/appcast.xml dist/a.delta " "$STATE/gh.log" || fail "ship-local.sh did not publish the dmg, the appcast and the delta"
grep -q "^workflow run" "$STATE/gh.log" && fail "ship-local.sh started a GitHub workflow"
grep -q -- "--kind done .*v$VERSION published" "$STATE/notify.log" || fail "no done notification from ship-local.sh"
echo "ok: ship-local.sh publishes the tip of origin/main without GitHub's runners, a dry run publishes nothing, and an app that cannot pause the agents' tests does not stop it"

git -C "$WORK" checkout -q -b feature
cp "$ROOT/scripts/release/beta-notes.md" "$WORK/scripts/release/"
git -C "$WORK" add .
git -C "$WORK" commit -q -m beta
BETA="$(git -C "$WORK" rev-parse HEAD)"
MAIN="$(git -C "$WORK" rev-list --count main)"
BETA_SHA="$BETA" local_run --beta || fail "the beta exited $?"
[[ "$(cat "$STATE/build")" == "$MAIN.1" ]] || fail "the beta has the build $(cat "$STATE/build"), not $MAIN.1"
[[ "$(git --git-dir "$ORIGIN" rev-parse "refs/tags/beta-9.9.10-1^{commit}")" == "$BETA" ]] || fail "the beta did not tag its commit"
grep -q "^release create beta-9.9.10-1 dist/Clubmate-9.9.10-beta.1.dmg --prerelease --latest=false " "$STATE/gh.log" || fail "the beta is not a pre-release with only its dmg"
git -C "$WORK" checkout -q main
git -C "$WORK" merge -q --squash feature >/dev/null
git -C "$WORK" commit -q -m landed
GIT_CONFIG_GLOBAL="$STATE/gitconfig" git -C "$WORK" push -q origin main
VERSION=9.9.10 local_run || fail "the release after a beta exited $?"
grep -q "^release create v9.9.10 dist/Clubmate-9.9.10.dmg dist/appcast.xml " "$STATE/gh.log" || fail "the release after a beta did not take the next version"
grep -q "v9.9.10 (build $((MAIN + 1)))" "$STATE/out" || fail "the build of the release is not higher than the beta's $MAIN.1"
echo "ok: a beta is a pre-release of a commit that is not on main, without an appcast, and the next release takes the next version and a higher build"

refused() {
  local case="$1"
  local_setup "local-${case%%:*}" "exit 1"
  touch "$STATE/${case%%:*}"
  local_run && fail "ship-local.sh succeeded with ${case%%:*}"
  tag_sha >/dev/null && fail "ship-local.sh left the tag v$VERSION on origin (${case%%:*})"
  git -C "$WORK" rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null && fail "ship-local.sh left the local tag v$VERSION (${case%%:*})"
  grep -q -- "--kind stuck .*${case#*:}" "$STATE/notify.log" || fail "no stuck notification (${case%%:*})"
}

PIDS=()
for case in "no-rights:no right to publish" "tests-fail:go failed" "no-ticket:app failed" "create-fails:publishing v$VERSION failed; tag deleted"; do
  (trap - EXIT; refused "$case") &
  PIDS+=("$!")
done
for pid in "${PIDS[@]}"; do
  wait "$pid" || exit 1
done
grep -q slot-pause "$TMP/local-no-rights/notify.log" && fail "a refused release made the agents' tests wait"
[[ -e "$TMP/local-no-rights/logs" ]] && fail "ship-local.sh started the build although it may not publish"
echo "ok: missing rights stop it before the build; a failed test, a dmg without Apple's ticket and a failed publish leave no release and no tag"
