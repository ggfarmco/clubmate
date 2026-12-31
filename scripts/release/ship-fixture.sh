#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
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
tagged() { git --git-dir "$ORIGIN" rev-parse -q --verify "refs/tags/$([[ "$id" == beta-* ]] && echo "$id" || echo "v$VERSION")" >/dev/null; }
case "$sub" in
  "run list")
    if [[ "$wf" == ci.yml && "$status" == success ]]; then
      runs="[{\"databaseId\":40,\"headSha\":\"$GREEN\"}]"
    elif [[ "$wf" == ci.yml ]]; then
      runs="${CI_RUNS:-[]}"
      [[ -e "$STATE/rerun" ]] && runs="${CI_RUNS_RERUN:-$runs}"
      runs="$(jq -c --arg ev "$event" '[.[] | select((.event // "schedule") == $ev)]' <<<"${runs//SHA/$SHA}")"
    elif [[ "$wf" == release.yml && "$branch" == "v$VERSION" ]]; then
      runs="[{\"databaseId\":300,\"headSha\":\"other\"},{\"databaseId\":100,\"headSha\":\"$SHA\"}]"
      if [[ -e "$STATE/dispatched-release.yml" ]]; then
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
  "api repos/ggfarmco/clubmate")
    [[ "${GH_TOKEN:-}" == ship-token && ! -e "$STATE/no-rights" ]] && echo true
    ;;
  "api repos/ggfarmco/clubmate/actions/runs/40/jobs") jq -r "$q" <<<'{"jobs":[{"id":7}]}' ;;
  "api repos/ggfarmco/clubmate/check-runs/7/annotations") jq -r "$q" <<<'[{"title":"Flaky test","message":"TestRace"}]' ;;
  "auth token") [[ "$id" == --user && "$account" == 0xnorimori ]] && echo ship-token ;;
  "run rerun") [[ "${GH_TOKEN:-}" == ship-token ]] && touch "$STATE/rerun" ;;
  "workflow run")
    [[ "$(cat "$STATE/dispatch-fails" 2>/dev/null)" == "$id" ]] && exit 1
    tagged && touch "$STATE/dispatched-$id"
    ;;
  "release create")
    [[ -e "$STATE/create-fails" ]] && exit 1
    tagged && touch "$STATE/published"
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
  cp "$ROOT/scripts/release/ship.sh" "$ROOT/scripts/release/common.sh" "$ROOT/scripts/release/user-notes.sh" "$ROOT/scripts/release/notes.sh" "$ROOT/scripts/release/unacquired.sh" "$WORK/scripts/release/"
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
  printf '#!/bin/bash\necho "$*" >>"%s/notify.log"\n[[ "$*" == *slot-pause* && -e "%s/old-app" ]] && exit 1\n[[ "$*" == *backlog.list* ]] && cat "%s/backlog.json" 2>/dev/null || true\n' "$STATE" "$STATE" "$STATE" >"$STATE/clubmate"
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
