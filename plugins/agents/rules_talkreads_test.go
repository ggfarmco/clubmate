package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscussionReadsWithoutAskingAndAsksForTheRest(t *testing.T) {
	t.Parallel()
	bash := func(line string) bool {
		raw, err := json.Marshal(map[string]string{"command": line})
		require.NoError(t, err)
		return talkReads("Bash", raw)
	}
	for _, line := range []string{
		`F=/w/tool-results/b.txt; tail -c +2000 $F | cut -c1-420 | head -c 22000`,
		`ls a b; wc -l a/*.go; cat $(ls a/*.go | grep -v _test | head -4) | head -260; grep -n "bus\.\|Notify(" -r a --include=*.go | head -40`,
		`cd /w/specs && sed -n 80,136p a.md; sed -n '/^## A/,/^## B/p' a.md; cd /w && grep -n -i "push" docs/a.md 2>/dev/null | cut -c1-450`,
		`for f in a.go b.go; do echo "== $f"; sed -n '1,20p' "$f"; done 2>&1`,
		`git -C /w log --oneline -5 -- a.go && git diff main...HEAD --stat; git branch -a`,
		`find . -name '*.go' -not -path './x/*' | xargs -n 1 grep -l foo | sort -u | uniq -c`,
		`awk -F'|' '{print $2}' a.md; sed 's/a/b/g' a; rg -n 'foo$' pkg`,
		`if [ -f a ]; then cat a; fi`, `D=/w; find $D/x -name '*.go'; sort $D`, `sed -E 's/[0-9]+//' a; awk '{print $NF}' a`, `git stash list; uniq a; ls *`,
	} {
		assert.True(t, bash(line), line)
	}
	for _, line := range []string{
		``, `rm a`, `cat a > b`, `cat a >> b`, `cat a >& b`, `cat a &> b`, `> b`, `cat a >| b`, `cat <> b`, `cat $(rm a)`, "cat `rm a`", `cat <(rm a)`, "cat <<E\n$(rm a)\nE", "cat <<E\n$(ls > b)\nE",
		`find . -delete`, `find . -exec rm {} +`, `X=-delete; find . $X`, `find . ${X:--delete}`, `find . {-delete,-print}`, `find . $'\x2ddelete'`, `find . $(echo -delete)`,
		`sort -o b a`, `sort -uo b a`, `uniq a b`, `sed -i s/a/b/ a`, `sed -n 'w b' a`, `sed 's/a/b/w c' a`, `sed 's/a/b/e' a`, `p=wb; sed -n "$p" a`, `sed -n '1p;w b' a`,
		`awk '{print > "b"}' a`, `awk 'BEGIN{system("rm a")}'`, `awk -f x a`, `ls | xargs rm`, `ls | xargs sort`, `ls | xargs -I{} sh -c '{}'`,
		`PATH=/x ls`, `path=/x; ls`, `GIT_EXTERNAL_DIFF=x git diff`, `git diff --output=b`, `git -c a=b log`, `git grep -Ovim a`, `git branch -D a`, `git branch a`, `git stash`, `git commit -m a`, `git fetch`,
		`git stash list -p --output=b`, `git worktree list --x`, `uniq *.txt`, `uniq x{a,b}`, `uniq $F`, `find . $Y-delete`, `sort $Y-o b a`, `Y=; find . $Y-delete`, `Y=a; find . $Y-delete`, `find .$IFS-delete`, `find . $@-delete`, `sort $Y`, `sed -n 1p $Y-i a`, `awk "$Y-f" x`, `awk -F $Y p 'BEGIN{system("rm a")}'`, `git -C $Y log commit`,
		"cat a\r#; rm b", `sed 's/[/]a/b/;w b/' a`, `sed -n '/[/]/w b/p' a`, `cat .e*`, `cat .en{v,x}`, `cat ~/.s*/id_r*`,
		`awk -F$Q 1 'BEGIN{system("x")}'`, `awk -F{x,} 1 'BEGIN{system("x")}'`, `awk -F {a,-f} x 1`, "awk -F `echo a -f` x 1", `awk $Q 'BEGIN{system("x")}'`, `awk {-f,x} a`, `awk 'BEGIN{sys'$Q'tem("x")}'`, `X='system("x")'; awk 'BEGIN{'$X'y}'`, `echo '>'; awk 'BEGIN{print 1 '$_' "b"}'`, `argv='system("x")'; awk 'BEGIN{'$1'}'`,
		`NULLCMD=sh; <<< 'touch /tmp/x'`, `NULLCMD=sh; < script.sh`, `READNULLCMD=sh; < script.sh`, `histchars='!^%'; ls #; rm b`, `MODULE_PATH=/x; ls`, `PERL5LIB=/x shasum a`, `MallocLogFile=b cat a`,
		`B=$Q--output=/tmp/x; git log $B`, `for B in $Q--pre=sh; do rg x $B f; done`, `for a b in x 'system("x")'; do awk 'BEGIN{'$b'}'; done`, `for a (cat -delete) { find . $a }`,
		`{ cat a } always { rm b }`, `if { true a } { rm b }`, `if { true a} {rm b}`, `ls *(#qe:'rm a':)`, `X='*(e:rm${IFS}a:)'; ls $~X`, `uniq a -b`, `uniq -- a -b`, `X=/w; sed 's/a/'$X'b/' a`, `sed 's/a\'$Q'/b/;/w c/p' a`, `sed "s/a/$(printf 'b\057w b\012s\057a\057b')/" a`, "sed \"s/a/`printf 'b\\057w b'`/\" a", `sed 's/a/b\'{,}'\/w ./0' a`, `sed -e 's/a/b\'{,}'\/w ./0' a`,
		`A='a[$'; [ "$A(rm x)]" -eq 1 ]`, `[ 'a[$'$Q'(rm x)]' -eq 1 ]`, `printf -vX 'system("x")'; awk 'BEGIN{'$X'}'`,
		`cat < .env`, `cat a $(cat <.env)`, "cat <<E\n$(cat < .env)\nE", `ls; < .env`, `cat {.env,a}`, `cat {.e,b}nv`, `cat {.env,${Q}}`, `cat id_rs{a..a}`, `cat $Q.env`, `cat $Q'id_rsa'`, `cat id_$Q'rsa'`, `cat $'.\x65nv'`, `cat $'a\x2f.env'`, `cat $".env"`, `rg -g.env x`, `X=a.env; cat $X[2,-1]`, `X=.xenv; cat $X:s/x//`,
		`python3 -c 1`, `curl x`, `rg --pre x a`, `cat ~/.ssh/id_rsa`, `cat .env`, `ls; make`, `ls & rm a`, `[ 'a[$(rm x)]' -eq 1 ]`, `ls() { rm a; }; ls`, `cat 'a`,
	} {
		assert.False(t, bash(line), line)
	}
	assert.True(t, talkReads("Read", json.RawMessage(`{"file_path":"/other/a.md"}`)))
	assert.False(t, talkReads("Read", json.RawMessage(`{"file_path":"/w/.env"}`)))
	assert.False(t, talkReads("WebFetch", json.RawMessage(`{"url":"x"}`)))
}
