#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
mkdir -p "$ROOT/build"
TMP="$(mktemp -d "$ROOT/build/ship-test.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

VERSION=9.9.9
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid

cat >"$TMP/gh" <<'EOF'
#!/usr/bin/env bash
set -uo pipefail
echo "$*" >>"$STATE/gh.log"
sub="$1 $2"
id="${3:-}"
shift 2
q="" wf="" branch="" status="" json=""
while (($#)); do
  case "$1" in
    -q) q="$2"; shift 2 ;;
    --json) json="$2"; shift 2 ;;
    --workflow) wf="$2"; shift 2 ;;
    --branch) branch="$2"; shift 2 ;;
    --commit) echo "gh run list --commit lags behind finished runs" >&2; exit 97 ;;
    --status) status="$2"; shift 2 ;;
    *) shift ;;
  esac
done
tagged() { git --git-dir "$ORIGIN" rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null; }
case "$sub" in
  "run list")
    if [[ "$wf" == ci.yml && "$status" == success ]]; then
      runs="[{\"databaseId\":40,\"headSha\":\"$GREEN\"}]"
    elif [[ "$wf" == ci.yml && "$branch" == main ]]; then
      runs="${LIVE:-[]}"
    elif [[ "$wf" == ci.yml ]]; then
      runs="[{\"databaseId\":60,\"headSha\":\"other\",\"status\":\"in_progress\"},{\"databaseId\":50,\"headSha\":\"$SHA\",\"status\":\"completed\",\"conclusion\":\"success\"},{\"databaseId\":40,\"headSha\":\"$GREEN\"}]"
    elif [[ "$wf" == release.yml && "$branch" == "v$VERSION" ]]; then
      runs="[{\"databaseId\":300,\"headSha\":\"other\"},{\"databaseId\":100,\"headSha\":\"$SHIPPED\"}]"
      if tagged; then
        n=$(($(cat "$STATE/polls" 2>/dev/null || echo 0) + 1))
        echo "$n" >"$STATE/polls"
        ((n > 2)) && runs="[{\"databaseId\":300,\"headSha\":\"other\"},{\"databaseId\":200,\"headSha\":\"$SHIPPED\"},{\"databaseId\":100,\"headSha\":\"$SHIPPED\"}]"
      fi
    else
      echo "unexpected run list: wf=$wf branch=$branch" >&2
      exit 97
    fi
    jq -r "($q) | values" <<<"$runs"
    ;;
  "run view")
    if [[ "$json" == jobs ]]; then
      run="${JOBS:-}"
      [[ -n "$run" ]] || run='{"jobs":[]}'
    elif [[ "$id" == 50 ]]; then
      n=$(($(cat "$STATE/views" 2>/dev/null || echo 0) + 1))
      echo "$n" >"$STATE/views"
      if ((n <= 2)); then
        tagged && touch "$STATE/tagged-while-queued"
        run='{"status":"queued","conclusion":""}'
      elif [[ -e "$STATE/rerun" ]]; then
        run='{"status":"in_progress","conclusion":""}'
      else
        run="$CI_LATER"
      fi
    else
      run='{"status":"completed","conclusion":"success"}'
    fi
    jq -r "$q" <<<"$run"
    ;;
  "api repos/ggfarmco/clubmate/actions/runs/40/jobs") jq -r "$q" <<<'{"jobs":[{"id":7}]}' ;;
  "api repos/ggfarmco/clubmate/check-runs/7/annotations") jq -r "$q" <<<'[{"title":"Flaky test","message":"TestRace"}]' ;;
  "run rerun") touch "$STATE/rerun" ;;
  "run watch")
    [[ "$id" == 200 ]] || exit 1
    touch "$STATE/published"
    ;;
  "release view") [[ -e "$STATE/published" ]] ;;
  *)
    echo "unexpected gh $sub" >&2
    exit 97
    ;;
esac
EOF
chmod +x "$TMP/gh"

