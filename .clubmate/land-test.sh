#!/bin/bash
set -euo pipefail

changed=$(git --git-dir="$CLUBMATE_TEST_GIT" diff --name-only --no-renames "$CLUBMATE_TEST_BASE" "$CLUBMATE_TEST_TREE")
list=$(printf '%s\n' "$changed" | { grep -v '^third_party/' || true; })

dirs=
if printf '%s\n' "$list" | grep -qxE 'go\.(mod|sum)'; then
	dirs=all
else
	while IFS= read -r file; do
		[ -n "$file" ] || continue
		dir=$(dirname "$file")
		while [ "$dir" != . ] && ! ls "$dir"/*.go >/dev/null 2>&1; do
			dir=$(dirname "$dir")
		done
		[ "$dir" = . ] && continue
		case "$dir" in */testdata | */testdata/* | dist | dist/*) continue ;; esac
		dirs="$dirs ./$dir"
	done <<<"$list"
fi

if [ "$dirs" = all ]; then
	pkgs=$(go list ./... | grep -v /dist/)
elif [ -n "${dirs// /}" ]; then
	changed_pkgs=$(go list -e -f '{{.ImportPath}}' $dirs | sort -u)
	pkgs=$(go list -test -e -f '{{.ImportPath}}{{"\t"}}{{join .Deps ","}}' ./... | grep -v /dist/ | CHANGED="$changed_pkgs" awk -F'\t' '
		BEGIN { n = split(ENVIRON["CHANGED"], c, "\n"); for (i = 1; i <= n; i++) want[c[i]] = 1 }
		$1 ~ /\.test$/ {
			pkg = $1; sub(/\.test$/, "", pkg)
			m = split($2, deps, ",")
			hit = (pkg in want)
			for (i = 1; i <= m && !hit; i++) { d = deps[i]; sub(/ \[.*$/, "", d); if (d in want) hit = 1 }
			if (hit) print pkg
		}' | sort -u)
else
	pkgs=
fi

if [ -n "$pkgs" ]; then
	echo "go test -race: $(printf '%s\n' "$pkgs" | wc -l | tr -d ' ') packages"
	go test -race -timeout 14m $pkgs
fi

make lint-tests
