APP="$TREE/build/DerivedData/Build/Products/Debug/Clubmate Dev.app"
TDIR="/tmp/clubmate-test-$NAME"
FAKE="$DIR/fakeagent"
FAKE_SCRIPT="$DIR/fakeagent-script.json"
EXPECT=""

tapp() {
  env -i HOME="$HOME" USER="$USER" LOGNAME="${LOGNAME:-$USER}" PATH="/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin" TMPDIR="${TMPDIR:-/tmp}" \
    TEST_APP_CLAUDE_DIR="$DIR/raw/claude" CLUBMATE_AGENTS_COMMAND="$FAKE" FAKEAGENT_SCRIPT="$FAKE_SCRIPT" "$TREE/scripts/test-app.sh" "$@"
}

cm() {
  tapp cm "$NAME" -- "$@"
}

cm_as() {
  local session="$1"
  shift
  env -i HOME="$HOME" PATH="/usr/bin:/bin:/usr/sbin:/sbin" CLUBMATE_TEST_MODE=1 CLUBMATE_AGENT_SESSION="$session" CLUBMATE_WORKSPACE_ID="$(ws)" \
    CLUBMATE_STATE_DIR="$TDIR/state" CLUBMATE_RUNTIME_DIR="$TDIR/run" "$(cat "$TDIR/cli")" "$@"
}

ws() {
  cat "$TDIR/workspace"
}

open_view() {
  EXPECT="$1:$2"
  cm command run ui.focus section="$1" slot="$1.view/$2" >/dev/null
  sleep 2
}

focus_plugin() {
  EXPECT="$1:"
  cm command run ui.focus section="$1" ${2:+slot="$2"} >/dev/null
  sleep "${3:-1.5}"
}

select_in() {
  cm ui event --workspace "$(ws)" --slot "$1" --node "$2" --action "${4:-select}" --value "\"$3\"" >/dev/null
  sleep 1.5
}

snap() {
  local board="$1" size="${2:-1280x800}" kind="${3:-window}" out="$DIR/raw/$1" png main
  rm -rf "$out"
  mkdir -p "$out"
  if ! cm --json ui snapshot --workspace "$(ws)" --size "$size" --out "$out" > "$out/result.json" 2> "$out/err"; then
    skip "$board" "ui snapshot failed: $(tail -1 "$out/err")"
    return 1
  fi
  if [[ "$kind" == other ]]; then
    png="$(jq -r '[.windows[] | select(.kind != "window") | .png] | last // empty' "$out/result.json")"
  else
    png="$(jq -r --arg k "$kind" '[.windows[] | select(.kind == $k) | .png] | last // empty' "$out/result.json")"
  fi
  if [[ "$kind" == window && -n "$EXPECT" ]]; then
    main="$(jq -r '[.. | objects | select(.id? == "screen.main") | .label] | first // empty' "${png%.png}.json")"
    [[ "$main" == "$EXPECT"* ]] || { skip "$board" "the app shows $main, not $EXPECT"; return 1; }
  fi
  if [[ -z "$png" || ! -f "$png" ]]; then
    skip "$board" "no $kind window in the snapshot ($(jq -r '[.windows[].kind] | join(",")' "$out/result.json"))"
    return 1
  fi
  cp "$png" "$SHOTS/$board.png"
  shot "$board" "$SHOTS/$board.png"
}

relaunch() {
  local theme="$1"
  shift
  printf 'theme = %s\n' "$theme" > "$TDIR/state/ghostty.conf"
  tapp relaunch "$NAME" "$APP" -- "$@" >> "$LOGS/test-app.log" 2>&1 || { echo "relaunch with $theme failed: $(tail -1 "$LOGS/test-app.log")"; return 1; }
  sleep 3
}

json_field() {
  jq -r "$1 // empty" 2>/dev/null
}

