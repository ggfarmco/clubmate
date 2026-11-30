#!/usr/bin/env bash
set -uo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 <sha>" >&2
  exit 2
fi

SHA="$1"
MODEL="${USER_NOTES_MODEL:-sonnet}"
LIMIT="${USER_NOTES_TIMEOUT:-300}"
cd "$(dirname "$0")/../.." || exit 1

fail() {
  echo "user-notes.sh: $*" >&2
  exit 1
}

find_claude() {
  if [[ -n "${SHIP_CLAUDE:-}" ]]; then
    echo "$SHIP_CLAUDE"
    return
  fi
  local path
  for path in "$(command -v claude 2>/dev/null)" "$HOME/.local/bin/claude" "$HOME/.claude/local/claude" /opt/homebrew/bin/claude; do
    [[ -n "$path" && -x "$path" ]] && echo "$path" && return
  done
  return 1
}

CLAUDE="$(find_claude)" || fail "claude CLI not found"
RANGE="$SHA"
if PREV="$(git describe --tags --abbrev=0 --match 'v*' "$SHA^" 2>/dev/null)"; then
  RANGE="$PREV..$SHA"
fi
COMMITS="$(git log --no-merges --format='%B%n----' "$RANGE")" || fail "git log $RANGE failed"
[[ -n "$COMMITS" ]] || fail "no commits in $RANGE"

read -r -d '' SYSTEM <<'EOF'
You write the release notes of Clubmate, a macOS app where a developer runs terminals, an editor and AI coding agent sessions side by side, with an iPhone and iPad companion app. The input is the commit messages of one Mac app release, separated by "----". Write what changed for the people who use the app, not for the people who build it.

Print only this format:
### New
- item
### Improved
- item
### Fixed
- item
### iPhone and iPad
- item

New, Improved and Fixed are about the Mac app. iPhone and iPad holds the changes to the companion app (commit scope companion, or changes that the phone or the iPad shows); it ships separately, so do not repeat these items in the Mac sections. Leave out a section that has no items. Each item is one or two short sentences: what the user can do now, or what works correctly now, in the words of the app's UI (names of views, buttons, menus and settings). Join all commits about one feature into one item. Put the most important items first.

Leave out changes that users do not see: docs, tests, CI, build and release scripts, refactors, design boards and briefs, tidy passes, logs. Never write file, function, flag, variable or environment names, issue numbers, commit types or scopes.

No other Markdown: no bold, no code, no links, no text before or after the sections. If no change is visible to users, print only: NONE

Follow ASD-STE100 Simplified Technical English.
EOF

UNSET=(-u CLAUDECODE)
while IFS= read -r name; do
  UNSET+=(-u "$name")
done < <(env | sed -n 's/^\(CLUBMATE_[A-Za-z0-9_]*\)=.*/\1/p')

OUT="$(mktemp)"
trap 'rm -f "$OUT"' EXIT
printf '%s\n' "$COMMITS" | (
  cd "${TMPDIR:-/tmp}" &&
    env "${UNSET[@]}" \
      perl -e 'alarm shift; exec @ARGV or die "exec: $!"' "$LIMIT" \
      "$CLAUDE" -p --model "$MODEL" --tools "" --setting-sources "" --strict-mcp-config --no-session-persistence \
      --system-prompt "$SYSTEM" --output-format text
) >"$OUT" || fail "claude failed or ran longer than ${LIMIT}s"

NOTES="$(sed -e 's/[[:space:]]*$//' "$OUT" | sed -e '/./,$!d')"
[[ -n "$NOTES" ]] || fail "claude printed nothing"
if [[ "$NOTES" == NONE ]]; then
  echo "- Small fixes and improvements."
  exit 0
fi
BAD="$(grep -vE '^(### (New|Improved|Fixed|iPhone and iPad)|- .+)?$' <<<"$NOTES")"
[[ -z "$BAD" ]] || fail "claude printed lines outside the format: $(head -1 <<<"$BAD")"
grep -q '^- ' <<<"$NOTES" || fail "claude printed no items"
printf '%s\n' "$NOTES"
