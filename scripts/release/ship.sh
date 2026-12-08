#!/usr/bin/env bash
set -uo pipefail

if [[ $# -ne 3 ]]; then
  echo "usage: $0 <version> <sha> <workspace>" >&2
  exit 2
fi

VERSION="$1"
SHA="$2"
WANT="$2"
WS="$3"
REPO=ggfarmco/clubmate
CM="${SHIP_CLUBMATE:-/Applications/Clubmate.app/Contents/Resources/bin/clubmate}"
GH="${SHIP_GH:-gh}"
POLL="${SHIP_POLL_SECONDS:-10}"
CI_START_SECONDS="${SHIP_CI_START_SECONDS:-3600}"
export PATH="/opt/homebrew/bin:$PATH"
cd "$(dirname "$0")/../.." || exit 1

notify() {
  local kind="$1"
  shift
  env -i HOME="$HOME" PATH=/usr/bin:/bin "$CM" notify --workspace "$WS" --kind "$kind" --title "Clubmate release v$VERSION" "$*"
}

stuck() {
  echo "STUCK: $*"
  notify stuck "$*"
  exit 1
}

killed() {
  trap - TERM HUP INT
  local at="before tagging"
  [[ -n "${TAGGED:-}" ]] && at="after pushing v$VERSION; check the release run and the tag by hand"
  [[ -n "${RUN:-}" ]] && at="while watching release run $RUN; check it and the v$VERSION tag by hand"
  stuck "ship.sh got SIG$1 $at"
}
trap 'rm -f "${NOTES:-}"' EXIT
trap 'killed TERM' TERM
trap 'killed HUP' HUP
trap 'killed INT' INT

newest_run() {
  local sha="$1"
  shift
  "$GH" run list -R "$REPO" "$@" --limit 50 --json databaseId,headSha -q "map(select(.headSha == \"$sha\"))[0].databaseId // empty"
}

run_of() {
  local after="$1" sha="$2" id=""
  shift 2
  for _ in $(seq 30); do
    id="$(newest_run "$sha" "$@")"
    [[ -n "$id" ]] && ((id > after)) && break
    id=""
    sleep "$POLL"
  done
  echo "$id"
}

holds() {
  git cat-file -e "$1^{commit}" 2>/dev/null && git merge-base --is-ancestor "$WANT" "$1" && [[ -z "$(git tag -l 'v*' --points-at "$1")" ]]
}

repick() {
  local green live id sha status follow=""
  git fetch -q --tags origin || stuck "ci run $CI_RUN for $SHA was replaced; fetching origin failed; no tag pushed"
  live="$("$GH" run list -R "$REPO" --workflow ci.yml --event push --branch main --limit 20 --json databaseId,headSha,status -q '.[] | select(.status != "completed") | "\(.databaseId) \(.headSha) \(.status)"')" || live=""
  while read -r id sha status; do
    [[ -n "$id" ]] && holds "$sha" || continue
    if [[ "$status" == in_progress ]]; then
      echo "ci run $CI_RUN for $SHA was replaced; shipping $sha, whose ci run $id is running and holds $WANT"
      SHA="$sha"
      CI_RUN="$id"
      return
    fi
    [[ -n "$follow" ]] || follow="$id $sha"
  done <<<"$live"
  if [[ -n "$follow" ]]; then
    read -r id sha <<<"$follow"
    echo "ci run $CI_RUN for $SHA was replaced; waiting for ci run $id of $sha, which holds $WANT"
    SHA="$sha"
    CI_RUN="$id"
    return
  fi
  green="$(scripts/release/green-sha.sh origin/main)" || stuck "ci run $CI_RUN for $SHA was replaced and origin/main has no green commit; no tag pushed"
  holds "$green" || stuck "ci run $CI_RUN for $SHA was replaced and no ci run on main holds $WANT; no tag pushed"
  echo "ci run $CI_RUN for $SHA was replaced; shipping the newest green commit $green"
  SHA="$green"
  CI_RUN="$(newest_run "$SHA" --workflow ci.yml --event push --status success)"
  [[ -n "$CI_RUN" ]] || stuck "no green ci run for $SHA; no tag pushed"
  echo "ci run $CI_RUN"
  scripts/release/flaky-backlog.sh "$SHA" "$WS" || echo "ship.sh: filing flaky tests of $SHA failed" >&2
}

wait_ci_start() {
  local start=$SECONDS state status conclusion reruns=0
  while :; do
    state="$("$GH" run view "$CI_RUN" -R "$REPO" --json status,conclusion -q '"\(.status) \(.conclusion)"')" || stuck "reading ci run $CI_RUN failed; no tag pushed"
    read -r status conclusion <<<"$state"
    case "$status $conclusion" in
      "in_progress "* | "completed success") return 0 ;;
      "completed cancelled") repick ;;
      completed*)
        ((reruns < ${SHIP_RERUNS:-2})) && SHIP_GH="$GH" scripts/release/unacquired.sh "$CI_RUN" || stuck "ci run $CI_RUN for $SHA ended ${conclusion:-unknown}; no tag pushed"
        reruns=$((reruns + 1))
        echo "ci run $CI_RUN for $SHA: no runner took a job; rerunning it ($reruns of ${SHIP_RERUNS:-2})"
        "$GH" run rerun "$CI_RUN" -R "$REPO" --failed || echo "rerun of ci run $CI_RUN refused; another rerun may have started it"
        start=$SECONDS
        sleep "$POLL"
        ;;
      *)
        ((SECONDS - start >= CI_START_SECONDS)) && stuck "ci run $CI_RUN for $SHA still $status after ${CI_START_SECONDS}s; no tag pushed"
        sleep "$POLL"
        ;;
    esac
  done
}

