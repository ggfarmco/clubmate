#!/bin/bash
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
script=${1:-.clubmate/land-test.sh}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

real_go=$(command -v go)
mkdir "$tmp/bin"
cat >"$tmp/bin/go" <<EOF
#!/bin/bash
if [ "\$1" = test ]; then printf '%s\n' "\$@" >>"$tmp/ran"; exit 0; fi
exec "$real_go" "\$@"
EOF
printf '#!/bin/bash\n' >"$tmp/bin/make"
chmod +x "$tmp/bin/go" "$tmp/bin/make"

git_dir=$(git rev-parse --path-format=absolute --git-common-dir)
base=$(git rev-parse HEAD)

selected() {
	local file=$1 blob tree
	: >"$tmp/ran"
	rm -f "$tmp/index"
	GIT_INDEX_FILE="$tmp/index" git read-tree "$base"
	blob=$({ git show "$base:$file"; echo; } | git hash-object -w --stdin)
	GIT_INDEX_FILE="$tmp/index" git update-index --cacheinfo "100644,$blob,$file"
	tree=$(GIT_INDEX_FILE="$tmp/index" git write-tree)
	PATH="$tmp/bin:$PATH" CLUBMATE_TEST_BASE="$base" CLUBMATE_TEST_TREE="$tree" CLUBMATE_TEST_GIT="$git_dir" \
		bash "$script" >/dev/null
}

fail() {
	echo "land-test-test: $1" >&2
	exit 1
}

selected plugins/cron/main.go
grep -qx clubmate/plugins/cron "$tmp/ran" || fail "a change of plugins/cron does not run its own tests"
grep -qx clubmate/plugins/agents "$tmp/ran" || fail "a change of plugins/cron does not run plugins/agents, whose tests start that plugin"

selected plugins/wiki/main.go
if grep -qx clubmate/plugins/agents "$tmp/ran"; then
	fail "a change of plugins/wiki runs plugins/agents, whose tests never start it"
fi

echo "land-test-test: ok"
