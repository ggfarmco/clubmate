#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DEFAULT_APP="$ROOT/build/DerivedData/Build/Products/Debug/Clubmate Dev.app"

usage() {
  cat >&2 <<EOF
usage: $0 start [name] [app] [-- app args]   start an invisible test instance
       $0 cm [name] -- <cm args>             run the CLI against it
       $0 relaunch [name] [app] [-- app args] restart only its app (core and data stay), e.g. after a theme change
       $0 stop [name]                        quit it and remove its dirs
       $0 list                               running instances
name defaults to the current branch; app to the Debug build of this checkout
An instance that an agent session starts stops by itself after that session closes.
EOF
  exit 2
}

default_name() {
  git -C "$ROOT" rev-parse --abbrev-ref HEAD 2>/dev/null | tr '/A-Z' '-a-z' | tr -cd 'a-z0-9._-' | cut -c1-64
}

check_name() {
  [[ "$1" =~ ^[a-z0-9][a-z0-9._-]{0,63}$ && "$1" != *..* ]] || { echo "invalid instance name: $1" >&2; exit 2; }
}

dir_of() { echo "/tmp/clubmate-test-$1"; }

private_dir() {
  local dir="$1"
  [[ -d "$dir" && ! -L "$dir" && "$(stat -f %u "$dir")" == "$(id -u)" && "$(stat -f %Lp "$dir")" == 700 ]]
}

cli() {
  local dir="$1"; shift
  env -u CLUBMATE_AGENT_SESSION CLUBMATE_WORKSPACE_ID="$(cat "$dir/workspace" 2>/dev/null || true)" \
    CLUBMATE_STATE_DIR="$dir/state" CLUBMATE_RUNTIME_DIR="$dir/run" CLUBMATE_TEST_MODE=1 "$(cat "$dir/cli")" "$@"
}

alive() {
  local dir="$1"
  private_dir "$dir" && [[ -S "$dir/run/core.sock" && -f "$dir/cli" ]] && cli "$dir" core status >/dev/null 2>&1
}

app_pid() {
  local dir="$1"
  ps -E -axo pid=,command= | grep "/Contents/MacOS/Clubmate Dev .*CLUBMATE_RUNTIME_DIR=$dir/run" | grep -v grep | awk '{print $1}' || true
}

instance_pids() {
  local dir="$1"
  { ps -E -axo pid=,command= | grep "clubmate-session .*CLUBMATE_RUNTIME_DIR=$dir/run" || true
    ps -axo pid=,command= | grep -- "--listen $dir/run/" || true
    ps -E -axo pid=,command= | grep -E "(CLUBMATE_[A-Z_]*=| )$dir/(run|state|xdg)(/| |$)" || true
  } | { grep -v grep || true; } | awk '{print $1}' | sort -u | tr '\n' ' '
}

# The session comes from the parent processes: agents start instances under env -i.
owner_session() {
  local pid=$$ session
  while [[ "$pid" =~ ^[0-9]+$ && "$pid" -gt 1 ]]; do
    session="$(ps -E -ww -o command= -p "$pid" 2>/dev/null | tr ' ' '\n' | sed -n 's/^CLUBMATE_AGENT_SESSION=\(agt_[0-9a-f]*\)$/\1/p' | tail -1 || true)"
    if [[ -n "$session" ]]; then echo "$session"; return; fi
    pid="$(ps -o ppid= -p "$pid" | tr -d ' ' || true)"
  done
}

# The Agents plugin of the user's Clubmate reads owner ("<session> <token>") and writes owner-closed when that
# session closes, or names the next session in owner after a handoff (internal/runtime/testapps.go).
watch_owner() {
  local dir="$1" name="$2" session token
  session="$(owner_session)"
  [[ -n "$session" ]] || return 0
  token="$$.$(date +%s)"
  echo "$session $token" > "$dir/owner"
  # Its own process group and a clean environment: closing the session must not end the watcher.
  set -m
  env -i HOME="$HOME" USER="$USER" PATH="/usr/bin:/bin:/usr/sbin:/sbin" TMPDIR="${TMPDIR:-/tmp}" \
    nohup /bin/bash "$ROOT/scripts/test-app.sh" watch "$name" "$token" </dev/null >/dev/null 2>&1 &
  disown
  set +m
}

watch() {
  local name="$1" token="$2" dir current
  check_name "$name"
  dir="$(dir_of "$name")"
  cd /
  while sleep 5; do
    current="$(cat "$dir/owner" 2>/dev/null || true)"
    # Stopped, or started again under the same name: that instance has its own watcher.
    [[ "${current#* }" == "$token" ]] || return 0
    if [[ -e "$dir/owner-closed" ]]; then stop "$name"; return 0; fi
  done
}

