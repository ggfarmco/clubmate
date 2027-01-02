package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type epicReply struct {
	Card struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Epic   *struct {
			Branch string `json:"branch"`
			Cards  []struct {
				ID string `json:"id"`
			} `json:"cards"`
		} `json:"epic"`
	} `json:"card"`
}

func (f *flow) waitEpic(card string, cond func(epicReply) bool) epicReply {
	f.t.Helper()
	var got epicReply
	testutil.Eventually(f.t, func() bool {
		got = epicReply{}
		require.NoError(f.t, f.user("factory.card", map[string]any{"card": card}, &got))
		return cond(got)
	}, flowWait)
	return got
}

// onDev gives the card to the Developer at once. The team of these tests has no Analyst.
func (f *flow) onDev(card string) flowRow {
	f.t.Helper()
	require.NoError(f.t, f.user("factory.move", map[string]any{"card": card, "step": "dev"}, nil))
	return f.nextSession(card, "dev")
}

// readyToLand takes the card through its checks and gives the session that is asked to land it.
func (f *flow) readyToLand(card string, dev flowRow) flowRow {
	f.t.Helper()
	f.stepDone(dev.ID, card, "qa", "It is built.")
	f.stepDone(f.nextSession(card, "qa").ID, card, "security", "It works.")
	sam := f.nextSession(card, "security")
	f.stepDone(sam.ID, card, "merge", "No findings.")
	f.waitCard(card, func(c flowCard) bool { return c.Landing != nil && c.Landing.Asked })
	return sam
}

func (f *flow) restartFactory() {
	f.t.Helper()
	before := f.events("factory.ready")
	require.NoError(f.t, f.h.Sup.Restart("factory"))
	f.waitMore("factory.ready", before)
}

func TestAnEpicLandsItsCardsInOneBranchAndTheWholeOnce(t *testing.T) {
	f := newFlow(t)
	var b boardView
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Dev", "repo": f.repo}, &b))
	for name, role := range map[string]string{"Archie": "Architect", "Dev-1": "Developer", "Dev-2": "Developer", "Quinn": "QA", "Sam": "Security"} {
		require.NoError(t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{role}}, nil))
	}
	require.NoError(t, f.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	var made cardView
	require.NoError(t, f.user("factory.card-add", map[string]any{"title": "A login system", "text": "Login and logout.", "board": b.ID}, &made))
	epic := made.ID
	require.NoError(t, f.user("factory.move", map[string]any{"card": epic, "step": "architect"}, nil))
	architect := f.nextSession(epic, "architect")
	line := func(key string, after ...string) map[string]any {
		return map[string]any{"key": key, "title": "Card " + key, "text": "Build " + key + ".", "files": []string{key + ".go"}, "after": after, "lines": 900}
	}
	require.NoError(t, f.as(architect.ID, "factory.step-done", map[string]any{
		"card": epic, "notes": "Too big.", "epicName": "Login system", "lands": "branch", "landsWhy": "Login without logout is no use.",
		"cards": []map[string]any{line("a"), line("b", "a"), {"key": "land", "title": "Accept and land", "text": "Check the whole.", "last": true}},
	}, nil))
	f.waitOnlyCardNeedsYou(epic)
	assert.Empty(t, f.git("branch", "--list", "epic/*"))
	require.NoError(t, f.user("factory.gate-answer", map[string]any{"card": epic, "request": f.openGate(epic), "verdict": "approve"}, nil))
	f.restartFactory()

	e := f.waitEpic(epic, func(e epicReply) bool {
		return e.Card.Epic != nil && len(e.Card.Epic.Cards) == 3 && e.Card.Epic.Cards[2].ID != ""
	}).Card.Epic
	a, second, last := e.Cards[0].ID, e.Cards[1].ID, e.Cards[2].ID
	require.Equal(t, "epic/1-login-system", e.Branch)
	dev := f.onDev(a)
	assert.Empty(t, f.cardSessions(second))
	f.commit(dev.Worktree, "a.go", "package login\n\nconst a = 1\n")
	lander := f.readyToLand(a, dev)

	// The commit comes while the Factory is off.
	hooks := t.TempDir()
	started, release := filepath.Join(hooks, "started"), filepath.Join(hooks, "release")
	hook := "#!/bin/sh\ntouch '" + started + "'\nwhile [ ! -e '" + release + "' ]; do sleep 0.05; done\n"
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte(hook), 0o700))
	f.git("config", "core.hooksPath", hooks)
	landed := make(chan error, 1)
	go func() { landed <- f.land(lander, "feat: a") }()
	testutil.Eventually(t, func() bool { _, err := os.Stat(started); return err == nil }, flowWait)
	before := f.events("factory.ready")
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "factory", false))
	require.NoError(t, os.WriteFile(release, nil, 0o600))
	require.NoError(t, <-landed)
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "factory", true))
	f.waitMore("factory.ready", before)
	f.waitCard(a, func(c flowCard) bool { return c.State == "done" })
	f.git("config", "--unset", "core.hooksPath")

	dev = f.onDev(second)
	assert.FileExists(t, filepath.Join(dev.Worktree, "a.go"))
	f.commit(dev.Worktree, "b.go", "package login\n\nconst b = 1\n")
	require.NoError(t, f.land(f.readyToLand(second, dev), "feat: b"))

	accept := f.nextSession(last, "dev")
	var late cardView
	require.NoError(t, f.as(accept.ID, "factory.card-add", map[string]any{"board": b.ID, "title": "Reset", "epic": epic, "why": "The user asked for it."}, &late))
	f.waitCard(last, func(c flowCard) bool { return c.State == "waitsForCard" })
	dev = f.onDev(late.ID)
	f.commit(dev.Worktree, "c.go", "package login\n\nconst c = 1\n")
	lander = f.readyToLand(late.ID, dev)
	f.restartFactory()
	require.NoError(t, f.land(lander, "feat: c"))
	assert.Equal(t, "1", f.git("rev-list", "--count", "main"))

	f.waitCard(last, func(c flowCard) bool { return c.State == "working" })
	f.commit(accept.Worktree, "login.go", "package login\n\nconst sum = a + b + c\n")
	lander = f.readyToLand(last, accept)
	require.ErrorContains(t, f.land(lander, "feat: a login system"), "merge "+e.Branch)
	runGitIn(t, accept.Worktree, "merge", "-q", "--no-edit", e.Branch)
	require.NoError(t, f.land(lander, "feat: a login system"))
	f.waitEpic(epic, func(e epicReply) bool { return e.Card.State == "done" })

	assert.Equal(t, "2", f.git("rev-list", "--count", "main"))
	assert.Equal(t, "README.md a.go b.go c.go login.go", strings.Join(strings.Fields(f.git("ls-tree", "--name-only", "main")), " "))
	assert.NotEmpty(t, f.git("branch", "--list", e.Branch))
	for _, card := range []string{a, second, late.ID} {
		for _, r := range f.cardReply(card).Requests {
			assert.NotEqual(t, "gate", r.Kind, "a card of the shared branch asks nobody")
		}
	}
}
