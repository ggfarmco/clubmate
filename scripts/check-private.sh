#!/bin/bash
set -euo pipefail

terms_file="${PRIVATE_TERMS_FILE:-$HOME/.config/clubmate/private-terms}"
terms=
[ ! -r "$terms_file" ] || terms="$(grep . "$terms_file" | paste -sd "|" - || true)"
homes='/Users/[A-Za-z0-9._-]+'
placeholders=':/Users/(me|someone|anna|mike|runner|dummy[0-9]*|a|u|x)$'
links='claude\.ai/(chat|artifact)/[A-Za-z0-9]'

report() {
	echo "private details in $1 (docs/testing.md § Private details):" >&2
	sort -u >&2
	exit 1
}

search() {
	local status=0
	git grep "$@" || status=$?
	[ "$status" -le 1 ]
}

scan() {
	search ${where[@]+"${where[@]}"} -noaE -e "$homes" -- "${files[@]}" >"$out/homes"
	grep -avE "$placeholders" "$out/homes" >"$out/hits" || true
	search ${where[@]+"${where[@]}"} -noaE -e "$links" -- "${files[@]}" >>"$out/hits"
	[ -z "$terms" ] || search ${where[@]+"${where[@]}"} -nIoiP -e "$terms" -- "${files[@]}" >>"$out/hits"
}

out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT

if [ "${1:-}" = --message ]; then
	cp "$2" "$out/message"
	cd "$out"
	where=(--no-index)
	files=(message)
	scan
	[ ! -s hits ] || cut -d: -f2 hits | sed 's/^/line /' | report "the commit message"
	exit 0
fi

cd "$(dirname "$0")/.."
where=()
[ -e .git ] || where=(--no-index)
files=(. ':!THIRD_PARTY_LICENSES.md')
scan
[ ! -s "$out/hits" ] || cut -d: -f1,2 "$out/hits" | report "tracked files"

if [ -e .git ]; then git ls-files -z; else find . -type f -print0; fi | LC_ALL=C perl -0ne '
	chomp;
	next unless -f $_ && open(my $f, "<:raw", $_);
	read($f, my $head, 4);
	print "$_\n" if -s $f > 5 << 20 || $head =~ /^(\xcf\xfa\xed\xfe|\xca\xfe\xba\xbe|\x7fELF|MZ)/;
' >"$out/programs"
[ ! -s "$out/programs" ] || {
	echo "a compiled program or a file over 5 MB is tracked (git rm --cached it and add it to .gitignore):" >&2
	cat "$out/programs" >&2
	exit 1
}