echo "=== $(date) ship v$VERSION on $SHA"
CI_RUN="$(run_of 0 "$SHA" --workflow ci.yml --event push)"
[[ -n "$CI_RUN" ]] || stuck "no ci run for $SHA; no tag pushed"
echo "ci run $CI_RUN"
wait_ci_start

git fetch -q --tags origin
git rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null && stuck "tag v$VERSION already exists; not tagging"
BEFORE="$(newest_run "$SHA" --workflow release.yml --branch "v$VERSION")" || stuck "listing release runs for v$VERSION failed; no tag pushed"
NOTES="$(mktemp)"
if scripts/release/user-notes.sh "$SHA" >"$NOTES"; then
  git tag -a --cleanup=verbatim -F "$NOTES" "v$VERSION" "$SHA" || stuck "tagging failed"
else
  echo "no user release notes; the release lists the commits"
  git tag "v$VERSION" "$SHA" || stuck "tagging failed"
fi
rm -f "$NOTES"
if ! git push -q origin "v$VERSION"; then
  git tag -d "v$VERSION" >/dev/null
  stuck "tag push failed; local tag v$VERSION deleted; if origin has v$VERSION anyway, check it with git ls-remote --tags origin v$VERSION"
fi
TAGGED=1

RUN="$(run_of "${BEFORE:-0}" "$SHA" --workflow release.yml --branch "v$VERSION")"
[[ -n "$RUN" ]] || stuck "no release run for v$VERSION newer than ${BEFORE:-none}; tag v$VERSION left in place"
echo "release run $RUN"
reruns=0
until "$GH" run watch "$RUN" -R "$REPO" --exit-status --interval 60 >/dev/null; do
  ((reruns < ${SHIP_RERUNS:-2})) && SHIP_GH="$GH" scripts/release/unacquired.sh "$RUN" || break
  reruns=$((reruns + 1))
  echo "release run $RUN: no runner took a job; rerunning it ($reruns of ${SHIP_RERUNS:-2})"
  "$GH" run rerun "$RUN" -R "$REPO" --failed || break
  sleep "$POLL"
done
if ! "$GH" run view "$RUN" -R "$REPO" --json conclusion -q '.conclusion == "success"' | grep -qx true; then
  "$GH" release view "v$VERSION" -R "$REPO" >/dev/null 2>&1 && stuck "release run $RUN failed after publishing v$VERSION"
  git push -q origin ":refs/tags/v$VERSION" && git tag -d "v$VERSION" >/dev/null
  ci="$("$GH" run view "$CI_RUN" -R "$REPO" --json conclusion -q .conclusion)"
  [[ -z "$ci" || "$ci" == success ]] || stuck "ci run $CI_RUN ended ${ci:-unknown}; release run $RUN stopped before publishing, tag v$VERSION deleted"
  stuck "release run $RUN failed; tag v$VERSION deleted"
fi
"$GH" release view "v$VERSION" -R "$REPO" >/dev/null || stuck "release v$VERSION not published"
notify "done" "v$VERSION published (release run $RUN)"
