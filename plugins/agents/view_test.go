package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/internal/shortcuttest"
)

func nodesOf(n sdui.Node, typ string) []sdui.Node {
	var out []sdui.Node
	if n.Type == typ {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, nodesOf(c, typ)...)
	}
	return out
}

func rawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

func TestSidebarGroupsByWorktree(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rows := []sessionRow{
		{Rec: &record{ID: "agt_1", Worktree: "/r/a", Agent: agentClaude, Title: "Refunds", Status: statusWaiting}, Activity: "go test", Branch: repocache.Label("(detached 03a9ff5f)"), Detached: true},
		{Rec: &record{ID: "agt_2", Worktree: "/r/b", Agent: agentClaude, Title: "Auth", Status: statusDone, UpdatedAt: now.Add(-12 * time.Minute)}, Notify: notifyMuted, Branch: "feat/auth"},
		{Rec: &record{ID: "agt_3", Worktree: "/r/a", Agent: agentClaude, Status: statusClosed, UpdatedAt: now}},
		{Rec: &record{ID: "agt_4", Worktree: "/r/b", Agent: agentClaude, Title: "Docs", Status: statusDone, Asks: true, UpdatedAt: now}},
		{Rec: &record{ID: "agt_5", Worktree: "/r/c", lineage: lineage{ParentSession: "agt_gone"}, Agent: agentClaude, Status: statusClosed, UpdatedAt: now}},
	}
	tree := sidebarView(rows, "agt_2", nil, now, "/r/a", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	require.NoError(t, internalsdui.Validate(tree))

	groups := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	require.Len(t, groups, 3)
	assert.Equal(t, []string{"detached · 03a9ff5f", "feat/auth", "Closed"}, []string{groups[0].Label, groups[1].Label, groups[2].Label})
	assert.Equal(t, "2", groups[2].Detail)
	assert.Equal(t, []bool{true, false}, []bool{groups[0].Faint, groups[1].Faint})
	assert.Equal(t, []string{"1", "2"}, []string{groups[0].Detail, groups[1].Detail})
	assert.Equal(t, []string{"middle", "middle"}, []string{groups[0].Truncate, groups[1].Truncate})
	a, b := groups[0].Children, groups[1].Children
	require.Len(t, a, 1)
	require.Len(t, b, 2)
	assert.Equal(t, []string{"agt_1", "agt_2", "agt_4"}, []string{a[0].ID, b[0].ID, b[1].ID})
	assert.Equal(t, groupPrefix+closedKey, groups[2].ID)
	assert.False(t, groups[2].Expanded)
	assert.Empty(t, groups[2].Children)
	assert.Equal(t, []string{"", ""}, []string{a[0].Detail, b[0].Detail})
	assert.Equal(t, "Muted\n"+timeHelp(rows[1].Rec.UpdatedAt, now), b[0].Help)
	assert.Equal(t, []string{"warning", ""}, []string{a[0].Tone, b[0].Tone})
	assert.Equal(t, []string{actNotifyNeeds, actNotifyMuted, actClose, actDelete}, menuActions(a[0].Menu))
}

func menuActions(menu []sdui.MenuEntry) []string {
	out := make([]string, len(menu))
	for i, m := range menu {
		out[i] = m.Action
	}
	return out
}

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	at   time.Time
	f    func()
	dead bool
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	tm := &fakeTimer{at: c.now.Add(d), f: f}
	c.timers = append(c.timers, tm)
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		live := !tm.dead
		tm.dead = true
		return live
	}
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []*fakeTimer
	rest := c.timers[:0]
	for _, tm := range c.timers {
		switch {
		case tm.dead:
		case !tm.at.After(c.now):
			tm.dead = true
			due = append(due, tm)
		default:
			rest = append(rest, tm)
		}
	}
	c.timers = rest
	c.mu.Unlock()
	for _, tm := range due {
		tm.f()
	}
}

func TestDropImageData(t *testing.T) {
	t.Parallel()
	entries := []*entry{{Kind: entryUser, Content: []json.RawMessage{rawJSON(t, acp.ContentBlock{Type: "text", Text: "see"}), rawJSON(t, acp.ContentBlock{Type: "image", Data: "AAAA", MimeType: "image/jpeg"})}}}
	dropImageData(entries)
	assert.JSONEq(t, `{"type":"image","mimeType":"image/jpeg"}`, string(entries[0].Content[1]))
}

func TestCloseBusyAsksWhileATurnRuns(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "agt_run", Status: statusRunning},
		{ID: "agt_wait", Status: statusWaiting},
		{ID: "agt_p", Status: statusDone},
		{ID: "agt_c", Status: statusIdle, lineage: lineage{ParentSession: "agt_p"}},
		{ID: "agt_g", Status: statusRunning, lineage: lineage{ParentSession: "agt_c"}},
		{ID: "agt_both", Status: statusRunning},
		{ID: "agt_ask", Status: statusDone, lineage: lineage{ParentSession: "agt_both"}, AsksParent: true},
		{ID: "agt_idle", Status: statusDone},
		{ID: "agt_gone", Status: statusClosed, lineage: lineage{ParentSession: "agt_idle"}},
		{ID: "agt_closed", Status: statusClosed},
		{ID: "agt_late", Status: statusRunning, lineage: lineage{ParentSession: "agt_closed"}},
	}
	for id, want := range map[string]string{
		"agt_run":    busySelf,
		"agt_wait":   busySelf,
		"agt_p":      busyChild,
		"agt_both":   busyBoth,
		"agt_idle":   "",
		"agt_closed": busyChild,
	} {
		rec := recs[slices.IndexFunc(recs, func(r record) bool { return r.ID == id })]
		assert.Equal(t, busyResult{Busy: want != "", Message: want}, closeBusy(rec, kidsOf(recs)), id)
	}
}

func TestViewShortcutsDeclared(t *testing.T) {
	t.Parallel()
	options := make([]elicitOption, maxOptionShortcut+1)
	for i := range options {
		options[i] = elicitOption{Value: strconv.Itoa(i), Label: strconv.Itoa(i)}
	}
	toggle, ok := contextButton(screen{View: transcriptView{Session: record{ID: "agt_1", Agent: agentClaude, AgentSessionID: "s"}}})
	require.True(t, ok)
	en := &entry{Options: []acp.PermissionOption{{OptionID: "once", Kind: "allow_once"}, {OptionID: "always", Kind: "allow_always"}, {OptionID: "reject", Kind: "reject_once"}, {OptionID: "never", Kind: "reject_always"}}}
	card := sdui.PermissionCard("p", "permission-1", sdui.PermissionCardProps{Text: "Run?", Options: permissionOptions("ws", en, toolFields{})})
	fields := []elicitField{{Key: "q", Type: fieldChoice, Options: options}}
	shortcuttest.RequireDeclared(t, append(fieldNodes("q", fields, labelsEnglish, nil, optionAsides{}, ""), toggle, card)...)
}
