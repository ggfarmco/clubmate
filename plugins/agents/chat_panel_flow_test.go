package main_test

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const (
	codeSlot           = "editor-nvim.chat"
	wikiChatSlot       = "wiki.chat"
	editorSection      = "editor-nvim"
	chatSessionsNode   = "chat/sessions"
	chatNewNode        = "chat/new"
	chatBackNode       = "chat/back"
	panelNode          = "panel"
	actChatPick        = "chatPick"
	actChatNew         = "chatNew"
	actChatBack        = "chatBack"
	actChatOpen        = "open"
	actSend            = "send"
	reviewTopic        = "editor-nvim.review"
	currentReviewTopic = "editor-nvim.review.current"
	wikiPageTopic      = "wiki.page"
	editorFileTopic    = "editor-nvim.file"
	reasonLast         = "last used here"
	reasonNewest       = "newest"
	newSessionLabel    = "New session"
	newReviewLabel     = "New session for this review"
)

type chatEntry struct {
	Session string `json:"session,omitempty"`
	Picking bool   `json:"picking,omitempty"`
}

func chatItems(t *testing.T, n sdui.Node) []sdui.Item {
	t.Helper()
	lists := slices.DeleteFunc(cardsOf(n, "list"), func(l sdui.Node) bool { return l.ID != chatSessionsNode })
	if len(lists) == 0 {
		return nil
	}
	var items []sdui.Item
	raw, err := json.Marshal(lists[0].Props["items"])
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &items))
	return items
}

func picking(t *testing.T, suggested, caption string) func(sdui.Node) bool {
	return func(n sdui.Node) bool {
		items := chatItems(t, n)
		return len(items) > 1 && items[1].ID == suggested && strings.HasPrefix(items[1].Caption, caption)
	}
}

func chatting(sid string) func(sdui.Node) bool {
	return func(n sdui.Node) bool {
		composers := cardsOf(n, "composer")
		return len(composers) == 1 && strings.HasPrefix(composers[0].ID, sid+"/")
	}
}

func (f *fixture) publish(t *testing.T, topic string, payload any) {
	t.Helper()
	require.NoError(t, f.h.Client(t).Call(t.Context(), "bus.publish", map[string]any{"topic": topic, "payload": payload}, nil))
}

func TestChatPanelPickDoesNotMoveEditor(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"), testutil.EchoPluginDirAs(t, codeManifest))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	var kid struct {
		Session  string `json:"session"`
		Worktree string `json:"worktree"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"repo": repo, "branch": "side", "prompt": "x"}, &kid))
	f.waitBranchChildDone(t, workspace, kid.Session)
	roots := func() []string {
		p, err := f.h.Svc.GetWorkspace(t.Context(), workspace)
		require.NoError(t, err)
		return p.Roots()
	}
	require.Equal(t, []string{repo}, roots())

	f.h.Event(t, workspace, codeSlot, chatSessionsNode, actChatPick, kid.Session)

	f.h.WaitSlot(t, workspace, codeSlot, chatting(kid.Session))
	testutil.Never(t, func() bool { return !slices.Equal(roots(), []string{repo}) }, time.Second)
}

func TestChatPanelStateSurvivesRestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, codeManifest))
	workspace := f.workspace(t, newRepo(t))
	first := f.newSession(t, workspace)
	f.newSession(t, workspace)
	f.h.Event(t, workspace, codeSlot, chatSessionsNode, actChatPick, first)
	f.h.WaitSlot(t, workspace, codeSlot, chatting(first))
	f.h.Event(t, workspace, codeSlot, chatBackNode, actChatBack, nil)
	f.h.WaitSlot(t, workspace, codeSlot, picking(t, first, reasonLast))

	f.restartPlugin(t, workspace)

	f.h.WaitSlot(t, workspace, codeSlot, picking(t, first, reasonLast))
}

func TestChatPanelReadsLegacyCodeKey(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, codeManifest))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	first := f.newSession(t, workspace)
	f.newSession(t, workspace)
	raw, err := json.Marshal(map[string]string{repo: first})
	require.NoError(t, err)
	require.NoError(t, f.h.KV.Set(t.Context(), "agents", "code/"+workspace, raw))

	f.restartPlugin(t, workspace)

	f.h.WaitSlot(t, workspace, codeSlot, chatting(first))
	testutil.Eventually(t, func() bool {
		stored, found, err := f.h.KV.Get(t.Context(), "agents", "chat/"+workspace)
		var chat map[string]chatEntry
		return err == nil && found && json.Unmarshal(stored, &chat) == nil && chat["code:"+repo] == chatEntry{Session: first}
	}, wait)
}

func (f *fixture) scratch(t *testing.T, workspace, root string) {
	t.Helper()
	item := "nvim:" + root
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": workspace, "onScreen": []string{item}, "keys": item, "scratchRoot": root}, nil))
}

func (f *fixture) sideTree(t *testing.T, repo string) string {
	t.Helper()
	dir := filepath.Join(repo, ".worktrees", "side")
	git(t, repo, "worktree", "add", "-q", "-b", "side", dir)
	return dir
}

func (f *fixture) sessionIn(t *testing.T, workspace, worktree string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"worktree": worktree}, &out))
	require.NotEmpty(t, out.Session)
	return out.Session
}

func TestColumnOpenStoresTheSessionOfARoot(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, codeManifest))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	here := f.newSession(t, workspace)
	tree := f.sideTree(t, repo)
	older := f.sessionIn(t, workspace, tree)
	newer := f.sessionIn(t, workspace, tree)
	f.scratch(t, workspace, repo)
	f.h.WaitSlot(t, workspace, codeSlot, chatting(here))
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	open := func(value map[string]any, extra map[string]any) error {
		event := map[string]any{"workspaceId": workspace, "slot": codeSlot, "nodeId": panelNode, "action": actChatOpen, "value": value}
		maps.Copy(event, extra)
		return f.h.Client(t).Call(t.Context(), "ui.event", event, nil)
	}

	require.Error(t, open(map[string]any{"root": tree, "session": here}, nil))
	require.Error(t, open(map[string]any{"root": tree, "session": newer}, map[string]any{"agent": true}))
	require.NoError(t, open(map[string]any{"root": tree, "session": older, "focus": true}, nil))

	assert.Equal(t, older+"/composer", nextFocus(t, c, editorSection, codeSlot))
	f.restartPlugin(t, workspace)
	f.scratch(t, workspace, tree)
	f.h.WaitSlot(t, workspace, codeSlot, chatting(older))
}
