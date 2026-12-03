#!/usr/bin/env bash
set -uo pipefail

usage() {
  cat >&2 <<EOF
usage: $0 [step ...]
steps: build start seed mac phone demo stop compose (default: all of them in this order)
Real Mate dark shots for the GitHub page: a test instance with a fake agent, a scratch
clone of this repo as the workspace, and the Companion in a simulator paired with that instance.
Raw shots go to build/github-shots/raw; the compose step (compose.py) writes the .github files.
EOF
  exit 2
}

DIR="$(cd "$(dirname "$0")" && pwd)"
TREE="$(cd "$DIR/../../.." && pwd)"
OUT="$TREE/build/github-shots"
RAW="$OUT/raw"
NAME=gh-shots
TDIR="/tmp/clubmate-test-$NAME"
APP="$TREE/build/DerivedData/Build/Products/Debug/Clubmate Dev.app"
WS="$OUT/ws/clubmate"
SIM=cm-gh-shots
SIM_ROW=cm-gh-shots-row
ROW=960x600
ASK_SCROLL=40
FONT="Atkinson Hyperlegible Next"
STATE="$OUT/state.env"
LOG="$OUT/log"

fail() {
  echo "shoot.sh: $*" >&2
  exit 1
}

save() {
  printf '%s=%q\n' "$1" "$2" >> "$STATE"
  printf -v "$1" '%s' "$2"
}

[[ -f "$STATE" ]] && source "$STATE"

tapp() {
  env -i HOME="$HOME" USER="$USER" LOGNAME="${LOGNAME:-$USER}" PATH="/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin" TMPDIR="${TMPDIR:-/tmp}" \
    CLUBMATE_AGENTS_COMMAND="$OUT/fakeagent" FAKEAGENT_SCRIPT="$OUT/fakeagent.json" FAKEAGENT_LOG="$OUT/fakeagent.log" \
    TEST_APP_REMOTE_LISTEN="127.0.0.1:${PORT:-47699}" "$TREE/scripts/test-app.sh" "$@"
}

cm() {
  tapp cm "$NAME" -- "$@"
}

id_of() {
  jq -r "$1 // empty"
}

ws() {
  cat "$TDIR/workspace"
}

wait_for() {
  local what="$1" tries="$2"
  shift 2
  for _ in $(seq 1 "$tries"); do
    "$@" >/dev/null 2>&1 && return 0
    sleep 0.5
  done
  fail "timed out waiting for $what"
}

aside_answered() {
  cm --json command run agents.sessions session="$1" | jq -e '.[0].aside.state == "open" and .[0].turns >= 1'
}

needs_you() {
  cm --json command run agents.sessions session="$1" | jq -e '.[0].needsYou == true'
}

focus() {
  cm command run ui.focus section="$1" ${2:+slot="$2"} >/dev/null
  sleep "${3:-1.5}"
}

select_in() {
  cm ui event --workspace "$(ws)" --slot "$1" --node "$2" --action "${4:-select}" --value "\"$3\"" >/dev/null || fail "selecting $3 in $1 failed"
  sleep 1.5
}

snap() {
  local name="$1" size="${2:-1280x800}" kind="${3:-window}" dir="$OUT/snap/$1" png
  rm -rf "$dir"
  mkdir -p "$dir/prime" "$RAW"
  [[ "$name" == ask-doc ]] || { cm --json ui snapshot --workspace "$(ws)" --size "$size" --out "$dir/prime" >/dev/null 2>&1; sleep 2; }
  cm --json ui snapshot --workspace "$(ws)" --size "$size" --out "$dir" > "$dir/result.json" || fail "snapshot $name failed"
  png="$(jq -r --arg k "$kind" '[.windows[] | select(.kind == $k) | .png] | last // empty' "$dir/result.json")"
  [[ -n "$png" && -f "$png" ]] || fail "snapshot $name has no $kind window"
  cp "$png" "$RAW/mac-$name.png"
  echo "shot mac-$name $(magick identify -quiet -format '%wx%h' "$RAW/mac-$name.png")"
}

