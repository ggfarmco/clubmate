#!/bin/bash
set -euo pipefail

changed=$(git --git-dir="$CLUBMATE_TEST_GIT" diff --name-only --no-renames "$CLUBMATE_TEST_BASE" "$CLUBMATE_TEST_TREE")
tests() {
	git --git-dir="$CLUBMATE_TEST_GIT" diff -U0 --no-renames "$CLUBMATE_TEST_BASE" "$CLUBMATE_TEST_TREE" -- '*_test.go' '*Tests/*.swift' |
		{ grep -cE "^[$1][[:space:]]*(@[A-Za-z]+ )*func ([(][^)]*[)] )?(Test[A-Z_]|test[A-Z])" || true; }
}
added=$(($(tests +) - $(tests -)))
if [ "$added" -gt 3 ]; then
	echo "land-test: this change adds $added test functions net; at most 3 may stay. Delete the tests that only helped you write the code (docs/testing.md, Which tests stay)." >&2
	exit 1
fi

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
	builds=$({ git --git-dir="$CLUBMATE_TEST_GIT" grep -E '(BuildPluginDir|BuildBinary)\(|"go", "build"' "$CLUBMATE_TEST_TREE" -- '*_test.go' || [ $? -eq 1 ]; } | awk -F: '
		$2 !~ /^(dist|third_party)\// && match($0, /"clubmate\/[^"]+"/) {
			built = substr($0, RSTART + 1, RLENGTH - 2)
			if (built ~ /\/$/) built = built "..."
			dir = $2; sub(/\/[^\/]*$/, "", dir)
			print "./" dir "\t" built
		}' | sort -u)
	stale=$(go list -e -f '{{.ImportPath}}{{"\t"}}{{join .Deps ","}}' $(printf '%s\n' "$builds" | cut -f2 | sort -u) | CHANGED="$changed_pkgs" awk -F'\t' '
		BEGIN { n = split(ENVIRON["CHANGED"], c, "\n"); for (i = 1; i <= n; i++) want[c[i]] = 1 }
		{
			m = split($1 "," $2, deps, ",")
			for (i = 1; i <= m; i++) if (deps[i] in want) { print $1; break }
		}')
	runners=$(printf '%s\n' "$builds" | STALE="$stale" awk -F'\t' '
		BEGIN { n = split(ENVIRON["STALE"], s, "\n") }
		{
			prefix = $2; tree = sub(/\.\.\.$/, "", prefix)
			for (i = 1; i <= n; i++) if (s[i] != "" && (s[i] == prefix || (tree && index(s[i], prefix) == 1))) { print $1; break }
		}' | sort -u)
	if [ -n "$runners" ]; then
		pkgs=$({ printf '%s\n' "$pkgs"; go list -e -f '{{.ImportPath}}' $runners; } | grep . | sort -u)
	fi
else
	pkgs=
fi

if [ "$dirs" != all ]; then
	readers=$({ git --git-dir="$CLUBMATE_TEST_GIT" grep -noE '"(\.\./)+[^"]+"' "$CLUBMATE_TEST_TREE" -- '*_test.go' || [ $? -eq 1 ]; } | CHANGED="$list" awk -F: '
		BEGIN { n = split(ENVIRON["CHANGED"], changed, "\n") }
		{
			dir = $2; sub(/\/[^\/]*$/, "", dir)
			path = $0; sub(/^[^"]*"/, "", path); sub(/"$/, "", path); sub(/[*?[].*$/, "", path)
			at = dir
			while (sub(/^\.\.\//, "", path)) if (!sub(/\/[^\/]*$/, "", at)) at = ""
			if (path == "" || dir ~ /^(dist|third_party)\//) next
			if (at != "") path = at "/" path
			for (i = 1; i <= n; i++) if (changed[i] != "" && index(changed[i], path) == 1) { print "./" dir; break }
		}' | sort -u)
	if [ -n "$readers" ]; then
		pkgs=$({ printf '%s\n' "$pkgs"; go list -e -f '{{.ImportPath}}' $readers; } | grep . | sort -u)
	fi
fi

if [ -n "$pkgs" ]; then
	echo "go test -race: $(printf '%s\n' "$pkgs" | wc -l | tr -d ' ') packages"
	go test -race -timeout 14m $pkgs
fi

make lint-tests
make lint-copies

base_has() {
	git --git-dir="$CLUBMATE_TEST_GIT" cat-file -e "$CLUBMATE_TEST_BASE:$1" 2>/dev/null
}

if base_has tools/archlint || [ -d tools/archlint ]; then
	lint=$(mktemp -d)
	trap 'rm -rf "$lint"' EXIT
	from=$PWD
	if base_has tools/archlint; then
		from=$lint
		git --git-dir="$CLUBMATE_TEST_GIT" archive -o "$lint/base.tar" "$CLUBMATE_TEST_BASE" go.mod go.sum tools/archlint
		tar -xf "$lint/base.tar" -C "$lint"
	fi
	echo "archlint of $([ "$from" = "$lint" ] && echo "the base" || echo "this change, the base has none")"
	(cd "$from" && go build -trimpath -o "$lint/archlint" ./tools/archlint)
	"$lint/archlint" -git "$CLUBMATE_TEST_GIT" -base "$CLUBMATE_TEST_BASE"
else
	echo "no archlint: this branch and its base are older than tools/archlint"
fi
