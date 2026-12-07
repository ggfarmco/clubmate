package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestRowMarkToneFromViews(t *testing.T) {
	t.Parallel()
	var tools worktreeTools
	for topic, payload := range map[string]string{
		nvimInstancesTopic:     `{"workspace":"ws","instances":[{"root":"/r/a","state":"running"},{"root":"/r/b","state":"running"},{"root":"/r/c","state":"running"}]}`,
		terminalInstancesTopic: `{"workspace":"ws","instances":[{"id":"t1","root":"/r/a"}]}`,
	} {
		_, ok := tools.apply(topic, json.RawMessage(payload))
		require.True(t, ok)
	}
	screen := contract.UIScreen{
		Views:       []string{"editor-nvim:/r/a", "editor-nvim:/r/b", "terminals:t1"},
		ViewsBehind: []string{"editor-nvim:/r/c"},
		ViewsKeys:   "editor-nvim:/r/b",
	}
	tone := func(root, mark string) string {
		r := tools.of("ws")
		r.screen = screen
		for _, m := range r.marks(root) {
			if m.ID == mark {
				return m.State
			}
		}
		return ""
	}

	assert.Equal(t, sdui.MarkFront, tone("/r/a", markNvim))
	assert.Equal(t, sdui.MarkKeys, tone("/r/b", markNvim))
	assert.Equal(t, sdui.MarkFull, tone("/r/c", markNvim))
	assert.Equal(t, sdui.MarkFront, tone("/r/a", markTerminals))
}

func TestSessionInViewsBehindNotUnloaded(t *testing.T) {
	t.Parallel()
	a := &app{
		ui:      map[string]*workspaceUI{"w": {selected: "stored", restored: true}},
		present: map[string]bool{"w": true},
		screens: map[string]contract.UIScreen{"w": {
			Views:       []string{"agents:session/front", "agents:page/ask:owner/req", "editor-nvim:/r"},
			ViewsBehind: []string{"agents:session/behind"},
		}},
	}

	assert.Equal(t, map[string]bool{"stored": true, "front": true, "owner": true, "behind": true}, a.shownSessions())
}

func TestEditorFilePerRoot(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState()}

	assert.True(t, a.setEditorFile(editorFile{Workspace: "w", Root: "/r/a", Path: "/r/a/x.go"}))
	assert.True(t, a.setEditorFile(editorFile{Workspace: "w", Root: "/r/b", Path: "/r/b/y.go"}))
	assert.False(t, a.setEditorFile(editorFile{Workspace: "w", Root: "/r/b", Path: "/r/b/y.go"}))

	assert.Equal(t, []string{"/r/a/x.go", "/r/b/y.go", ""}, []string{a.editorFile("w", "/r/a"), a.editorFile("w", "/r/b"), a.editorFile("w", "/r/c")})
}

func TestCodeChatContextFromNvimInViews(t *testing.T) {
	t.Parallel()
	screen := contract.UIScreen{Views: []string{"agents:session/s1", "editor-nvim:/r/a"}}

	cc, ok := viewChatContext(screen, "/r/a")
	_, other := viewChatContext(screen, "/r/b")

	assert.Equal(t, chatContext{Slot: codeSlot, Key: codeChatPrefix + "/r/a", Root: "/r/a", Scratch: true}, cc)
	assert.True(t, ok)
	assert.False(t, other)
}