step_build() {
  mkdir -p "$LOG"
  (cd "$TREE" && make app) > "$LOG/make-app.log" 2>&1 || fail "make app failed: $LOG/make-app.log"
  (cd "$TREE" && make companion) > "$LOG/make-companion.log" 2>&1 || fail "make companion failed: $LOG/make-companion.log"
}

step_start() {
  [[ -d "$APP" ]] || fail "no $APP: run the build step"
  [[ -d "$TDIR" ]] && tapp stop "$NAME" >/dev/null 2>&1
  rm -rf "$OUT/ws" "$OUT/snap" "$RAW" "$STATE" "$OUT"/*.log "$OUT/go-verdict"
  mkdir -p "$OUT/ws" "$RAW" "$LOG"
  (cd "$TREE" && go build -o "$OUT/fakeagent" ./plugins/agents/internal/fakeagent) || fail "building the fake agent failed"
  git clone -q --shared --branch main "$(git -C "$TREE" rev-parse --git-common-dir)" "$WS" || fail "cloning $TREE failed"
  git -C "$WS" remote remove origin
  git -C "$WS" config user.name "Clubmate demo"
  git -C "$WS" config user.email demo@example.com
  local cli="$APP/Contents/Resources/bin/clubmate"
  sed -e "s#__CLI__#$cli#g" -e "s#__OUT__#$OUT#g" -e "s#__DIR__#$DIR#g" -e "s#__WT__#$WS/.worktrees/feat/notify-rate-limit#g" \
    "$DIR/fakeagent.json" > "$OUT/fakeagent.json" || fail "writing the fake agent script failed"
  save PORT "$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')"
  tapp start "$NAME" "$APP" -- -AppleInterfaceStyle Dark -interfaceFontFamily "$FONT" > "$LOG/start.log" 2>&1 || fail "test instance did not start: $(tail -1 "$LOG/start.log")"
  local id
  id="$(cm --json workspace open "$WS" | id_of .id)"
  [[ -n "$id" ]] || fail "opening $WS failed"
  echo "$id" > "$TDIR/workspace"
  save WSID "$id"
  echo "instance $NAME, workspace $id, remote port $PORT"
}

step_seed() {
  local id t ti pr st
  [[ -n "${WSID:-}" ]] || fail "no instance: run the start step"
  cm workspace remove "$(cm --json workspace list | jq -r --arg w "$WSID" '.[] | select(.id != $w and .name != "Home") | .id' | head -1)" --yes >/dev/null 2>&1
  GATE="$(cm --json command run agents.gate-add repo="$WS" into=default graph=opus-review | id_of .id)"
  [[ -n "$GATE" ]] || fail "gate-add failed"
  save GATE "$GATE"
  while IFS='|' read -r ti pr st; do
    id="$(cm --json command run backlog.add title="$ti" priority="$pr" status=todo | id_of .id)"
    [[ -n "$id" ]] || fail "backlog.add $ti failed"
    case "$st" in
      todo) ;;
      *) cm command run backlog.update id="$id" status="$st" >/dev/null ;;
    esac
  done <<EOF
Rate-limit notifications per workspace|high|todo
Flaky switcher test on CI|high|todo
Docs: transcript folding on the phone|normal|todo
Inbox groups by workspace|normal|idea
Trim the release bundle|low|idea
Processes: sort by memory|normal|todo
Remove the old pairing code path|low|done
EOF
  id="$(cm --json command run backlog.list | jq -r '[(if type == "array" then . else .tasks end)[] | select(.title | startswith("Flaky")) | .id] | first // empty')"
  [[ -n "$id" ]] || fail "no Flaky task"
  cm command run backlog.update id="$id" note="Reproduced: 3 failures in 50 runs." \
    description=$'The test reads the list before the filter settles.\n\nDone when 200 runs pass on CI.' >/dev/null
  cm command run backlog.claim id="$id" >/dev/null || fail "claiming the Flaky task failed"
  save FLAKY "$id"
  BRIEF_JOB="$(cm --json command run cron.add name="Morning brief" command=agents.new cron="0 8 * * *" owner=none \
    args='{"title":"Morning brief","prompt":"Brief me: what landed since yesterday, what failed overnight, what needs me today."}' | id_of .id)"
  [[ -n "$BRIEF_JOB" ]] || fail "cron.add Morning brief failed"
  save BRIEF_JOB "$BRIEF_JOB"
  cm command run cron.add name="Nightly dependency audit" command=agents.new cron="0 3 * * *" owner=none \
    args='{"title":"Dependency audit","prompt":"Audit go.mod and Package.resolved for outdated or vulnerable dependencies and open a backlog task per finding."}' >/dev/null
  cm command run cron.add name="Poll CI for main" command=backlog.list every=2h owner=none >/dev/null
  id="$(cm --json command run cron.add name="Weekly release notes" command=agents.new cron="0 9 * * 1" owner=none args='{"title":"Release notes","prompt":"Draft release notes"}' | id_of .id)"
  [[ -n "$id" ]] && cm command run cron.pause id="$id" >/dev/null
  cm command run triggers.add name="Review finished sessions" on=agents.turn match='{"status":"done"}' command=notify.post args='{"message":"A session finished its turn"}' owner=none >/dev/null
  cm command run triggers.add name="Tidy done → release" on=event.tidy.done command=agents.new args='{"title":"Release","prompt":"Cut a release"}' owner=none >/dev/null
  cm command run wiki.write page=notify/limits.md summary="Notification limits" \
    content=$'# Notification limits\n\nEach workspace can post **10 notifications a minute**. Posts over the limit fold into one "N more" notification at the end of the window. Questions and permission requests never count.\n\n| Limit | Value |\n|---|---|\n| Per workspace | 10 a minute |\n| All workspaces | 60 a minute |\n\nThe limiter lives in `internal/notify/notify.go` (`Limiter.Allow`).\n' >/dev/null
  cm command run wiki.write page=release/checklist.md summary="Release checklist" \
    content=$'# Release checklist\n\nThe nightly graph runs these steps; you can also run them by hand.\n\n1. `make test` is green on main.\n2. Bump the version in `VERSION`.\n3. Tag `vX.Y.Z` and push; CI builds and notarizes.\n4. Check the Sparkle feed and the Homebrew cask.\n\n## If a release fails\n\n| Symptom | Fix |\n|---|---|\n| Notarization times out | Run the job again; the tag stays |\n| The cask lags behind | Bump the cask by hand |\n' >/dev/null
  mkdir -p "$WS/.clubmate/graphs"
  cp "$TREE/plugins/agents/graphs/testdata/.clubmate/graphs/review-loop.json" "$WS/.clubmate/graphs/"
  cm --json command run agents.graph-run graph=review-loop input="fix the flaky switcher test" > "$OUT/graph-run.json" || fail "graph-run failed"
  cm --json command run agents.new prompt="Bump golang.org/x/net to v0.31" background=true >/dev/null
  sleep 2
  PORTCRON="$(cm --json command run agents.new prompt="Port cron to the shared scheduler" background=true | id_of .session)"
  [[ -n "$PORTCRON" ]] || fail "agents.new Port cron failed"
  save PORTCRON "$PORTCRON"
  sleep 2
  cm command run cron.run id="$BRIEF_JOB" >/dev/null
  sleep 4
  RATE="$(cm --json command run agents.new prompt="Rate-limit notifications per workspace" branch=feat/notify-rate-limit finish=merge | id_of .session)"
  [[ -n "$RATE" ]] || fail "agents.new Rate-limit failed"
  save RATE "$RATE"
  wait_for "the Rate-limit ask doc" 60 needs_you "$RATE"
  BRIEF="$(cm --json command run agents.sessions | jq -r '[(if type == "array" then . else .sessions end)[] | select(.title == "Morning brief") | .id] | first // empty')"
  [[ -n "$BRIEF" ]] || fail "no Morning brief session"
  save BRIEF "$BRIEF"
  echo "seeded: rate $RATE, brief $BRIEF"
}

phone_test() {
  local pass="$1" sim="$2" device="$3" udid link
  shift 3
  udid="$("$TREE/scripts/sim.sh" up "$sim" "$device" | tail -1)"
  [[ "$udid" =~ ^[0-9A-F-]{36}$ ]] || fail "simulator $sim did not boot"
  xcrun simctl ui "$udid" appearance dark
  xcrun simctl status_bar "$udid" override --time 9:41 --batteryState discharging --batteryLevel 100 --cellularBars 4 --wifiBars 3 --operatorName ""
  link="$(cm --json command run remote.pair | id_of .link)"
  [[ -n "$link" ]] || fail "remote.pair gave no link"
  (cd "$TREE/client" && xcodegen generate --spec companion.yml >/dev/null) || fail "xcodegen failed"
  (cd "$TREE/client" && env TEST_RUNNER_GITHUB_SHOTS="$RAW" TEST_RUNNER_GITHUB_PAIR="$link" TEST_RUNNER_GITHUB_WORKSPACE="$WSID" \
    TEST_RUNNER_GITHUB_SESSION_TITLE="Rate-limit notifications per workspace" "$@" \
    xcodebuild test -project Companion.xcodeproj -scheme Companion -destination "id=$udid" -parallel-testing-enabled NO \
    -configuration Debug -derivedDataPath ../build/CompanionDerivedData CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual \
    -only-testing:CompanionUITests/GitHubShotsUITests) > "$LOG/phone-$pass.log" 2>&1 || fail "phone shots failed: $LOG/phone-$pass.log"
  xcrun simctl uninstall "$udid" com.clubmate.companion >/dev/null 2>&1
  "$TREE/scripts/sim.sh" down "$sim" >/dev/null 2>&1
}

session_exists() {
  cm --json command run agents.sessions session="$1" | jq -e 'length > 0' >/dev/null
}

require_session() {
  session_exists "$1" || fail "session $1 is gone (the phone step deletes the Port cron and Bump sessions): run start seed again"
}

trim_sessions() {
  local id
  for id in $(cm --json command run agents.sessions | jq -r '(if type == "array" then . else .sessions end)[] | select(.title == "Port cron to the shared scheduler" or .title == "Bump golang.org/x/net to v0.31") | .id'); do
    cm command run agents.delete session="$id" >/dev/null || fail "deleting session $id failed"
  done
}

step_phone() {
  [[ -n "${RATE:-}" ]] || fail "not seeded: run the seed step"
  require_session "$PORTCRON"
  phone_test demo "$SIM" "iPhone 18 Pro"
  trim_sessions
  phone_test row "$SIM_ROW" "iPhone 18 Pro Max" TEST_RUNNER_GITHUB_ROW=1
  phone_test answer "$SIM" "iPhone 18 Pro" TEST_RUNNER_GITHUB_ANSWER=1
  ls "$RAW"/phone-*.png "$RAW"/readme-phone-*.png
}

has_file() {
  [[ -s "$1" ]]
}

open_session() {
  local id="${1#ask:}"
  id="${id%%/*}"
  [[ "$id" != agt_* ]] || require_session "$id"
  focus agents "" 1
  select_in agents.sidebar sessions "$1"
}

open_gate() {
  focus agents "" 1
  select_in agents.sidebar sessions "gate:$GATE"
}

aside_on() {
  local session="$1" quote="$2" text="$3" entry aside
  entry="$(cm --json command run agents.transcript session="$session" | jq -r '[.entries[] | select(.kind == "agent") | .id] | last // empty')"
  [[ -n "$entry" ]] || fail "session $session has no agent message"
  aside="$(cm --json command run agents.aside session="$session" anchor="[{\"key\":\"message\",\"value\":\"$entry\"},{\"key\":\"quote\",\"value\":\"$quote\"}]" | id_of .session)"
  [[ -n "$aside" ]] || fail "agents.aside on $session failed"
  cm command run agents.prompt session="$aside" text="$text" >/dev/null
  wait_for "the aside's answer" 60 aside_answered "$aside"
}

step_mac() {
  [[ -n "${RATE:-}" ]] || fail "not seeded: run the seed step"
  cm command run agents.ask-doc-event session="$RATE" request=ask-1 event='{"op":"pick","q":"limit","value":"1"}' >/dev/null
  cm command run agents.ask-doc-event session="$RATE" request=ask-1 event='{"op":"pick","q":"over","value":"1"}' >/dev/null
  aside_on "$BRIEF" "Dependency audit failed" "Why did the audit fail? Is one bump enough?"
  aside_on "$RATE" "Three numbers decide how the limiter behaves" "Why 10 a minute and not 20?"

  open_session "$BRIEF"
  cm ui key 'cmd+]' --workspace "$(ws)" >/dev/null
  sleep 2
  cm ui key 'cmd+shift+\' --workspace "$(ws)" >/dev/null
  sleep 2
  snap aside "$ROW"

  open_session "$PORTCRON"
  snap agents "$ROW"

  open_session "ask:$RATE/ask-1"
  cm ui snapshot --workspace "$(ws)" --size "$ROW" --out "$OUT/snap/ask-size" >/dev/null 2>&1
  sleep 2
  cm ui scroll "ask:$RATE/ask-1" --dy "$ASK_SCROLL" --workspace "$(ws)" >/dev/null
  sleep 3
  snap ask-doc "$ROW"

  open_session "run:$(jq -r .id "$OUT/graph-run.json")"
  snap graph "$ROW"

  focus backlog
  select_in backlog.sidebar tasks "$FLAKY"
  snap backlog "$ROW"

  focus cron
  select_in cron.sidebar jobs "$BRIEF_JOB"
  snap cron "$ROW"

  focus triggers
  snap triggers "$ROW"

  focus wiki
  select_in wiki.sidebar pages clubmate/release/checklist.md
  snap wiki "$ROW"

  open_session "$RATE"
  cm ui key 'cmd+[' --workspace "$(ws)" >/dev/null
  sleep 2
  cm ui key 'cmd+]' --workspace "$(ws)" >/dev/null
  sleep 2
  snap hero 1280x800
}

step_demo() {
  [[ -n "${RATE:-}" ]] || fail "not seeded: run the seed step"
  wait_for "the land review" 60 has_file "$OUT/land-1.log"
  sleep 3
  open_session "$RATE"
  snap demo-reviewing 1280x800
  open_gate
  snap gate-reviewing 1280x800
  touch "$OUT/go-verdict"
  wait_for "the landing" 120 has_file "$OUT/land-2.log"
  sleep 4
  git -C "$WS" log --oneline -1
  open_gate
  snap gate 1280x800
  snap gate-row "$ROW"
}

step_stop() {
  tapp stop "$NAME" >/dev/null 2>&1
  "$TREE/scripts/sim.sh" down "$SIM" >/dev/null 2>&1
  "$TREE/scripts/sim.sh" down "$SIM_ROW" >/dev/null 2>&1
  return 0
}

step_compose() {
  python3 "$DIR/compose.py"
}

steps=("$@")
[[ ${#steps[@]} -gt 0 ]] || steps=(build start seed mac phone demo stop compose)
for s in "${steps[@]}"; do
  declare -F "step_$s" >/dev/null || usage
done
for s in "${steps[@]}"; do
  echo "== $s"
  "step_$s"
done
