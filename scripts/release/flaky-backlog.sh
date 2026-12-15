#!/usr/bin/env bash
set -uo pipefail

SHA="$1"
WS="$2"
REPO=ggfarmco/clubmate
TAG=epic/flaky
HEADER="**CI runs with flaky tests** (filed by scripts/release/flaky-backlog.sh):"
KEEP="${FLAKY_RUNS_KEEP:-50}"
[[ "$KEEP" =~ ^[1-9][0-9]*$ ]] || KEEP=50
GH="${SHIP_GH:-gh}"
CM="${SHIP_CLUBMATE:-/Applications/Clubmate.app/Contents/Resources/bin/clubmate}"
cm() { env -i HOME="$HOME" PATH=/usr/bin:/bin ${CLUBMATE_AGENT_SESSION:+CLUBMATE_AGENT_SESSION="$CLUBMATE_AGENT_SESSION"} "$CM" --json command run "$1" --workspace "$WS" --args "$2"; }
RUN="$("$GH" run list -R "$REPO" --workflow ci.yml --event push --status success --limit 50 --json databaseId,headSha -q "map(select(.headSha == \"$SHA\"))[0].databaseId // empty")" || exit 1
[[ -n "$RUN" ]] || exit 0
URL="https://github.com/$REPO/actions/runs/$RUN"
TESTS=""
for job in $("$GH" api "repos/$REPO/actions/runs/$RUN/jobs" -q '.jobs[].id'); do
  TESTS+="$("$GH" api "repos/$REPO/check-runs/$job/annotations" -q '.[] | select(.title == "Flaky test") | .message')"$'\n'
done
TESTS="$(sed '/^$/d' <<<"$TESTS" | sort -u | sed 's/.*/`&`/' | paste -sd, - | sed 's/,/, /g')"
[[ -n "$TESTS" ]] || exit 0
LINE="- [ci run $RUN]($URL) (${SHA:0:8}): $TESTS"
TASK="$(cm backlog.list "$(jq -nc --arg tag "$TAG" '{tag: $tag, status: "open", full: true}')" | jq -c '.tasks[0] // empty')" || exit 1
if [[ -z "$TASK" ]]; then
  ARGS="$(jq -nc --arg tag "$TAG" --arg body "Tests that failed on CI and passed on a rerun, so they did not block a release. Find each one's race (docs/testing.md) and fix the shared cause; this task collects every released run, one line per run.

$HEADER
$LINE" '{title: "Flaky tests on CI (rolling)", description: $body, status: "todo", tags: ["flaky", "ci", $tag]}')"
  cm backlog.add "$ARGS" >/dev/null
  exit
fi
DESC="$(jq -r '.description // ""' <<<"$TASK")"
grep -qF "]($URL)" <<<"$DESC" && exit 0
grep -qF "$HEADER" <<<"$DESC" || DESC+=$'\n\n'"$HEADER"
DESC="$(awk -v keep="$KEEP" '/^- \[ci run / { n++ } { l[NR] = $0; r[NR] = /^- \[ci run / } END { for (i = 1; i <= NR; i++) if (!r[i] || n-- <= keep) print l[i] }' <<<"$DESC"$'\n'"$LINE")"
ARGS="$(jq -nc --argjson id "$(jq '.id' <<<"$TASK")" --arg body "$DESC" '{id: $id, description: $body}')"
cm backlog.update "$ARGS" >/dev/null
