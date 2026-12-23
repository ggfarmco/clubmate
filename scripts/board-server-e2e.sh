#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<EOF
usage: $0 [test name]
Builds the board server for Linux, runs it in a container, starts the Clubmate
core of an owner and of a guest with fake agents, and prints one line for each
check. Needs Docker; with colima it starts colima and stops it again when no
other container runs.
BOARD_E2E_REAL_STATE=<state folder> BOARD_E2E_REAL="--from-ws <id> --board <id>"
also takes a copy of a real board (scripts/board-copy.py, read only on the
source) to the server and back.
EOF
  exit 2
}
[[ "${1:-}" == -* ]] && usage

cd "$(dirname "$0")/.."
ROOT="$PWD"
OUT="$ROOT/build/board-e2e/run"
NAME="cm-board-e2e-$$"
for v in $(env | grep -o '^CLUBMATE_[A-Z_]*\|^FAKEAGENT_[A-Z_]*' || true); do unset "$v"; done
STARTED=""

cleanup() {
  docker rm -f "$NAME" >/dev/null 2>&1 || true
  docker image rm "$NAME" >/dev/null 2>&1 || true
  [[ -z "$STARTED" || -n "$(docker ps -q --filter status=running)" ]] || colima stop >/dev/null 2>&1 || true
}
trap cleanup EXIT

if ! docker info >/dev/null 2>&1; then
  command -v colima >/dev/null || { echo "Docker does not run, and there is no colima to start" >&2; exit 1; }
  STARTED=1
  colima start >/dev/null 2>&1 || { echo "colima did not start: run colima start to see why" >&2; exit 1; }
fi

rm -rf "$OUT"
mkdir -p "$OUT"/{image/data,bin}
arch="$(docker version --format '{{.Server.Arch}}')"
make build >"$OUT/build.log" 2>&1 || { tail -20 "$OUT/build.log" >&2; exit 1; }
go build -o "$OUT/bin/fakeagent" ./plugins/agents/internal/fakeagent
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -o "$OUT/image/clubmate-board-server" ./cmd/clubmate-board-server
printf 'FROM scratch\nCOPY clubmate-board-server /\nCOPY data /data\nENTRYPOINT ["/clubmate-board-server"]\n' >"$OUT/image/Dockerfile"
docker build -q -t "$NAME" "$OUT/image" >/dev/null 2>"$OUT/image.log" || { cat "$OUT/image.log" >&2; exit 1; }

free_port() { python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
front="$(free_port)"
behind="$(free_port)"
docker run -d --name "$NAME" --cap-drop ALL --cap-add DAC_OVERRIDE --read-only --tmpfs /tmp -v "/data" -e CLUBMATE_TEST_MODE=1 -p "127.0.0.1:$behind:8080" \
  "$NAME" serve -dir /data -url "http://127.0.0.1:$front" -listen 0.0.0.0:8080 >/dev/null

printf '#!/bin/sh\ncat >/dev/null\necho "The agent worked."\n' >"$OUT/bin/claude"
chmod +x "$OUT/bin/claude"
cat >"$OUT/agent.json" <<EOF
{"resume": true, "prompt": [
  {"update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "MARK-transcript-7f1"}}},
  {"match": "Count the stock", "wait": "$OUT/signal"}
]}
EOF

BOARD_E2E_OUT="$OUT" BOARD_E2E_BIN="$ROOT/bin" BOARD_E2E_SCRIPT="$OUT/agent.json" BOARD_E2E_CONTAINER="$NAME" \
  BOARD_E2E_URL="http://127.0.0.1:$front" BOARD_E2E_BEHIND="127.0.0.1:$behind" \
  go test -count=1 -timeout 20m ./internal/boarde2e -run "${1:-.}" -v | tee "$OUT/test.log" | grep --line-buffered -v '^=== '
