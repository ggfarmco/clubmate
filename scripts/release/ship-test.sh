#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
mkdir -p "$ROOT/build"
TMP="$(mktemp -d "$ROOT/build/ship-test.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

VERSION=9.9.9
unset GH_TOKEN SHIP_GH_ACCOUNT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid

cat >"$TMP/gh" <<'EOF'
#!/usr/bin/env bash
set -uo pipefail
echo "$*" >>"$STATE/gh.log"
sub="$1 $2"
id="${3:-}"
account="${4:-}"
shift 2
q="" wf="" branch="" status="" json="" event=""
while (($#)); do
  case "$1" in
    -q) q="$2"; shift 2 ;;
    --json) json="$2"; shift 2 ;;
    --workflow) wf="$2"; shift 2 ;;
    --branch) branch="$2"; shift 2 ;;
    --commit) echo "gh run list --commit lags behind finished runs" >&2; exit 97 ;;
    --event) event="$2"; shift 2 ;;
    --status) status="$2"; shift 2 ;;
    *) shift ;;
  esac
done
tagged() { git --git-dir "$ORIGIN" rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null; }
case "$sub" in
  "run list")
    if [[ "$wf" == ci.yml && "$status" == success ]]; then
      runs="[{\"databaseId\":40,\"headSha\":\"$GREEN\"}]"
    elif [[ "$wf" == ci.yml ]]; then
      runs="${CI_RUNS:-[]}"
      [[ -e "$STATE/rerun" ]] && runs="${CI_RUNS_RERUN:-$runs}"
      runs="$(jq -c --arg ev "$event" '[.[] | select((.event // "push") == $ev)]' <<<"${runs//SHA/$SHA}")"
    elif [[ "$wf" == release.yml && "$branch" == "v$VERSION" ]]; then
      runs="[{\"databaseId\":300,\"headSha\":\"other\"},{\"databaseId\":100,\"headSha\":\"$SHA\"}]"
      if tagged; then
        n=$(($(cat "$STATE/polls" 2>/dev/null || echo 0) + 1))
        echo "$n" >"$STATE/polls"
        ((n > 2)) && runs="[{\"databaseId\":300,\"headSha\":\"other\"},{\"databaseId\":200,\"headSha\":\"$SHA\"},{\"databaseId\":100,\"headSha\":\"$SHA\"}]"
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
    else
      run='{"status":"completed","conclusion":"success"}'
    fi
    jq -r "$q" <<<"$run"
    ;;
  "api repos/ggfarmco/clubmate/actions/runs/40/jobs") jq -r "$q" <<<'{"jobs":[{"id":7}]}' ;;
  "api repos/ggfarmco/clubmate/check-runs/7/annotations") jq -r "$q" <<<'[{"title":"Flaky test","message":"TestRace"}]' ;;
  "auth token") [[ "$id" == --user && "$account" == 0xnorimori ]] && echo ship-token ;;
  "run rerun") [[ "${GH_TOKEN:-}" == ship-token ]] && touch "$STATE/rerun" ;;
  "run cancel") touch "$STATE/cancelled-$id" ;;
  "workflow run")
    [[ -e "$STATE/dispatch-fails" ]] && exit 1
    touch "$STATE/dispatched"
    tagged && touch "$STATE/dispatched-after-tag"
    ;;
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
  local name="$1" ci_runs="$2" claude="$3"
  STATE="$TMP/$name"
  ORIGIN="$STATE/origin.git"
  WORK="$STATE/repo"
  mkdir -p "$STATE"
  git init -q --bare "$ORIGIN"
  git init -q -b main "$WORK"
  mkdir -p "$WORK/scripts/release"
  cp "$ROOT/scripts/release/ship.sh" "$ROOT/scripts/release/user-notes.sh" "$ROOT/scripts/release/notes.sh" "$ROOT/scripts/release/unacquired.sh" "$WORK/scripts/release/"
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
  CI_RUNS="${ci_runs//SHA/$SHA}"
  export STATE ORIGIN VERSION GREEN SHA CI_RUNS
}

ship_run() {
  local status=0
  SHIP_GH="$TMP/gh" SHIP_CLUBMATE="$STATE/clubmate" SHIP_CLAUDE="$STATE/claude" SHIP_POLL_SECONDS=0 \
    "$WORK/scripts/release/ship.sh" "$VERSION" "$SHA" ws_test >"$STATE/out" 2>&1 || status=$?
  return "$status"
}

ship() {
  ship_setup "$@"
  ship_run || fail "ship.sh exited $?"
  shipped
}

