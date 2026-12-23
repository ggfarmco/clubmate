package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (f *flow) git(args ...string) string {
	f.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", f.repo}, args...)...).CombinedOutput()
	require.NoError(f.t, err, string(out))
	return strings.TrimSpace(string(out))
}

func (f *flow) land(s flowRow, message string) error {
	return f.as(s.ID, "git.land", map[string]any{"path": s.Worktree, "message": message}, nil)
}

func (f *flow) readyToLand(part string, dev flowRow) {
	f.t.Helper()
	name := "part" + part[strings.LastIndex(part, ".")+1:]
	f.commit(dev.Worktree, name+".go", "package login\n\nconst "+name+" = 1\n")
	f.stepDone(dev.ID, part, "qa", name+" is built.")
	qa := f.nextSession(part, "qa")
	f.stepDone(qa.ID, part, "merge", "No findings.")
	f.waitCard(part, func(c flowCard) bool { return c.Landing != nil && c.Landing.Asked })
}

func TestABigCardIsBuiltInPartsAndLandsOnce(t *testing.T) {
	f := newFlow(t)
	var b boardView
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Dev", "repo": f.repo}, &b))
	for name, role := range map[string]string{"Archie": "Architect", "Dev-1": "Developer", "Dev-2": "Developer", "Dev-3": "Developer", "Quinn": "QA", "Sam": "Security"} {
		require.NoError(t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{role}}, nil))
	}
	require.NoError(t, f.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	orchestrator := f.outsideSession()
	trigger := map[string]any{"name": "Card done", "on": "factory.card.done", "command": "agents.hub-post", "args": `{"channel":"workspace","text":"card {{payload.card}} landed as {{payload.commit}}"}`}
	require.NoError(t, f.as(orchestrator, "triggers.add", trigger, nil))

	var made cardView
	require.NoError(t, f.user("factory.card-add", map[string]any{"title": "A login system", "text": "Login, logout, reset.", "board": b.ID}, &made))
	card := made.ID
	require.NoError(t, f.user("factory.move", map[string]any{"card": card, "step": "architect"}, nil))
	architect := f.nextSession(card, "architect")
	cut := func(key string, lines int, after ...string) map[string]any {
		return map[string]any{"key": key, "title": "Part " + key, "text": "Build " + key + ".", "files": []string{key + ".go"}, "after": after, "lines": lines}
	}
	require.NoError(t, f.as(architect.ID, "factory.step-done", map[string]any{"card": card, "next": "dev", "notes": "Four parts.", "parts": []map[string]any{
		cut("a", 900), cut("b", 1200, "a"), cut("c", 1400, "a"), cut("d", 800, "b"),
	}}, nil))

	a := f.nextSession(card+".1", "dev")
	f.waitCard(card, func(c flowCard) bool { return c.State == "parts" })
	assert.Empty(t, f.cardSessions(card+".2"))
	f.readyToLand(card+".1", a)
	require.NoError(t, f.land(a, "feat: a"))

	second, third := f.nextSession(card+".2", "dev"), f.nextSession(card+".3", "dev")
	assert.FileExists(t, filepath.Join(second.Worktree, "part1.go"))
	f.readyToLand(card+".3", third)
	assert.Empty(t, f.cardSessions(card+".4"))

	hooks := t.TempDir()
	started, release := filepath.Join(hooks, "started"), filepath.Join(hooks, "release")
	hook := "#!/bin/sh\ntouch '" + started + "'\nwhile [ ! -e '" + release + "' ]; do sleep 0.05; done\n"
	require.NoError(t, os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte(hook), 0o700))
	f.git("config", "core.hooksPath", hooks)
	landed := make(chan error, 1)
	go func() { landed <- f.land(third, "feat: c") }()
	testutil.Eventually(t, func() bool { _, err := os.Stat(started); return err == nil }, flowWait)
	before := f.events("factory.ready")
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "factory", false))
	require.NoError(t, os.WriteFile(release, nil, 0o600))
	require.NoError(t, <-landed)
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "factory", true))
	f.waitMore("factory.ready", before)
	f.waitCard(card+".3", func(c flowCard) bool { return c.State == "done" })
	assert.Empty(t, f.cardSessions(card+".4"))

	f.readyToLand(card+".2", second)
	require.NoError(t, f.land(second, "feat: b"))
	fourth := f.nextSession(card+".4", "dev")
	assert.FileExists(t, filepath.Join(fourth.Worktree, "part2.go"))
	f.readyToLand(card+".4", fourth)
	require.NoError(t, f.land(fourth, "feat: d"))
	assert.Equal(t, "1", f.git("rev-list", "--count", "main"))

	assembly := f.nextSession(card, "dev")
	f.commit(assembly.Worktree, "login.go", "package login\n\nconst sum = part1 + part2 + part3 + part4\n")
	f.stepDone(assembly.ID, card, "qa", "Put together.")
	f.stepDone(f.nextSession(card, "qa").ID, card, "security", "The seams hold.")
	security := f.nextSession(card, "security")
	f.stepDone(security.ID, card, "merge", "No findings.")
	f.waitCard(card, func(c flowCard) bool { return c.Landing != nil && c.Landing.Asked })
	require.NoError(t, f.land(security, "feat: a login system"))
	done := f.waitCard(card, func(c flowCard) bool { return c.State == "done" })

	assert.Equal(t, "2", f.git("rev-list", "--count", "main"))
	assert.Equal(t, "README.md login.go part1.go part2.go part3.go part4.go", strings.Join(strings.Fields(f.git("ls-tree", "--name-only", "main")), " "))
	f.waitHub(orchestrator, "card "+card+" landed as "+done.Landing.Commit)
	testutil.Eventually(t, func() bool { return f.sessionsPerStep(card)["retro"] > 0 }, flowWait)
	assert.Equal(t, 1, f.events("factory.card.done"))
	for _, part := range []string{".1", ".2", ".3", ".4"} {
		assert.Equal(t, map[string]int{"dev": 1, "qa": 1}, f.sessionsPerStep(card+part))
	}
}
