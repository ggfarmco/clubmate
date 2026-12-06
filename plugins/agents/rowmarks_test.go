package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestWorktreeRowShowsNvimMarkTone(t *testing.T) {
	t.Parallel()
	var tools worktreeTools
	for topic, payload := range map[string]string{
		nvimInstancesTopic:     `{"workspace":"ws","instances":[{"root":"/r/a","session":"s1","state":"running"},{"root":"/r/c","state":"exited"}]}`,
		terminalInstancesTopic: `{"workspace":"ws","instances":[{"id":"t1","root":"/r/a"},{"id":"t2","root":"/r/a"},{"id":"t3","root":"/r/a","exited":true}]}`,
	} {
		ws, ok := tools.apply(topic, json.RawMessage(payload))
		require.True(t, ok)
		require.Equal(t, "ws", ws)
	}
	marks := func(root string, screen contract.UIScreen) map[string]sdui.RowMark {
		r := tools.of("ws")
		r.screen = screen
		out := map[string]sdui.RowMark{}
		for _, m := range r.marks(root) {
			out[m.ID] = m
		}
		return out
	}

	quiet := marks("/r/a", contract.UIScreen{})
	assert.Equal(t, sdui.MarkQuiet, quiet[markNvim].State)
	assert.Equal(t, sdui.RowMark{ID: markTerminals, Icon: termMarkIcon, Text: "2", State: sdui.MarkQuiet, Action: actMarkTerminals, Label: "Terminals"}, quiet[markTerminals])
	assert.Equal(t, sdui.MarkFront, marks("/r/a", contract.UIScreen{OnScreen: []string{"nvim:/r/a"}})[markNvim].State)
	assert.Equal(t, sdui.MarkFull, marks("/r/a", contract.UIScreen{OnScreen: []string{"session:s1"}, Behind: []string{"nvim:/r/a"}})[markNvim].State)
	keys := marks("/r/a", contract.UIScreen{OnScreen: []string{"nvim:/r/a", "terminal:t2"}, Keys: "terminal:t2"})
	assert.Equal(t, sdui.MarkFront, keys[markNvim].State)
	assert.Equal(t, sdui.MarkKeys, keys[markTerminals].State)
	exited := marks("/r/c", contract.UIScreen{})
	assert.Equal(t, sdui.RowMark{ID: markNvim, Icon: nvimMarkIcon, State: sdui.MarkStart, Action: actMarkNvim, Label: startNvimWord}, exited[markNvim])
	assert.NotContains(t, exited, markTerminals)
}

func TestRowMenuHasFolderActions(t *testing.T) {
	t.Parallel()
	repo, plain, linked := t.TempDir(), t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(linked, ".git"), []byte("gitdir: "+repo), 0o600))
	r := rowTools{folders: []string{repo, plain}, workspace: "shop", terminals: []terminalInstance{{ID: "t1", Root: repo}}}
	labels := func(root string) []string {
		var out []string
		for _, e := range r.menu(root) {
			out = append(out, e.Label)
		}
		return out
	}

	assert.Equal(t, []string{"Start nvim", "Open terminal", "Terminals…", "New session in…", "Switch branch…", "New worktree…", "Clean up worktrees…", "Add a folder to shop…", "Remove from shop…", "Reveal in Finder"}, labels(repo))
	assert.Equal(t, []string{"Start nvim", "Open terminal", "New session in…", "Clean up worktrees…", "Reveal in Finder"}, labels(linked))
	assert.Equal(t, []string{"Start nvim", "Open terminal", "New session in…", "Add repos…", "Add a folder to shop…", "Remove from shop…", "Reveal in Finder"}, labels(plain))
	clients := map[string]string{}
	for _, e := range r.menu(repo) {
		if e.ClientAction != "" {
			clients[e.Label] = e.ClientAction
		}
	}
	assert.Equal(t, map[string]string{"Switch branch…": clientSwitchBranch, "New worktree…": clientNewWorktree, "Add a folder to shop…": clientAddFolder}, clients)
}

func TestCleanUpFromALinkedWorktreeOwnsItsFolder(t *testing.T) {
	t.Parallel()
	repo, other := t.TempDir(), t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "i"}} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	linked := filepath.Join(t.TempDir(), "feat")
	out, err := exec.Command("git", "-C", repo, "worktree", "add", "-q", "-b", "feat", linked).CombinedOutput()
	require.NoError(t, err, string(out))

	assert.Equal(t, repo, owningFolder(t.Context(), []string{other, repo}, linked))
	assert.Empty(t, owningFolder(t.Context(), []string{other}, linked))
}