shipped() {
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

ci_run() { printf '[{"databaseId":50,"headSha":"SHA","status":"%s","conclusion":"%s"}]' "$1" "$2"; }
ci_dispatched() { printf '{"databaseId":51,"event":"workflow_dispatch","headSha":"SHA","status":"%s","conclusion":"%s"}' "$1" "$2"; }

ship started "$(ci_run in_progress "")" "printf '### New\\n- Voice in the composer.\\n'"
[[ "$(tag_sha)" == "$SHA" ]] || fail "tag v$VERSION is not on $SHA"
[[ "$("$WORK/scripts/release/notes.sh" "v$VERSION")" == $'### New\n- Voice in the composer.' ]] || fail "notes.sh did not print the user notes from the tag: $("$WORK/scripts/release/notes.sh" "v$VERSION")"
[[ -e "$STATE/dispatched" ]] && fail "ship.sh dispatched a ci run although the push run is running"
echo "ok: ship.sh puts the user notes in the tag, notes.sh prints them, and a running push run needs no dispatch"

ship started-queued "$(ci_run queued "")" "exit 1"
[[ -e "$STATE/dispatched" ]] && fail "ship.sh dispatched a ci run although the push run is queued"
[[ "$("$WORK/scripts/release/notes.sh" "v$VERSION")" == $'- pending\n- green' ]] || fail "notes.sh did not fall back to the commit list: $("$WORK/scripts/release/notes.sh" "v$VERSION")"
echo "ok: a failed notes call still tags, and notes.sh lists the commits"

for case in "pending:$(ci_run pending "")" "replaced:$(ci_run completed cancelled)" "none:[]"; do
  name="${case%%:*}"
  ship "dispatch-$name" "${case#*:}" "exit 1"
  [[ "$(tag_sha)" == "$SHA" ]] || fail "tag v$VERSION is not on $SHA ($name)"
  [[ -e "$STATE/dispatched-after-tag" ]] || fail "ship.sh did not dispatch a ci run after pushing the tag ($name)"
  grep -qx "workflow run ci.yml -R ggfarmco/clubmate --ref v$VERSION" "$STATE/gh.log" || fail "ship.sh dispatched ci.yml on the wrong ref ($name)"
done
echo "ok: ship.sh dispatches a ci run on the tag when the push run is pending, replaced or missing"

ship_setup dispatchfail "[]" "exit 1"
touch "$STATE/dispatch-fails"
ship_run && fail "ship.sh succeeded although the ci dispatch failed"
tag_sha >/dev/null && fail "ship.sh left the tag v$VERSION on origin after the ci dispatch failed"
git -C "$WORK" rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null && fail "ship.sh left the local tag v$VERSION after the ci dispatch failed"
[[ -e "$STATE/cancelled-200" || -e "$STATE/cancelled-100" ]] || fail "ship.sh did not cancel the release run after the ci dispatch failed"
grep -q -- "--kind stuck .*starting a ci run on v$VERSION failed" "$STATE/notify.log" || fail "no stuck notification after the ci dispatch failed"
echo "ok: a failed ci dispatch cancels the release run and deletes the tag"

export JOBS='{"jobs":[{"conclusion":"success","steps":[{}]},{"conclusion":"cancelled","steps":[]}]}'
CI_RUNS_RERUN="$(ci_run in_progress "")"
export CI_RUNS_RERUN
ship unacquired "$(ci_run completed failure)" "exit 1"
[[ "$(tag_sha)" == "$SHA" ]] || fail "tag v$VERSION is not on $SHA after rerunning the jobs no runner took"
grep -qx "run rerun 50 -R ggfarmco/clubmate --failed" "$STATE/gh.log" || fail "ship.sh did not rerun the jobs no runner took"
export JOBS='{"jobs":[{"conclusion":"failure","steps":[{}]}]}'
ship_setup red "$(ci_run completed failure)" "exit 1"
ship_run && fail "ship.sh succeeded although a job of ci run 50 failed"
unset JOBS
tag_sha >/dev/null && fail "ship.sh tagged a commit whose ci run has a failed job"
grep -q "^run rerun" "$STATE/gh.log" && fail "ship.sh reran a ci run with a failed job"
echo "ok: ship.sh reruns a ci run that no runner took before it tags, never one with a failed job"

ship_setup pushfail "$(ci_run in_progress "")" "exit 1"
printf '#!/bin/sh\nif [ -e "%s/reject" ]; then rm "%s/reject"; exit 1; fi\n' "$STATE" "$STATE" >"$ORIGIN/hooks/pre-receive"
chmod +x "$ORIGIN/hooks/pre-receive"
touch "$STATE/reject"
ship_run && fail "ship.sh succeeded although the tag push was refused"
git -C "$WORK" rev-parse -q --verify "refs/tags/v$VERSION" >/dev/null && fail "ship.sh left the local tag v$VERSION after a refused push"
ship_run || fail "ship.sh did not tag again after a refused push"
[[ "$(tag_sha)" == "$SHA" ]] || fail "tag v$VERSION is not on $SHA after the retry"
echo "ok: a refused tag push deletes the local tag and the next run tags"

wait_ci() { SHIP_GH="$TMP/gh" WAIT_CI_INTERVAL=0 WAIT_CI_TOTAL_SECONDS=0 WAIT_CI_APPEAR_SECONDS=0 "$ROOT/scripts/release/wait-ci.sh" "$SHA"; }
CI_RUNS="$(ci_run completed success)"
export CI_RUNS
[[ "$(wait_ci)" == "ci run 50 passed" ]] || fail "wait-ci.sh did not find ci run 50 of $SHA by its headSha"
export CI_RUNS=
printf -v CI_RUNS '[{"databaseId":50,"headSha":"SHA","status":"completed","conclusion":"cancelled"},%s]' "$(ci_dispatched completed success)"
[[ "$(wait_ci)" == "ci run 51 passed" ]] || fail "wait-ci.sh did not pass on the dispatched ci run next to a cancelled push run"
export CI_RUNS=
printf -v CI_RUNS '[{"databaseId":50,"headSha":"SHA","status":"completed","conclusion":"cancelled"},%s]' "$(ci_dispatched in_progress "")"
wait_ci 2>/dev/null && fail "wait-ci.sh passed while the dispatched ci run was still running"
grep -q "^run rerun" "$STATE/gh.log" && fail "wait-ci.sh reran a cancelled run while the dispatched one was running"
echo "ok: wait-ci.sh passes on the one green run among a cancelled and a dispatched run and waits for a running one"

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