seed() {
  local t ti pr st id
  while IFS='|' read -r ti pr st; do
    case "$st" in
      idea|todo) cm command run backlog.add title="$ti" priority="$pr" status="$st" >/dev/null || return 1 ;;
      *)
        id="$(cm --json command run backlog.add title="$ti" priority="$pr" status=todo | json_field .id)"
        [[ -n "$id" ]] || return 1
        if [[ "$st" == in_progress ]]; then
          cm command run backlog.claim id="$id" >/dev/null || return 1
        else
          cm command run backlog.update id="$id" status="$st" >/dev/null || return 1
        fi
        ;;
    esac
  done <<EOF
Rate-limit notifications per workspace|high|in_progress
Flaky switcher test on CI|high|todo
Docs: transcript folding on the phone|normal|todo
Inbox groups by workspace|normal|idea
Trim the release bundle|low|idea
Processes: sort by memory|normal|todo
Remove the old pairing code path|low|done
EOF
  cm command run cron.add name="Nightly dependency audit" command=agents.new cron="0 3 * * *" owner=none \
    args='{"title":"Dependency audit","prompt":"Audit go.mod and Package.resolved for outdated or vulnerable dependencies and open a backlog task per finding."}' >/dev/null || return 1
  cm command run cron.add name="Poll CI for main" command=backlog.list every=2h owner=none >/dev/null || return 1
  id="$(cm --json command run cron.add name="Weekly release notes" command=agents.new cron="0 9 * * 1" owner=none args='{"title":"Release notes","prompt":"Draft release notes"}' | json_field .id)"
  [[ -n "$id" ]] && cm command run cron.pause id="$id" >/dev/null
  cm command run triggers.add name="Review finished sessions" on=agents.turn match='{"status":"done"}' command=notify.post args='{"message":"{{payload.title}} finished"}' owner=none >/dev/null || return 1
  cm command run triggers.add name="Tidy done → release" on=event.tidy.done command=agents.new args='{"title":"Release","prompt":"Cut a release"}' owner=none >/dev/null || return 1
  cm command run terminals.new >/dev/null
  cm command run terminals.new >/dev/null
  cm notify "Build finished on main" >/dev/null
  cm notify "Nightly tidy merged 2 commits" >/dev/null
  for t in "Bump golang.org/x/net to v0.31" "Migrate the store to the new schema" "Port cron to the shared scheduler" "Fix flaky switcher test"; do
    id="$(cm --json agent spawn "$t" | json_field .session)"
    [[ "$t" == Migrate* ]] && MIGRATE="$id"
    sleep 2
  done
  mkdir -p "$TREE/.clubmate/graphs"
  cp "$TREE/plugins/agents/graphs/testdata/.clubmate/graphs/review-loop.json" "$TREE/.clubmate/graphs/"
  cm --json command run agents.graph-run graph=review-loop input="fix the flaky switcher test" > "$DIR/raw/graph-run.json" || return 1
  REVIEWER="$(json_field '.nodes[] | select(.id == "reviewer") | .session' < "$DIR/raw/graph-run.json")"
  GRAPH_TRIGGER="$(json_field '.edges[0].trigger' < "$DIR/raw/graph-run.json")"
  sleep 3
  RATE="$(cm --json agent spawn "Rate-limit notifications per workspace" | json_field .session)"
  sleep 8
  [[ -n "$RATE" && -n "$MIGRATE" && -n "$REVIEWER" && -n "$GRAPH_TRIGGER" ]] || { echo "seed: missing ids rate=$RATE migrate=$MIGRATE reviewer=$REVIEWER trigger=$GRAPH_TRIGGER"; return 1; }
}