ship_setup() {
  local name="$1" ci_later="$2" claude="$3"
  STATE="$TMP/$name"
  ORIGIN="$STATE/origin.git"
  WORK="$STATE/repo"
  mkdir -p "$STATE"
  git init -q --bare "$ORIGIN"
  git init -q -b main "$WORK"
  mkdir -p "$WORK/scripts/release"
  cp "$ROOT/scripts/release/ship.sh" "$ROOT/scripts/release/green-sha.sh" "$ROOT/scripts/release/flaky-backlog.sh" "$ROOT/scripts/release/user-notes.sh" "$ROOT/scripts/release/notes.sh" "$ROOT/scripts/release/unacquired.sh" "$WORK/scripts/release/"
  git -C "$WORK" add .
  git -C "$WORK" commit -q -m green
  GREEN="$(git -C "$WORK" rev-parse HEAD)"
  git -C "$WORK" commit -q --allow-empty -m pending
  SHA="$(git -C "$WORK" rev-parse HEAD)"
  git -C "$WORK" remote add origin "$ORIGIN"
  git -C "$WORK" push -q origin main
  [[ "$(git -C "$WORK" remote get-url origin)" == "$ORIGIN" ]] || fail "fixture origin is not the local bare repo"
  fake_clubmate
  printf '#!/bin/bash\ncat >/dev/null\n%s\n' "$claude" >"$STATE/claude"
  chmod +x "$STATE/claude"
  SHIPPED="$SHA"
  [[ "$ci_later" == *cancelled* ]] && SHIPPED="$GREEN"
  export STATE ORIGIN VERSION GREEN SHA SHIPPED CI_LATER="$ci_later"
}

ship_run() {
  local status=0
  SHIP_GH="$TMP/gh" SHIP_CLUBMATE="$STATE/clubmate" SHIP_CLAUDE="$STATE/claude" SHIP_POLL_SECONDS=0 \
    "$WORK/scripts/release/ship.sh" "$VERSION" "$SHA" ws_test >"$STATE/out" 2>&1 || status=$?
  return "$status"
}

next_commit() {
  git -C "$WORK" commit -q --allow-empty -m "$1"
  git -C "$WORK" push -q origin main
  git -C "$WORK" rev-parse HEAD
}

ship() {
  ship_setup "$@"
  ship_run || fail "ship.sh exited $?"
  shipped
}

shipped() {
  (($(cat "$STATE/views" 2>/dev/null || echo 0) >= 3)) || fail "ship.sh did not wait for queued ci run 50 to start"
  [[ -e "$STATE/tagged-while-queued" ]] && fail "ship.sh pushed the tag while ci run 50 was queued"
  grep -qx "release run 200" "$STATE/out" || fail "ship.sh did not pick the new release run 200"
  grep -q "^run watch 100 " "$STATE/gh.log" && fail "ship.sh watched the stale release run 100"
  grep -q -- "--kind done .*v$VERSION published (release run 200)" "$STATE/notify.log" || fail "no done notification for run 200"
  return 0
}

fake_clubmate() {
  printf '#!/bin/bash\necho "$*" >>"%s/notify.log"\n[[ "$*" == *backlog.list* ]] && cat "%s/backlog.json" 2>/dev/null || true\n' "$STATE" "$STATE" >"$STATE/clubmate"
  chmod +x "$STATE/clubmate"
}

file_flaky() {
  STATE="$TMP/$1"
  mkdir -p "$STATE"
  fake_clubmate
  [[ -n "$2" ]] && printf '%s' "$2" >"$STATE/backlog.json"
  export STATE GREEN=green
  SHIP_GH="$TMP/gh" SHIP_CLUBMATE="$STATE/clubmate" "$ROOT/scripts/release/flaky-backlog.sh" green ws_test >"$STATE/out" 2>&1 || fail "flaky-backlog.sh exited $?"
}

fail() {
  echo "FAIL: $*" >&2
  [[ -f "$STATE/out" ]] && sed 's/^/  ship.sh: /' "$STATE/out" >&2
  [[ -f "$STATE/gh.log" ]] && sed 's/^/  gh: /' "$STATE/gh.log" >&2
  exit 1
}

tag_sha() { git --git-dir "$ORIGIN" rev-parse -q --verify "refs/tags/v$VERSION^{commit}"; }

