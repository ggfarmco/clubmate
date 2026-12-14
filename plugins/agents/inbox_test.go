package main

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

var inboxT0 = time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)

func inboxAt(s int) time.Time { return inboxT0.Add(time.Duration(s) * time.Second) }

func inboxInfo(rec record, since int) sessionInfo {
	rec.CreatedAt, rec.UpdatedAt = inboxT0, inboxAt(100)
	info := sessionInfo{record: &rec, NeedsYou: needsYou(rec)}
	if info.NeedsYou {
		at := inboxAt(since)
		info.NeedsYouSince = &at
	}
	return info
}

func TestSidebarNeedsYouIgnoresFold(t *testing.T) {
	t.Parallel()
	recs := []record{
		{ID: "agt_w", Worktree: orderHome, Status: statusWaiting},
	}
	infos := make([]sessionInfo, 0, len(recs))
	rows := make([]sessionRow, 0, len(recs))
	for i, rec := range recs {
		infos = append(infos, inboxInfo(rec, 10+i))
		rows = append(rows, sessionRow{Rec: infos[i].record})
	}
	setGroups(infos)
	var memo inboxMemo
	memo.apply("ws", infos)
	folded := map[string]bool{inboxNeedsKey: true}
	tree := nodesOf(sidebarView(rows, "", folded, inboxAt(90), orderHome, map[string]string{orderHome: homeListGroup}, sidebarSearch{}, 0, sidebarPlus{}, inboxOf(infos)), "tree")[0]
	items := tree.Props["items"].([]sdui.TreeItem)
	needs := items[0]
	require.Equal(t, groupPrefix+inboxNeedsKey, needs.ID)
	assert.True(t, needs.Expanded)
	assert.True(t, needs.Fixed)
	require.Len(t, needs.Children, 1)
	assert.Equal(t, "agt_w", needs.Children[0].MirrorOf)
	require.Len(t, items, 2)
	assert.Equal(t, groupPrefix+orderHome, items[1].ID)
	assert.True(t, items[1].Fixed)
}

func TestCollapseOfNeedsYouIsNotStored(t *testing.T) {
	t.Parallel()
	p := &workspaceUI{collapsed: map[string]bool{}, folds: true}
	a := &app{host: scriptedHost(t, func(string, string) any { return nil }), ui: map[string]*workspaceUI{"ws": p}}
	for _, id := range []string{inboxNeedsKey, closedKey} {
		require.NoError(t, a.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws", Slot: sidebarSlot, Action: actCollapse, Value: json.RawMessage(strconv.Quote(groupPrefix + id))}))
	}
	assert.Equal(t, map[string]bool{closedKey: true}, p.collapsed)
}

func TestInboxExpandSurvivesRestart(t *testing.T) {
	t.Parallel()
	h := kvHost(t)
	first := &app{host: h, ui: map[string]*workspaceUI{}}
	require.NoError(t, first.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws", Slot: sidebarSlot, Action: actSelect, Value: json.RawMessage(strconv.Quote(inboxMoreKey + "open"))}))

	restarted := &app{host: h, ui: map[string]*workspaceUI{}}
	more, err := restarted.inboxMore(t.Context(), "ws")
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"open": true}, more)
}

func kvHost(t *testing.T) *pluginsdk.Host {
	t.Helper()
	var mu sync.Mutex
	stored := map[string]json.RawMessage{}
	coreSide, pluginSide := net.Pipe()
	core := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		var p struct {
			Key   string
			Value json.RawMessage
		}
		if req.Params != nil {
			_ = json.Unmarshal(*req.Params, &p)
		}
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case "storage.set":
			stored[p.Key] = p.Value
		case "storage.get":
			if v, ok := stored[p.Key]; ok {
				return map[string]any{"found": true, "value": v}, nil
			}
		}
		return nil, nil
	}))
	t.Cleanup(func() { core.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{
			Init: func(_ context.Context, h *pluginsdk.Host) error {
				ready <- h
				return nil
			},
		})
	}()
	require.NoError(t, core.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "test"}, nil))
	return <-ready
}