close_pickers() {
  local nvim s
  nvim="$(find "$APP" -name nvim -type f -perm +111 | head -1)"
  [[ -n "$nvim" ]] || return 0
  for s in "$TDIR"/run/p/editor-nvim/*.sock; do
    [[ -S "$s" ]] || continue
    "$nvim" -i NONE --clean --headless --server "$s" --remote-expr 'luaeval("(function() for _,p in ipairs(Snacks.picker.get()) do p:close() end return 1 end)()")' >/dev/null 2>&1 || true
  done
}

click() {
  cm ui click "$1" --workspace "$(ws)" >/dev/null 2>&1
  sleep "${2:-1.5}"
}

press() {
  EXPECT=""
  cm ui key "$@" --workspace "$(ws)" >/dev/null
  sleep 1.5
}

agents_card() {
  focus_plugin agents agents.sidebar
  click "sessions#$RATE" 2
  cm ui present "card:$RATE/tool/e1" --workspace "$(ws)" >/dev/null
  sleep 1.5
}

terminal_pid() {
  cm --json ui dump --workspace "$(ws)" | jq -r '
    [.[] | select(.slot == "processes.main") | .. | objects | select(.id == "processes") | .props.rows[]] as $r
    | ([range(0; $r | length) | select($r[.].group == true and ($r[.].cells[0].text // "" | test("^Terminal")))] | last) as $i
    | if $i != null and $i + 1 < ($r | length) then $r[$i + 1].id else ([$r[] | select(.group != true) | .id] | last) end // empty'
}

present_snap() {
  local target="$1" board="$2" kind="$3"
  cm ui present "$target" --workspace "$(ws)" >/dev/null
  sleep 1.5
  snap "$board" 1280x800 "$kind"
  cm ui present "$target" --hide --workspace "$(ws)" >/dev/null 2>&1
  sleep 0.5
}

pass_dark() {
  any_wanted Agents-1280 Mac-AlwaysAllow x-Failed-Session-1280 Backlog-1280 Cron-1280 x-Triggers-1280 Graphs-1280 Processes-1280 x-Palette x-Switcher x-Inbox-popover || return 0
  relaunch "Kanagawa Wave" -AppleInterfaceStyle Dark || return 1
  if any_wanted Agents-1280 Mac-AlwaysAllow; then
    agents_card
    wanted Agents-1280 && snap Agents-1280
    if wanted Mac-AlwaysAllow; then
      cm ui key opt+2 --workspace "$(ws)" >/dev/null
      sleep 1.5
      snap Mac-AlwaysAllow 1280x800 other
      cm ui key esc --workspace "$(ws)" >/dev/null
      sleep 1
    fi
  fi
  if wanted x-Failed-Session-1280; then
    focus_plugin agents agents.sidebar
    click "sessions#$MIGRATE" 2
    snap x-Failed-Session-1280
  fi
  if wanted Backlog-1280; then
    focus_plugin backlog backlog.sidebar
    click "tasks#2" 2
    snap Backlog-1280
  fi
  if wanted Cron-1280; then
    focus_plugin cron
    snap Cron-1280
  fi
  if wanted x-Triggers-1280; then
    focus_plugin triggers triggers.sidebar
    select_in triggers.sidebar triggers "$GRAPH_TRIGGER"
    click "triggers#$GRAPH_TRIGGER" 2
    snap x-Triggers-1280
  fi
  if wanted Graphs-1280; then
    open_view agents page/graph:review-loop
    snap Graphs-1280
  fi
  if wanted Processes-1280; then
    focus_plugin processes "" 2.5
    snap Processes-1280
  fi
  focus_plugin agents
  wanted x-Palette && present_snap palette x-Palette window
  wanted x-Switcher && present_snap switcher x-Switcher window
  wanted x-Inbox-popover && present_snap inbox x-Inbox-popover other
  return 0
}

pass_screens() {
  any_wanted NT-Agents-1280 NT-Neovim-1280 NT-Hidden-1280 NT-Terminals-1280 || return 0
  relaunch "Kanagawa Wave" -AppleInterfaceStyle Dark || return 1
  focus_plugin agents agents.sidebar
  click "sessions#$RATE" 2
  wanted NT-Agents-1280 && snap NT-Agents-1280
  cm ui snapshot --workspace "$(ws)" --size 1280x800 --out "$DIR/raw/size" >/dev/null
  press cmd+j
  sleep 5
  close_pickers
  cm command run editor-nvim.open path="$TREE/internal/notify/notify.go" line=40 >/dev/null
  sleep 2
  wanted NT-Neovim-1280 && snap NT-Neovim-1280
  if wanted NT-Hidden-1280; then
    press ctrl+cmd+s
    sleep 1
    snap NT-Hidden-1280
    press ctrl+cmd+s
  fi
  if wanted NT-Terminals-1280; then
    press cmd+opt+t
    sleep 3
    snap NT-Terminals-1280
  fi
  return 0
}

pass_light() {
  local pid
  any_wanted NT-Narrow-800 Agents-640 Backlog-640 Triggers-640 Graphs-640 Processes-640 x-Approval-Sheet || return 0
  relaunch "Catppuccin Latte" -NSRequiresAquaSystemAppearance YES || return 1
  if wanted NT-Narrow-800; then
    focus_plugin agents agents.sidebar
    click "sessions#$RATE" 2
    press cmd+j
    sleep 5
    close_pickers
    snap NT-Narrow-800 800x800
  fi
  if wanted Agents-640; then
    agents_card
    snap Agents-640 640x800
  fi
  if wanted Backlog-640; then
    focus_plugin backlog backlog.sidebar
    click "tasks#2" 2
    snap Backlog-640 640x800
  fi
  if wanted Triggers-640; then
    focus_plugin triggers triggers.sidebar
    select_in triggers.sidebar triggers "$GRAPH_TRIGGER"
    click "triggers#$GRAPH_TRIGGER" 2
    snap Triggers-640 640x800
  fi
  if wanted Graphs-640; then
    open_view agents page/graph:review-loop
    snap Graphs-640 640x800
  fi
  if wanted Processes-640; then
    focus_plugin processes "" 2.5
    pid="$(terminal_pid)"
    [[ -n "$pid" ]] && select_in processes.main processes "$pid" select-pid
    snap Processes-640 640x800
  fi
  if wanted x-Approval-Sheet; then
    focus_plugin agents
    present_snap approval x-Approval-Sheet other
  fi
  return 0
}

boards_of() {
  jq -r --arg s "$1" '.shots[] | select(.device == "mac" and .screen == $s) | .id' "$CATALOG"
}

settings_page() {
  local board="$1" page="$2"
  wanted "$board" || return 0
  cm ui click "settings.sidebar.$page" --workspace "$(ws)" >/dev/null 2>&1
  sleep 1.5
  snap "$board" 1280x800 settings
}

pass_settings() {
  any_wanted Mac-Settings-Remote x-Title-Dot-1280 $(boards_of Settings) || return 0
  relaunch "Kanagawa Wave" -NSRequiresAquaSystemAppearance YES --settings-tab phone --remote-fixture || return 1
  focus_plugin agents
  cm ui present settings --workspace "$(ws)" >/dev/null
  sleep 2
  settings_page Mac-Settings-Remote phone
  settings_page Settings-This-Mac thisMac
  settings_page Settings-Agents agents
  settings_page Settings-Voice voice
  settings_page Settings-Code code
  settings_page Settings-Text text
  settings_page Settings-Awake awake
  settings_page Settings-Secrets secrets
  settings_page Settings-Privacy privacy
  settings_page Settings-Shortcuts shortcuts
  settings_page Settings-Plugins plugins
  cm ui present settings --hide --workspace "$(ws)" >/dev/null 2>&1
  if wanted x-Title-Dot-1280; then
    relaunch "Kanagawa Wave" -AppleInterfaceStyle Dark --remote-fixture || return 1
    focus_plugin agents agents.sidebar
    snap x-Title-Dot-1280
  fi
  return 0
}

factory_page() {
  local board="$1" page="$2" size="${3:-1280x800}"
  wanted "$board" || return 0
  cm command run factory.reveal page="$page" >/dev/null || { skip "$board" "factory.reveal $page failed"; return 0; }
  open_view factory "page/$page"
  snap "$board" "$size"
}

seed_factory() {
  local repo="$DIR/raw/shop" id name role title step steps session
  rm -rf "$repo"
  git init -q -b main "$repo" && git -C "$repo" -c user.name=Test -c user.email=test@example.com commit -q --allow-empty -m "Start" || return 1
  cm workspace add-folder "$(ws)" "$repo" >/dev/null || return 1
  FACTORY="$(cm --json command run factory.board-new template=development title="Web shop" repo="$repo" base=main | json_field .id)"
  [[ -n "$FACTORY" ]] || return 1
  while IFS='|' read -r name role; do
    id="$(cm --json command run factory.agent-write --args "{\"name\":\"$name\",\"roles\":[\"$role\"]}" | json_field .id)"
    [[ -n "$id" ]] || return 1
    cm command run factory.fill board="$FACTORY" role="$(tr A-Z a-z <<<"$role")" filler="agent:$id" >/dev/null || return 1
    [[ "$role" == Developer ]] && FACTORY_AGENT="$id"
  done <<EOF
Ana|Analyst
Archie|Architect
Devi|Developer
Sam|Security
EOF
  cm command run factory.fill board="$FACTORY" role=qa filler=user:local >/dev/null || return 1
  steps="$(cm --json command run factory.board board="$FACTORY" | jq -c '{board: .id, steps: [.steps[] | {id, title, role, column, kind, code}
    + (if .id == "architect" then {gateDecider: "user:local", gateWhen: ["architecture"], gateAfter: "60m", gateTo: "model:fable"} elif .id == "merge" then {gateDecider: "user:local", gateFinal: true} else {} end)
    | with_entries(select(.value != null))]}')"
  cm command run factory.board-write --args "$steps" >/dev/null || return 1
  while IFS='|' read -r title step; do
    id="$(cm --json command run factory.card-add board="$FACTORY" title="$title" text="$title. Keep the change small and cover it with a test." | json_field .id)"
    [[ -n "$id" ]] || return 1
    [[ "$step" == analyst ]] || cm command run factory.move card="$id" step="$step" >/dev/null || return 1
    [[ "$step" == security ]] && FACTORY_CARD="$id"
  done <<EOF
Gift cards at the checkout|analyst
Search shows sold-out items|architect
Remember the delivery address|dev
Retry a failed card payment|dev
Order history on the phone|qa
Limit the login attempts|security
Faster product pages|done
Fix the VAT line on the invoice|done
EOF
  cm command run factory.board-on board="$FACTORY" >/dev/null || return 1
  for _ in $(seq 1 30); do
    session="$(cm --json command run agents.sessions | jq -r --arg card "$FACTORY_CARD" '[.. | objects | select(.card?.id? == $card and .card.step == "security") | .id] | first // empty')"
    [[ -n "$session" ]] && cm_as "$session" command run factory.step-done card="$FACTORY_CARD" next=merge notes="Five wrong passwords lock the login for ten minutes. The tests cover the lock and the reset." >/dev/null 2>&1 && break
    sleep 1
  done
  sleep 3
  [[ -n "$FACTORY_AGENT" && -n "$FACTORY_CARD" ]]
}

pass_factory() {
  any_wanted $(boards_of Factory) || return 0
  relaunch "Kanagawa Wave" -AppleInterfaceStyle Dark || return 1
  seed_factory || return 1
  factory_page Factory-Needs needs
  factory_page Factory-Board "board:$FACTORY"
  factory_page Factory-Card "card:$FACTORY_CARD"
  factory_page Factory-Gate "gate:$FACTORY:merge"
  factory_page Factory-Team "team:$FACTORY"
  factory_page Factory-Workflow "howto:$FACTORY"
  factory_page Factory-Journal "journal:$FACTORY"
  factory_page Factory-Agent "agent:$FACTORY_AGENT"
  factory_page Factory-Idea idea
  factory_page Factory-Mine mine
  if any_wanted Factory-Board-Light Factory-Board-Narrow Factory-Card-Narrow; then
    relaunch "Catppuccin Latte" -NSRequiresAquaSystemAppearance YES || return 1
    factory_page Factory-Board-Light "board:$FACTORY"
    factory_page Factory-Board-Narrow "board:$FACTORY" 800x800
    factory_page Factory-Card-Narrow "card:$FACTORY_CARD" 800x800
  fi
  return 0
}

seed_plugins() {
  local page title
  while IFS='|' read -r page title; do
    cm command run wiki.write page="$page" summary=seed content="# $title

One worker lands at a time. The queue holds the rest in the order they asked.

## Steps

1. Run the tests in the worktree.
2. Ask for the landing with one commit message.
3. Read the verdict of the gate.

| State | What it means |
| --- | --- |
| waiting | another landing runs |
| landed | the commit is in main |

> A landing that fails leaves main as it was.
" >/dev/null || return 1
  done <<EOF
guides/deploy.md|How a deploy goes
guides/on-call.md|On call
decisions/one-landing-queue.md|One landing queue
EOF
  mkdir -p "$DIR/raw/claude"
  cat > "$DIR/raw/claude/settings.json" <<'EOF'
{"hooks": {
  "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "./scripts/check-command.sh", "timeout": 10}]}],
  "PostToolUse": [{"matcher": "Edit|Write", "hooks": [{"type": "command", "command": "gofmt -w ."}]}],
  "Stop": [{"hooks": [{"type": "prompt", "prompt": "Did the tests run after the last change?"}]}]
}}
EOF
}

pass_plugins() {
  any_wanted Wiki-1280 Hooks-1280 || return 0
  relaunch "Kanagawa Wave" -AppleInterfaceStyle Dark || return 1
  seed_plugins || return 1
  if wanted Wiki-1280; then
    focus_plugin wiki wiki.sidebar 2.5
    open_view wiki "page/$(basename "$(main_checkout)")/guides/deploy.md"
    snap Wiki-1280
  fi
  if wanted Hooks-1280; then
    focus_plugin hooks "" 2.5
    snap Hooks-1280
  fi
  return 0
}

pass_elements() {
  local board
  EXPECT=""
  for board in $(boards_of Elements); do
    wanted "$board" || continue
    relaunch "Kanagawa Wave" -NSTreatUnknownArgumentsAsOpen NO -AppleInterfaceStyle Dark --sdui-gallery --sdui-gallery-only "${board#E-}" || { skip "$board" "relaunch failed"; continue; }
    snap "$board" 1000x760
  done
  return 0
}

stop_instance() {
  [[ -d "$TDIR" ]] && tapp stop "$NAME" >> "$LOGS/test-app.log" 2>&1
  return 0
}

mac_fail() {
  local b
  echo "mac capture failed: $*"
  for b in $MAC; do
    grep -q "^$b	" "$DIR/shot.lst" "$DIR/skip.lst" 2>/dev/null || skip "$b" "mac capture failed: $*"
  done
  stop_instance
  return 1
}

capture_mac() {
  echo "make app in $TREE (log $LOGS/make-app.log)"
  if ! (cd "$TREE" && make app) > "$LOGS/make-app.log" 2>&1; then
    tail -20 "$LOGS/make-app.log"
    mac_fail "make app failed"
    return 1
  fi
  [[ -d "$APP" ]] || { mac_fail "make app built no $APP"; return 1; }
  (cd "$TREE" && go build -o "$FAKE" ./plugins/agents/internal/fakeagent) > "$LOGS/fakeagent.log" 2>&1 || { mac_fail "building the fake agent failed"; return 1; }
  sed -E "s#\"/[^\"]+/((internal|plugins|client|pkg|cmd|docs|scripts)/[^\"]*)\"#\"$TREE/\\1\"#g" "$TREE/design/system/check/mac/fakeagent-script.json" > "$FAKE_SCRIPT" || { mac_fail "rewriting the fake agent script failed"; return 1; }
  [[ ! -d "$TDIR" ]] || stop_instance
  trap stop_instance EXIT
  tapp start "$NAME" "$APP" >> "$LOGS/test-app.log" 2>&1 || { mac_fail "test instance $NAME did not start: $(tail -1 "$LOGS/test-app.log")"; return 1; }
  seed >> "$LOGS/seed.log" 2>&1 || { mac_fail "seeding failed: $(tail -1 "$LOGS/seed.log")"; return 1; }
  local pass
  for pass in pass_dark pass_light pass_settings pass_screens pass_plugins pass_factory pass_elements; do
    "$pass" || echo "$pass failed: its other shots are skipped"
  done
  stop_instance
  trap - EXIT
  local b
  for b in $MAC; do
    grep -q "^$b	" "$DIR/shot.lst" "$DIR/skip.lst" || skip "$b" "not captured"
  done
  return 0
}
