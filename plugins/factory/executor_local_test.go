package main

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var revertLine = regexp.MustCompile(`git (revert [^.]*(?:\.\.[0-9a-f]+)?)\. It takes back`)

func TestRevertUndoesTheWholePullRequest(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(who, "t")
	}
	for _, how := range []string{"merge", "squash", "rebase"} {
		for _, shape := range []string{"one commit", "two commits", "merged the base", "one commit is in the base already"} {
			t.Run(how+", "+shape, func(t *testing.T) {
				repo, bare := t.TempDir(), filepath.Join(t.TempDir(), "origin.git")
				git := func(args ...string) string {
					out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo}, args...)...).CombinedOutput()
					require.NoError(t, err, string(out))
					return strings.TrimSpace(string(out))
				}
				commit := func(file, text string) string {
					writeFile(t, filepath.Join(repo, file), text)
					git("add", ".")
					git("commit", "-qm", file+" "+text)
					return git("rev-parse", "HEAD")
				}
				git("init", "-q", "-b", "main")
				git("init", "-q", "--bare", bare)
				git("remote", "add", "origin", bare)
				commit("shared", "1")
				git("checkout", "-qb", "work")
				first := commit("a", "1")
				if shape != "one commit" {
					commit("b", "1")
				}
				git("checkout", "-q", "main")
				commit("team", "1")
				switch shape {
				case "merged the base":
					git("checkout", "-q", "work")
					git("merge", "-q", "--no-edit", "main")
					commit("c", "1")
					git("checkout", "-q", "main")
				case "one commit is in the base already":
					git("cherry-pick", first)
				}
				before := commit("team", "2")
				head := git("rev-parse", "work")
				switch how {
				case "merge":
					git("merge", "-q", "--no-ff", "--no-edit", "work")
				case "squash":
					git("merge", "-q", "--squash", "work")
					git("commit", "-qm", "the change (#7)")
				case "rebase":
					git("checkout", "-q", "work")
					git("rebase", "-q", "main")
					git("checkout", "-q", "main")
					git("merge", "-q", "--ff-only", "work")
				}
				merged := git("rev-parse", "HEAD")
				commit("later", "1")
				git("push", "-q", "origin", "main", head+":refs/pull/7/head")

				pr := PullRequest{Kind: forgeGitHub, forgePR: forgePR{Number: 7, State: prMerged, Base: "main", Commit: merged, Head: head, BaseTip: before}}
				undo, err := newLocalExecutor(nil, time.Now).Undo(t.Context(), PRPlace{Repo: repo}, pr)
				require.NoError(t, err)
				if how == "rebase" && shape == "one commit is in the base already" {
					assert.Equal(t, undoNone, undo.Kind)
					return
				}
				pr.Undo = &undo
				found := revertLine.FindStringSubmatch(undoPrompt(Card{PR: &pr}))
				require.NotNil(t, found, undo.Kind)
				git(append(strings.Fields(found[1]), "--no-edit")...)
				assert.Empty(t, git("diff", "--stat", before, "HEAD", "--", ".", ":!later"))
			})
		}
	}
}
