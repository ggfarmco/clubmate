package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (f *flow) toCode(analyst flowRow, card string) {
	f.t.Helper()
	f.stepDone(analyst.ID, card, "architect", "Ready.")
	f.stepDone(f.nextSession(card, "architect").ID, card, "dev", "Planned.")
}

func (f *flow) landInto(card, file, into, wrong string) {
	f.t.Helper()
	dev := f.nextSession(card, "dev")
	f.commit(dev.Worktree, file, "x\n")
	f.stepDone(dev.ID, card, "qa", "Done.")
	f.stepDone(f.nextSession(card, "qa").ID, card, "security", "Works.")
	security := f.nextSession(card, "security")
	f.stepDone(security.ID, card, "merge", "No findings.")
	f.waitCard(card, func(c flowCard) bool { return c.Landing != nil && c.Landing.Asked })
	args := map[string]any{"path": security.Worktree, "message": "feat: " + file}
	args["into"] = wrong
	assert.ErrorContains(f.t, f.as(security.ID, "git.land", args, nil), "lands in "+into)
	delete(args, "into")
	require.NoError(f.t, f.as(security.ID, "git.land", args, nil))
	f.waitCard(card, func(c flowCard) bool { return c.State == "done" })
	assert.Contains(f.t, f.git("ls-tree", "--name-only", into), file)
	assert.NotContains(f.t, f.git("ls-tree", "--name-only", wrong), file)
}

func TestEachCardLandsInItsOwnBranch(t *testing.T) {
	f := newFlow(t)
	for _, name := range []string{"a", "b"} {
		f.git("switch", "-qc", "release/"+name, "main")
		f.commit(f.repo, "only-"+name+".txt", name)
	}
	f.git("switch", "-q", "main")
	headB := f.git("rev-parse", "release/b")
	var b boardView
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Dev", "repo": f.repo}, &b))
	for name, role := range map[string]string{"Ana": "Analyst", "Anton": "Analyst", "Archie": "Architect", "Devi": "Developer", "Dora": "Developer", "Quinn": "QA", "Sam": "Security"} {
		require.NoError(t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{role}}, nil))
	}
	set := func(base string) {
		require.NoError(t, f.user("factory.branches-set", map[string]any{"board": b.ID, "base": base, "branchName": ""}, nil))
	}
	set("release/a")
	require.NoError(t, f.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	add := func(title, base string) string {
		var c cardView
		require.NoError(t, f.user("factory.idea", map[string]any{"text": title, "board": b.ID, "base": base, "talk": true}, &c))
		return c.ID
	}

	onB, onBToo := add("Card on b", "release/b"), add("Second card on b", "release/b")
	first, second := f.nextSession(onB, "analyst"), f.nextSession(onBToo, "analyst")
	place := first.Worktree
	assert.Equal(t, place, second.Worktree)
	assert.FileExists(t, filepath.Join(place, "only-b.txt"))
	assert.Equal(t, "release/b", f.git("-C", place, "branch", "--show-current"))
	assert.Equal(t, headB, f.git("rev-parse", "release/b"))
	assert.Equal(t, 1, strings.Count(f.git("worktree", "list"), "[release/b]"))
	f.toCode(first, onB)

	onA := add("Card on a", "")
	f.toCode(f.nextSession(onA, "analyst"), onA)
	testutil.Eventually(t, func() bool { return strings.Contains(f.git("branch", "--list", "factory/*card-on-a"), "card-on-a") }, flowWait)
	set("")
	before := f.events("factory.ready")
	require.NoError(t, f.h.Sup.Restart("factory"))
	f.waitMore("factory.ready", before)

	f.landInto(onB, "from-b.txt", "release/b", "release/a")
	f.landInto(onA, "from-a.txt", "release/a", "main")
	assert.Equal(t, "README.md", f.git("ls-tree", "--name-only", "main"))
}