ship started '{"status":"in_progress","conclusion":""}' "printf '### New\\n- Voice in the composer.\\n'"
[[ "$(tag_sha)" == "$SHA" ]] || fail "tag v$VERSION is not on $SHA"
[[ "$("$WORK/scripts/release/notes.sh" "v$VERSION")" == $'### New\n- Voice in the composer.' ]] || fail "notes.sh did not print the user notes from the tag: $("$WORK/scripts/release/notes.sh" "v$VERSION")"
echo "ok: ship.sh puts the user notes in the tag and notes.sh prints them"
echo "ok: ship.sh tags only after the ci run started and watches the new release run"

ship_setup replaced '{"status":"completed","conclusion":"cancelled"}' "exit 1"
NEXT="$(next_commit next)"
export GREEN="$NEXT" SHIPPED="$NEXT"
ship_run || fail "ship.sh exited $?"
shipped
[[ "$(tag_sha)" == "$NEXT" ]] || fail "tag v$VERSION is not on the green commit $NEXT"
[[ "$("$WORK/scripts/release/notes.sh" "v$VERSION")" == $'- next\n- pending\n- green' ]] || fail "notes.sh did not fall back to the commit list: $("$WORK/scripts/release/notes.sh" "v$VERSION")"
echo "ok: a failed notes call still tags, and notes.sh lists the commits"
for want in "backlog.add" "epic/flaky" "[ci run 40](https://github.com/ggfarmco/clubmate/actions/runs/40)" '`TestRace`'; do
  grep -qF -- "$want" "$STATE/notify.log" || fail "the flaky tests of the green commit's ci run 40 were not filed: no $want"
done
echo "ok: ship.sh ships the newest green commit that holds its own when its ci run was replaced"

ship_setup stranded '{"status":"completed","conclusion":"cancelled"}' "exit 1"
ship_run && fail "ship.sh succeeded although no ci run holds $SHA"
tag_sha >/dev/null && fail "ship.sh tagged $(tag_sha), which does not hold $SHA"
grep -qF "no ci run on main holds $SHA" "$STATE/out" || fail "ship.sh did not say that no ci run holds $SHA"
echo "ok: ship.sh never ships an older commit than its own"

ship_setup running '{"status":"completed","conclusion":"cancelled"}' "exit 1"
NEXT="$(next_commit next)"
LATER="$(next_commit later)"
export SHIPPED="$NEXT" LIVE="[{\"databaseId\":90,\"headSha\":\"$LATER\",\"status\":\"queued\"},{\"databaseId\":80,\"headSha\":\"$NEXT\",\"status\":\"in_progress\"},{\"databaseId\":45,\"headSha\":\"$GREEN\",\"status\":\"in_progress\"}]"
ship_run || fail "ship.sh failed although a ci run that holds its commit was running"
unset LIVE
shipped
[[ "$(tag_sha)" == "$NEXT" ]] || fail "tag v$VERSION is not on $NEXT, the commit whose ci run was running"
grep -qF "shipping $NEXT, whose ci run 80 is running" "$STATE/out" || fail "ship.sh did not ship the running commit that holds its own"
echo "ok: ship.sh ships the running commit that holds its own, not an older running one"

ship_setup follow '{"status":"completed","conclusion":"cancelled"}' "exit 1"
NEXT="$(next_commit next)"
export SHIPPED="$NEXT" LIVE="[{\"databaseId\":80,\"headSha\":\"$NEXT\",\"status\":\"queued\"},{\"databaseId\":45,\"headSha\":\"$GREEN\",\"status\":\"in_progress\"}]"
ship_run || fail "ship.sh failed although a queued ci run holds its commit"
unset LIVE
shipped
[[ "$(tag_sha)" == "$NEXT" ]] || fail "tag v$VERSION is not on $NEXT, whose queued ci run replaced its own"
grep -qF "waiting for ci run 80 of $NEXT" "$STATE/out" || fail "ship.sh did not wait for the queued ci run that holds its commit"
echo "ok: ship.sh waits for the queued ci run that holds its commit"