kill_app() {
  local dir="$1" pids
  pids="$(app_pid "$dir")"
  if [[ -f "$dir/app.pid" ]]; then
    local saved; saved="$(cat "$dir/app.pid")"
    ps -p "$saved" -o command= 2>/dev/null | grep -q "/Contents/MacOS/Clubmate Dev" && pids="$pids $saved"
  fi
  [[ -n "${pids// /}" ]] && kill $pids 2>/dev/null || true
}

start() {
  local name="" app="$DEFAULT_APP"
  [[ $# -gt 0 && "$1" != "--" ]] && { name="$1"; shift; }
  [[ $# -gt 0 && "$1" != "--" ]] && { app="$1"; shift; }
  [[ $# -gt 0 && "$1" == "--" ]] && shift
  name="${name:-$(default_name)}"
  check_name "$name"
  [[ -d "$app" ]] || { echo "app not found: $app (run make app)" >&2; exit 1; }
  local dir; dir="$(dir_of "$name")"
  if alive "$dir"; then echo "instance $name is already running" >&2; exit 1; fi
  if [[ -e "$dir" || -L "$dir" ]]; then
    private_dir "$dir" || { echo "$dir exists and is not a private directory of $(id -un)" >&2; exit 1; }
    rm -rf "$dir"
  fi
  mkdir -m 700 "$dir"
  mkdir -p "$dir"/{state,run,xdg/config,xdg/data,xdg/state,xdg/cache}
  chmod 700 "$dir/run"
  echo "$app/Contents/Resources/bin/clubmate" > "$dir/cli"
  watch_owner "$dir" "$name"
  launch "$dir" "$app" "$@"
  for _ in $(seq 1 100); do
    if [[ ! -f "$dir/app.pid" ]]; then
      local pid; pid="$(app_pid "$dir")"
      if [[ -n "$pid" ]]; then echo "$pid" > "$dir/app.pid"; fi
    fi
    alive "$dir" && break
    if [[ -f "$dir/app.pid" ]] && ! ps -p "$(cat "$dir/app.pid")" >/dev/null 2>&1; then
      echo "instance $name: app exited before the core started (crash? see ~/Library/Logs/DiagnosticReports or run its binary under lldb)" >&2; exit 1
    fi
    sleep 0.2
  done
  alive "$dir" || { kill_app "$dir"; echo "instance $name: core did not start; app stopped" >&2; exit 1; }
  wait_ui "$dir"
  if [[ " $* " != *" --sdui-gallery "* ]]; then
    open_workspace "$dir"
  fi
  echo "instance $name"
  echo "export CLUBMATE_STATE_DIR=$dir/state CLUBMATE_RUNTIME_DIR=$dir/run"
  echo "snapshots: $0 cm $name -- ui snapshot --out $dir/snapshots"
}

launch() {
  local dir="$1" app="$2"; shift 2
  local envs=(
    --env CLUBMATE_TEST_MODE=1
    --env "CLUBMATE_STATE_DIR=$dir/state"
    --env "CLUBMATE_RUNTIME_DIR=$dir/run"
    --env "XDG_CONFIG_HOME=$dir/xdg/config"
    --env "XDG_DATA_HOME=$dir/xdg/data"
    --env "XDG_STATE_HOME=$dir/xdg/state"
    --env "XDG_CACHE_HOME=$dir/xdg/cache"
    --env "CLUBMATE_WIKI_DIR=$dir/wiki"
    --env "CLUBMATE_HOME_WORKSPACE_DIR=$dir/home"
  )
  local passthrough=()
  for v in $(env | grep -o '^CLUBMATE_AGENTS_[A-Z_]*\|^CLUBMATE_VOICE_[A-Z_]*\|^HF_HOME\|^UV_CACHE_DIR\|^FAKEAGENT_[A-Z_]*\|^CLUBMATE_TEST_START_HOLD\|^CLUBMATE_TEST_SLOT_HOLD\|^CLUBMATE_TEST_PROBES\|^CLUBMATE_TEST_SPEED_COST\|^CLUBMATE_RELAY_URL' || true); do passthrough+=(--env "$v=${!v}"); done
  [[ -n "${TEST_APP_REMOTE_LISTEN:-}" ]] && passthrough+=(--env "CLUBMATE_REMOTE_LISTEN=$TEST_APP_REMOTE_LISTEN")
  [[ -n "${TEST_APP_CLAUDE_DIR:-}" ]] && passthrough+=(--env "CLAUDE_CONFIG_DIR=$TEST_APP_CLAUDE_DIR")
  env -i HOME="$HOME" USER="$USER" LOGNAME="${LOGNAME:-$USER}" PATH="/usr/bin:/bin:/usr/sbin:/sbin" TMPDIR="${TMPDIR:-/tmp}" \
    open -n -g -j --stdout "$dir/app.log" --stderr "$dir/app.log" "${envs[@]}" ${passthrough[@]+"${passthrough[@]}"} "$app" --args -ApplePersistenceIgnoreState YES "$@"
}

wait_ui() {
  local dir="$1"
  for _ in $(seq 1 50); do
    cli "$dir" ui sections >/dev/null 2>&1 && break
    sleep 0.2
  done
}

wait_app() {
  local dir="$1"
  for _ in $(seq 1 100); do
    cli "$dir" ui snapshot --no-png --out "$dir/probe" >/dev/null 2>&1 && break
    sleep 0.2
  done
}

open_workspace() {
  local dir="$1" out=""
  for _ in $(seq 1 150); do
    out="$(cli "$dir" --json workspace open "$ROOT")"
    grep -q '"clients": [1-9]' <<<"$out" && break
    sleep 0.2
  done
  grep -q '"clients": [1-9]' <<<"$out" || { echo "$dir: the app did not connect to the core" >&2; exit 1; }
  sed -n 's/.*"id": "\(prj_[a-z0-9]*\)".*/\1/p' <<<"$out" > "$dir/workspace"
}

relaunch() {
  local name="" app=""
  [[ $# -gt 0 && "$1" != "--" ]] && { name="$1"; shift; }
  [[ $# -gt 0 && "$1" != "--" ]] && { app="$1"; shift; }
  [[ $# -gt 0 && "$1" == "--" ]] && shift
  name="${name:-$(default_name)}"
  check_name "$name"
  local dir; dir="$(dir_of "$name")"
  alive "$dir" || { echo "instance $name is not running" >&2; exit 1; }
  app="${app:-$(dirname "$(dirname "$(dirname "$(dirname "$(cat "$dir/cli")")")")")}"
  local old; old="$(cat "$dir/app.pid" 2>/dev/null || true)"
  kill_app "$dir"
  for _ in $(seq 1 50); do
    [[ -z "$(app_pid "$dir")" ]] && break
    sleep 0.2
  done
  [[ -z "$(app_pid "$dir")" ]] || { echo "instance $name: the old app did not quit" >&2; exit 1; }
  launch "$dir" "$app" "$@"
  local pid=""
  for _ in $(seq 1 100); do
    pid="$(app_pid "$dir")"
    [[ -n "$pid" && "$pid" != "$old" ]] && break
    pid=""
    sleep 0.2
  done
  [[ -n "$pid" ]] || { echo "instance $name: the app did not start again" >&2; exit 1; }
  echo "$pid" > "$dir/app.pid"
  wait_ui "$dir"
  wait_app "$dir"
  if [[ " $* " != *" --sdui-gallery "* ]]; then
    open_workspace "$dir"
  fi
  echo "relaunched $name: app pid $old -> $pid"
}

stop() {
  local name="${1:-$(default_name)}"
  check_name "$name"
  local dir; dir="$(dir_of "$name")"
  [[ -d "$dir" ]] || { echo "no instance $name" >&2; exit 1; }
  private_dir "$dir" || { echo "$dir is not a private directory of $(id -un); not touching it" >&2; exit 1; }
  kill_app "$dir"
  alive "$dir" && cli "$dir" core stop >/dev/null 2>&1 || true
  local sessions
  sessions="$(instance_pids "$dir")"
  [[ -n "$sessions" ]] && kill $sessions 2>/dev/null || true
  for _ in $(seq 1 25); do
    [[ -S "$dir/run/core.sock" || -n "$(instance_pids "$dir")" ]] || break
    sleep 0.2
  done
  sessions="$(instance_pids "$dir")"
  [[ -n "$sessions" ]] && kill -9 $sessions 2>/dev/null || true
  defaults delete "com.clubmate.app.dev.test.clubmate-test-$name" >/dev/null 2>&1 || true
  rm -rf "$dir"
  echo "stopped $name"
}

list() {
  for dir in /tmp/clubmate-test-*; do
    [[ -d "$dir" ]] || continue
    alive "$dir" && echo "${dir#/tmp/clubmate-test-}"
  done
}

cm() {
  local name=""
  [[ $# -gt 0 && "$1" != "--" ]] && { name="$1"; shift; }
  [[ $# -gt 0 && "$1" == "--" ]] && shift
  name="${name:-$(default_name)}"
  check_name "$name"
  local dir; dir="$(dir_of "$name")"
  alive "$dir" || { echo "instance $name is not running" >&2; exit 1; }
  cli "$dir" "$@"
}

[[ $# -ge 1 ]] || usage
cmd="$1"; shift
case "$cmd" in
  start) start "$@" ;;
  relaunch) relaunch "$@" ;;
  stop) stop "$@" ;;
  list) list ;;
  cm) cm "$@" ;;
  watch) watch "$@" ;;
  *) usage ;;
esac
