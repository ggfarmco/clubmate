#!/usr/bin/env bash
set -uo pipefail

if [[ $# -ne 3 ]]; then
  echo "usage: $0 <version> <sha> <workspace>" >&2
  exit 2
fi

VERSION="$1"
SHA="$2"
WS="$3"
REPO=ggfarmco/clubmate
CM="${SHIP_CLUBMATE:-/Applications/Clubmate.app/Contents/Resources/bin/clubmate}"
GH="${SHIP_GH:-gh}"
POLL="${SHIP_POLL_SECONDS:-10}"
ACCOUNT="${SHIP_GH_ACCOUNT:-0xnorimori}"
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

ci_state() {
  "$GH" run list -R "$REPO" --workflow ci.yml --event push --limit 50 --json databaseId,headSha,status,conclusion -q "map(select(.headSha == \"$SHA\"))[0] | select(.) | \"\\(.databaseId) \\(.status) \\(.conclusion)\""
}

check_ci() {
  local state status conclusion reruns=0
  DISPATCH=""
  while :; do
    state="$(ci_state)" || stuck "listing ci runs for $SHA failed; no tag pushed"
    CI_RUN=""
    status=""
    conclusion=""
    [[ -n "$state" ]] && read -r CI_RUN status conclusion <<<"$state"
    case "$status $conclusion" in
      " " | pending* | waiting* | requested* | "completed cancelled")
        DISPATCH=1
        echo "no running ci run on main for $SHA (${status:-none} ${conclusion}); the tag gets its own ci run"
        CI_RUN=""
        return
        ;;
      "queued "* | "in_progress "* | "completed success") return ;;
      *)
        ((reruns < ${SHIP_RERUNS:-2})) && SHIP_GH="$GH" scripts/release/unacquired.sh "$CI_RUN" || stuck "ci run $CI_RUN for $SHA ended ${conclusion:-unknown}; no tag pushed"
        reruns=$((reruns + 1))
        echo "ci run $CI_RUN for $SHA: no runner took a job; rerunning it ($reruns of ${SHIP_RERUNS:-2})"
        "$GH" run rerun "$CI_RUN" -R "$REPO" --failed || echo "rerun of ci run $CI_RUN refused; another rerun may have started it"
        sleep "$POLL"
        ;;
    esac
  done
}

drop_tag() {
  git push -q origin ":refs/tags/v$VERSION" && git tag -d "v$VERSION" >/dev/null
}

echo "=== $(date) ship v$VERSION on $SHA"
if [[ -z "${GH_TOKEN:-}" ]]; then
  if GH_TOKEN="$("$GH" auth token --user "$ACCOUNT" 2>/dev/null)" && [[ -n "$GH_TOKEN" ]]; then
    export GH_TOKEN
  else
    unset GH_TOKEN
    echo "gh has no account $ACCOUNT; using its active account, which may have no right to rerun, start or cancel runs"
  fi
fi
check_ci
[[ -n "$CI_RUN" ]] && echo "ci run $CI_RUN"

git fetch -q --tags origin
git rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null && stuck "tag v$VERSION already exists; not tagging"
BEFORE="$(newest_run "$SHA" --workflow release.yml --branch "v$VERSION")" || stuck "listing release runs for v$VERSION failed; no tag pushed"
NOTES="$(mktemp)"
if env -u GH_TOKEN scripts/release/user-notes.sh "$SHA" >"$NOTES"; then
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
DISPATCH_FAILED=0
[[ -n "$DISPATCH" ]] && { "$GH" workflow run ci.yml -R "$REPO" --ref "v$VERSION" || DISPATCH_FAILED=1; }

RUN="$(run_of "${BEFORE:-0}" "$SHA" --workflow release.yml --branch "v$VERSION")"
if ((DISPATCH_FAILED)); then
  [[ -n "$RUN" ]] && { "$GH" run cancel "$RUN" -R "$REPO" || echo "cancelling release run $RUN failed"; }
  drop_tag || stuck "starting a ci run on v$VERSION failed and deleting the tag failed; check the release run and the tag by hand"
  stuck "starting a ci run on v$VERSION failed; release run ${RUN:-none} cancelled, tag v$VERSION deleted"
fi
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
  drop_tag
  ci=""
  [[ -n "$CI_RUN" ]] && ci="$("$GH" run view "$CI_RUN" -R "$REPO" --json conclusion -q .conclusion)"
  [[ -z "$ci" || "$ci" == success ]] || stuck "ci run $CI_RUN ended ${ci:-unknown}; release run $RUN stopped before publishing, tag v$VERSION deleted"
  stuck "release run $RUN failed; tag v$VERSION deleted"
fi
"$GH" release view "v$VERSION" -R "$REPO" >/dev/null || stuck "release v$VERSION not published"
notify "done" "v$VERSION published (release run $RUN)"
