package main_test

import (
	"encoding/json"
	"flag"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

var _ = flag.Bool("update", false, "rewrite the store contract fixtures")

var (
	cursorRe    = regexp.MustCompile(`"cursor":\s*"[^"]*"`)
	workspaceRe = regexp.MustCompile(`prj_[0-9a-f]{16}`)
)

func TestStoreContractFixtures(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	first := e.add("Plan the release", map[string]any{"description": "Steps:\n- build\n- ship", "priority": "high", "tags": []string{"release"}})
	second := e.add("Write the docs", map[string]any{"status": "idea", "priority": "low"})
	third := e.add("Fix the crash", map[string]any{"status": "todo"})
	e.must(e.agent("agt_00000000000000a1", "backlog.claim", map[string]any{"id": third.ID}))
	e.must(e.user("backlog.update", map[string]any{"id": first.ID, "note": "waits for QA", "links": []map[string]any{{"kind": "blocks", "task": second.ID}}}))
	for _, status := range []string{"done", "not_now"} {
		e.must(e.user("backlog.update", map[string]any{"id": e.add("Closed as "+status, nil).ID, "status": status}))
	}
	e.must(e.user("backlog.close", map[string]any{"id": e.add("Closed as wont_do", nil).ID, "reason": "superseded"}))

	var list json.RawMessage
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": map[string]any{"since": ""}}, &list))
	patterns := map[*regexp.Regexp]string{cursorRe: `"cursor": "cursor"`, workspaceRe: "prj_00000000000000f1"}
	storecontract.Check(t, "./plugins/backlog", "backlog-list.json", storecontract.Scrub(t, list, patterns))

	tree := e.h.WaitSlot(t, e.p, "backlog.sidebar", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), "Fix the crash")
	})
	treeRaw, err := json.Marshal(tree)
	require.NoError(t, err)
	view := []pluginsdk.SlotView{{WorkspaceID: e.p, Slot: "backlog.sidebar", Owner: "backlog", Rev: 1, Tree: treeRaw}}
	storecontract.CheckSlots(t, "./plugins/backlog", "sdui-slots.json", "backlog", storecontract.Scrub(t, mustMarshal(t, view), patterns))
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
