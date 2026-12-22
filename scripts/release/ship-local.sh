#!/usr/bin/env bash
set -uo pipefail

usage() {
  echo "usage: $0 [--dry-run] <workspace> [<sha>]" >&2
  exit 2
}

DRY=""
if [[ "${1:-}" == --dry-run ]]; then
  DRY=1
  shift
fi
[[ $# -ge 1 && $# -le 2 && "$1" != -* ]] || usage

WS="$1"
VERSION="?"
PUBLIC_KEY="8Ylv6sCbmORTes0d2cO1K83ZhfD7Uc0xnVFSM+TfS3I="
KEY_ACCOUNT="${SHIP_SPARKLE_ACCOUNT:-clubmate}"
PROFILE="${SHIP_NOTARY_PROFILE:-clubmate-release}"
CACHE="${SHIP_CACHE:-$HOME/Library/Caches/clubmate/release}"
LOGS_ROOT="${SHIP_LOGS:-$HOME/Library/Logs/clubmate-release}"
POLL="${SHIP_POLL_SECONDS:-2}"
export PATH="${SHIP_PATH:+$SHIP_PATH:}/opt/homebrew/bin:$PATH"

if [[ -z "${SHIP_AWAKE:-}" ]]; then
  export SHIP_AWAKE=1
  exec caffeinate -is "$0" ${DRY:+--dry-run} "$@"
fi

cd "$(dirname "$0")/../.." || exit 1
ROOT="$PWD"
source scripts/release/common.sh
while IFS= read -r name; do
  unset "$name"
done < <(env | sed -n 's/^\(CLUBMATE_[A-Za-z0-9_]*\)=.*/\1/p')
unset GH_TOKEN GITHUB_TOKEN

NAMES=()
PIDS=()
WORK=""

stop_jobs() {
  local pid
  for pid in ${PIDS[@]+"${PIDS[@]}"}; do
    [[ -n "$pid" ]] && kill -TERM -- "-$pid" 2>/dev/null
  done
  wait 2>/dev/null
}

cleanup() {
  stop_jobs
  [[ -n "$WORK" ]] || return 0
  local try
  for try in 1 2 3 4 5; do
    rm -rf "${WORK:?}" 2>/dev/null && return
    sleep "$try"
  done
  echo "could not delete $WORK"
}
trap cleanup EXIT

stuck() {
  echo "STUCK: $*"
  notify stuck "$*"
  exit 1
}

killed() {
  trap - TERM HUP INT
  stuck "ship-local.sh got SIG$1${TAGGED:+ after pushing v$VERSION; check the release and the tag by hand}"
}
trap 'killed TERM' TERM
trap 'killed HUP' HUP
trap 'killed INT' INT

git fetch -q --tags origin || stuck "fetching from origin failed"
SHA="$(git rev-parse -q --verify "${2:-origin/main}^{commit}")" || stuck "no commit ${2:-origin/main}"
git merge-base --is-ancestor "$SHA" origin/main || [[ -n "$DRY" ]] || stuck "$SHA is not on origin/main; push main first"
TAGS="$(git tag -l 'v*' --points-at "$SHA")"
if [[ -n "$TAGS" && -z "$DRY" ]]; then
  echo "$SHA is already tagged $TAGS: nothing new to release"
  exit 0
fi
VERSION="$(next_version)" || stuck "no version for the release"
[[ -n "$DRY" ]] && VERSION="$VERSION-dry"
BUILD="$(git rev-list --count "$SHA")"
IDENTITY="$(security find-identity -v -p codesigning | awk '/"Developer ID Application/ {print $2; exit}')"
[[ -n "$IDENTITY" ]] || stuck "no Developer ID Application certificate in the Keychain"
git push -q --dry-run origin "$SHA:refs/tags/v$VERSION" || stuck "no right to push the tag v$VERSION to $(git remote get-url origin); nothing built"
(use_ship_account && [[ "$("$GH" api "repos/$REPO" -q .permissions.push)" == true ]]) || stuck "the GitHub account $ACCOUNT of gh has no right to publish in $REPO; nothing built"

echo "=== $(date) ship-local v$VERSION on $SHA${DRY:+ (dry run)}"
START=$SECONDS
pause_slots "release v$VERSION" || echo "agents' tests do not wait for this release: the app cannot pause them"
LOGS="$LOGS_ROOT/$VERSION"
mkdir -p "$CACHE" "$LOGS" || stuck "cannot create $CACHE and $LOGS"
WORK="$(mktemp -d "$CACHE/build.XXXXXX")" || stuck "cannot create a build directory in $CACHE"
SRC="$WORK/clubmate"
git clone -q --shared --no-checkout "$ROOT" "$SRC" &&
  git -C "$SRC" remote set-url origin "$(git remote get-url origin)" &&
  git -C "$SRC" config user.name "$(git config user.name || echo "$GIT_AUTHOR_NAME")" &&
  git -C "$SRC" config user.email "$(git config user.email || echo "$GIT_AUTHOR_EMAIL")" &&
  git -C "$SRC" checkout -q --detach "$SHA" || stuck "checking out $SHA into $SRC failed"
[[ -f "$SRC/scripts/release/ship-local.sh" ]] || stuck "$SHA is older than ship-local.sh; ship it with ship.sh"
cd "$SRC" || exit 1
export GH_REPO="$REPO"
DMG="dist/Clubmate-$VERSION.dmg"

job_go() {
  scripts/ci/go-test.sh "$(go list ./... | grep -v /dist/ | xargs)"
}

job_swift() {
  local package
  for package in ClubmateProtocol ClubmateShared ClubmateKit ClubmateDocument; do
    scripts/ci/swift-test.sh "client/$package" || return 1
  done
}

job_checks() {
  (cd third_party/jsonrpc2 && go test ./...) &&
    make lint-tests lint-copies lint-colours store-contract &&
    scripts/check-private.sh &&
    scripts/check-private-test.sh &&
    scripts/release/ship-test.sh &&
    scripts/release/ship-local-test.sh &&
    scripts/release/deltas-test.sh &&
    scripts/ghosttykit-test.sh &&
    scripts/disk-cleanup-test.sh &&
    scripts/release/check-workflows.sh &&
    scripts/hooks/pretooluse-test.sh
}

lap() {
  echo "lap: $1 done at $((SECONDS - START)) s"
}

job_app() {
  local nvim deltas key
  SPARKLE_PUBLIC_KEY="$PUBLIC_KEY" scripts/release/build.sh "$VERSION" || return 1
  lap build
  make nvim-test &
  nvim=$!
  source scripts/release/sparkle.sh
  key="$("$(sparkle_bin)/generate_keys" --account "$KEY_ACCOUNT" -p)"
  if [[ "$key" != "$PUBLIC_KEY" ]]; then
    echo "error: the Sparkle key '$KEY_ACCOUNT' in the Keychain is not the key of the released apps"
    return 1
  fi
  scripts/release/sign.sh dist/Clubmate.app "$IDENTITY" &&
    scripts/release/dmg.sh dist/Clubmate.app "$VERSION" "$IDENTITY" || return 1
  lap dmg
  cp -c "$DMG" "$WORK/unstapled.dmg" || return 1
  { scripts/release/deltas.sh "$WORK/unstapled.dmg" "$VERSION" && lap deltas; } &
  deltas=$!
  NOTARY_PROFILE="$PROFILE" scripts/release/notarize.sh "$DMG" && xcrun stapler validate "$DMG" || return 1
  lap notarize
  wait "$deltas" || return 1
  wait "$nvim"
}

job_notes() {
  scripts/release/user-notes.sh "$SHA" >"$WORK/notes.md" || : >"$WORK/notes.md"
}

start() {
  set -m
  "job_$1" >"$LOGS/$1.log" 2>&1 </dev/null &
  NAMES+=("$1")
  PIDS+=("$!")
  set +m
  [[ "$1" == app ]] || renice -n 5 -g "$!" >/dev/null 2>&1
}

for name in app go swift checks notes; do
  start "$name"
done
left=${#PIDS[@]}
while ((left > 0)); do
  for i in "${!PIDS[@]}"; do
    pid="${PIDS[$i]}"
    [[ -n "$pid" ]] || continue
    kill -0 "$pid" 2>/dev/null && continue
    wait "$pid"
    status=$?
    PIDS[i]=""
    left=$((left - 1))
    echo "${NAMES[$i]}: exit $status after $((SECONDS - START)) s"
    if ((status != 0)); then
      tail -30 "$LOGS/${NAMES[$i]}.log"
      stuck "${NAMES[$i]} failed, nothing published; log: $LOGS/${NAMES[$i]}.log"
    fi
  done
  ((left == 0)) || sleep "$POLL"
done

if [[ -s "$WORK/notes.md" ]]; then
  git tag -a --cleanup=verbatim -F "$WORK/notes.md" "v$VERSION" "$SHA" || stuck "tagging failed"
else
  echo "no user release notes; the release lists the commits"
  git tag "v$VERSION" "$SHA" || stuck "tagging failed"
fi
SPARKLE_KEY_ACCOUNT="$KEY_ACCOUNT" scripts/release/appcast.sh "$DMG" "$VERSION" "$BUILD" dist/deltas.tsv || stuck "writing the appcast failed, nothing published"
scripts/release/notes.sh "v$VERSION" >"$WORK/release.md" || stuck "reading the release notes failed, nothing published"

if [[ -n "$DRY" ]]; then
  echo "dry run ok in $((SECONDS - START)) s: v$VERSION built, tested, signed and notarized, nothing published"
  exit 0
fi

ASSETS=("$DMG" dist/appcast.xml)
while IFS=$'\t' read -r name _; do
  ASSETS+=("dist/$name")
done <dist/deltas.tsv
use_ship_account
git -C "$ROOT" fetch -q --no-tags "$SRC" "refs/tags/v$VERSION:refs/tags/v$VERSION" || stuck "copying the tag v$VERSION to $ROOT failed, nothing published"
if ! git -C "$ROOT" push -q origin "refs/tags/v$VERSION"; then
  git -C "$ROOT" tag -d "v$VERSION" >/dev/null
  stuck "pushing the tag v$VERSION failed, nothing published; if origin has it, another release took the version"
fi
TAGGED=1
if ! "$GH" release create "v$VERSION" "${ASSETS[@]}" -R "$REPO" --title "Clubmate $VERSION" --notes-file "$WORK/release.md" --verify-tag; then
  "$GH" release view "v$VERSION" -R "$REPO" >/dev/null 2>&1 && stuck "gh release create failed, but v$VERSION exists on GitHub; check its files by hand"
  git -C "$ROOT" push -q origin ":refs/tags/v$VERSION" && git -C "$ROOT" tag -d "v$VERSION" >/dev/null || stuck "publishing v$VERSION failed and so did deleting its tag; delete it by hand"
  stuck "publishing v$VERSION failed; tag deleted"
fi
echo "published v$VERSION in $((SECONDS - START)) s"
notify "done" "v$VERSION published from this Mac"