export JOBS='{"jobs":[{"conclusion":"success","steps":[{}]},{"conclusion":"cancelled","steps":[]}]}'
ship unacquired '{"status":"completed","conclusion":"failure"}' "exit 1"
[[ "$(tag_sha)" == "$SHA" ]] || fail "tag v$VERSION is not on $SHA after rerunning the jobs no runner took"
grep -qx "run rerun 50 -R ggfarmco/clubmate --failed" "$STATE/gh.log" || fail "ship.sh did not rerun the jobs no runner took"
export JOBS='{"jobs":[{"conclusion":"failure","steps":[{}]}]}'
ship_setup red '{"status":"completed","conclusion":"failure"}' "exit 1"
ship_run && fail "ship.sh succeeded although a job of ci run 50 failed"
unset JOBS
tag_sha >/dev/null && fail "ship.sh tagged a commit whose ci run has a failed job"
grep -q "^run rerun" "$STATE/gh.log" && fail "ship.sh reran a ci run with a failed job"
echo "ok: ship.sh reruns a ci run that no runner took before it tags, never one with a failed job"

ship_setup pushfail '{"status":"in_progress","conclusion":""}' "exit 1"
printf '#!/bin/sh\nif [ -e "%s/reject" ]; then rm "%s/reject"; exit 1; fi\n' "$STATE" "$STATE" >"$ORIGIN/hooks/pre-receive"
chmod +x "$ORIGIN/hooks/pre-receive"
touch "$STATE/reject"
ship_run && fail "ship.sh succeeded although the tag push was refused"
git -C "$WORK" rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null && fail "ship.sh left the local tag v$VERSION after a refused push"
ship_run || fail "ship.sh did not tag again after a refused push"
[[ "$(tag_sha)" == "$SHA" ]] || fail "tag v$VERSION is not on $SHA after the retry"
echo "ok: a refused tag push deletes the local tag and the next run tags"

[[ "$(SHIP_GH="$TMP/gh" WAIT_CI_INTERVAL=0 WAIT_CI_TOTAL_SECONDS=0 "$ROOT/scripts/release/wait-ci.sh" "$SHA")" == "ci run 50 passed" ]] || fail "wait-ci.sh did not find ci run 50 of $SHA by its headSha"
echo "ok: wait-ci.sh finds the ci run by its headSha"

cat >"$TMP/gh-rerun" <<'GH'
#!/usr/bin/env bash
set -uo pipefail
echo "$*" >>"$STATE/rerun.log"
q=""
for ((i = 1; i <= $#; i++)); do [[ "${!i}" == -q ]] && { j=$((i + 1)); q="${!j}"; }; done
state="$(cat "$STATE/ci" 2>/dev/null || echo cancelled)"
case "$1 $2" in
  "run list") jq -r "($q) | values" <<<"[{\"databaseId\":70,\"headSha\":\"$SHA\",\"status\":\"completed\",\"conclusion\":\"$state\"}]" ;;
  "run view") jq -r "($q) | values" <<<"{\"jobs\":[{\"name\":\"go\",\"conclusion\":\"success\",\"steps\":[{}]},{\"name\":\"app\",\"conclusion\":\"$JOB\",\"steps\":$STEPS}]}" ;;
  "run rerun") echo success >"$STATE/ci" ;;
  *) exit 97 ;;
