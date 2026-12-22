#!/bin/bash
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/repo/scripts"
cp "$root/scripts/check-private.sh" "$tmp/repo/scripts/"
export PRIVATE_TERMS_FILE="$tmp/terms"
printf 'zanzibar\n\n' >"$PRIVATE_TERMS_FILE"
check="$tmp/repo/scripts/check-private.sh"

passes() { "$check" "$@" 2>"$tmp/out" || { cat "$tmp/out"; echo "refused: $name" >&2; exit 1; }; }
refuses() {
	if "$check" "$@" 2>"$tmp/out"; then echo "passed: $name" >&2; exit 1; fi
	if grep -qiE 'zanzibar|somebody' "$tmp/out"; then echo "printed the private word: $name" >&2; exit 1; fi
}

name="placeholder home"
echo 'open /Users/me/src/shop' >"$tmp/repo/doc.md"
passes
passes --message "$tmp/repo/doc.md"

for text in "/Us""ers/somebody/src" "https://claude.ai/""chat/1a2b" "the Zanzibar workspace"; do
	name="$text"
	echo "$text" >"$tmp/repo/doc.md"
	refuses
	refuses --message "$tmp/repo/doc.md"
done
echo fine >"$tmp/repo/doc.md"

name="a home path in a binary file"
printf '\0/Us''ers/somebody/src\0' >"$tmp/repo/data.bin"
refuses
rm "$tmp/repo/data.bin"

name="a compiled program"
printf '\xcf\xfa\xed\xfe\0' >"$tmp/repo/tool"
refuses
rm "$tmp/repo/tool"
passes
echo ok
