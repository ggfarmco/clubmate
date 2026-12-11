package main

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var blockNow = time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)

func gatedTool(t *testing.T, id string, turn int, mark *gateMark) *entry {
	t.Helper()
	tool := map[string]json.RawMessage{"toolCallId": rawJSON(t, id), "kind": rawJSON(t, "execute"), "title": rawJSON(t, "git push origin fix/cart"), "status": rawJSON(t, "pending"), "rawInput": rawJSON(t, map[string]any{"command": "git push origin fix/cart"})}
	if mark != nil {
		tool["gate"] = rawJSON(t, mark)
	}
	return &entry{Kind: entryTool, ID: id, Turn: turn, Tool: tool, toolName: "Bash"}
}

func pushHold(caption string) callMark {
	return callMark{Gate: "gt_push", Name: "git push", Repo: "shop", Round: 1, Of: 2, Caption: caption}
}

func TestHeldSubagentCallCopiesItsTool(t *testing.T) {
	t.Parallel()
	en := gatedTool(t, "s1", 1, &gateMark{State: callStateHeld, Holds: []callMark{pushHold("")}})
	sub := &subagent{entry: &entry{Turn: 1}, entries: []*entry{en}, index: map[string]int{key(entryTool, "s1"): 0}}
	copies := heldInside(sub)
	require.Len(t, copies, 1)
	update := rawJSON(t, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "s1", "status": "failed", "gate": gateMark{State: callStateRefd, Round: 1}})

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 2000 {
			sub.tool(false, update, blockNow)
		}
	})
	wg.Go(func() {
		for range 2000 {
			_ = markOf(copies[0])
			_, _ = callShown(copies[0])
		}
	})
	wg.Wait()
}