esac
GH
chmod +x "$TMP/gh-rerun"
rm -f "$STATE/ci" "$STATE/rerun.log"
out="$(JOB=cancelled STEPS='[]' SHA="$SHA" STATE="$STATE" SHIP_GH="$TMP/gh-rerun" WAIT_CI_INTERVAL=0 "$ROOT/scripts/release/wait-ci.sh" "$SHA")" || fail "wait-ci.sh failed although only jobs no runner took were cancelled"
[[ "$out" == *"ci run 70 passed"* ]] || fail "wait-ci.sh did not pass after rerunning the jobs no runner took: $out"
grep -qx "run rerun 70 --failed" "$STATE/rerun.log" || fail "wait-ci.sh did not rerun the jobs no runner took"
rm -f "$STATE/ci" "$STATE/rerun.log"
JOB=failure STEPS='[{}]' SHA="$SHA" STATE="$STATE" SHIP_GH="$TMP/gh-rerun" WAIT_CI_INTERVAL=0 "$ROOT/scripts/release/wait-ci.sh" "$SHA" 2>/dev/null && fail "wait-ci.sh passed a ci run with a failed job"
grep -q "run rerun" "$STATE/rerun.log" 2>/dev/null && fail "wait-ci.sh reran a ci run with a failed job"
echo "ok: wait-ci.sh reruns only the jobs no runner took, never a failed one"
JOB=cancelled STEPS='[]' SHA="$SHA" STATE="$STATE" SHIP_GH="$TMP/gh-rerun" "$ROOT/scripts/release/unacquired.sh" 70 || fail "unacquired.sh missed a job cancelled with no steps"
JOB=cancelled STEPS='[{}]' SHA="$SHA" STATE="$STATE" SHIP_GH="$TMP/gh-rerun" "$ROOT/scripts/release/unacquired.sh" 70 && fail "unacquired.sh took a job that ran and was cancelled for one no runner took"
echo "ok: unacquired.sh tells a job no runner took from one that ran"
cat >"$TMP/gh-flaky" <<'GH'
#!/usr/bin/env bash
n=$(($(cat "$STATE/flaky" 2>/dev/null || echo 0) + 1))
echo "$n" >"$STATE/flaky"
((n == 1)) && { echo "HTTP 502: Server Error" >&2; exit 1; }
exec "$TMP/gh-rerun" "$@"
GH
chmod +x "$TMP/gh-flaky"
rm -f "$STATE/flaky"
JOB=cancelled STEPS='[]' SHA="$SHA" STATE="$STATE" TMP="$TMP" UNACQUIRED_WAIT=0 SHIP_GH="$TMP/gh-flaky" "$ROOT/scripts/release/unacquired.sh" 70 2>/dev/null || fail "unacquired.sh gave up on one failed jobs read"
echo "ok: unacquired.sh reads the jobs again after an API error"

notes_from() {
  printf '#!/bin/bash\ncat >/dev/null\n%s\n' "$1" >"$TMP/claude"
  chmod +x "$TMP/claude"
  SHIP_CLAUDE="$TMP/claude" "$WORK/scripts/release/user-notes.sh" "$GREEN" 2>/dev/null
}
notes_from "printf 'Here are the notes:\\n- Voice.\\n'" >/dev/null && fail "user-notes.sh took a line outside the format"
[[ "$(notes_from "echo NONE")" == "- Small fixes and improvements." ]] || fail "user-notes.sh did not turn NONE into the generic item"
echo "ok: user-notes.sh refuses lines outside the format and turns NONE into the generic item"

file_flaky rolling '{"tasks":[{"id":7,"description":"Earlier text."}]}'
grep -q "backlog.add" "$STATE/notify.log" && fail "flaky-backlog.sh filed a new task next to the open epic/flaky task"
grep -F "backlog.update" "$STATE/notify.log" | grep -F '"id":7' | grep -F "Earlier text." | grep -qF -- '- [ci run 40](https://github.com/ggfarmco/clubmate/actions/runs/40) (green): `TestRace`' || fail "flaky-backlog.sh did not append ci run 40 to task 7"
echo "ok: flaky-backlog.sh appends the run to the open epic/flaky task"

file_flaky again '{"tasks":[{"id":7,"description":"- [ci run 40](https://github.com/ggfarmco/clubmate/actions/runs/40) (green): `TestRace`"}]}'
grep -qE "backlog\.(add|update)" "$STATE/notify.log" && fail "flaky-backlog.sh filed ci run 40 twice"
echo "ok: flaky-backlog.sh files a run once"

FLAKY_RUNS_KEEP=2 file_flaky capped '{"tasks":[{"id":7,"description":"Earlier text.\n- [ci run 38](u38) (a): `A`\n- [ci run 39](u39) (b): `B`"}]}'
grep -F "backlog.update" "$STATE/notify.log" | grep -F "Earlier text." | grep -F "ci run 39" | grep -F "ci run 40" | grep -qvF "ci run 38" || fail "flaky-backlog.sh did not drop the oldest run past FLAKY_RUNS_KEEP"
echo "ok: flaky-backlog.sh keeps the last FLAKY_RUNS_KEEP runs"
