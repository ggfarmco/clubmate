package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/sdui"
)

func TestToolCardsInARowShareAGroupAndItsFirstCardCarriesTheSummary(t *testing.T) {
	t.Parallel()
	card := func(id, kind, status, word string) sdui.Node {
		return sdui.ToolCard(id, sdui.ToolCardProps{Kind: kind, Title: id, Status: status, StatusWord: word})
	}
	compaction := sdui.ToolCard("c", sdui.ToolCardProps{Kind: "other", Title: "Compacted", Standalone: true})
	nodes := groupToolCards([]sdui.Node{
		sdui.Message("user", "go", nil),
		card("r1", "read", "completed", ""),
		card("x1", "execute", "failed", "refused"),
		card("s1", "search", "failed", ""),
		card("r2", "read", "completed", ""),
		card("a1", "agent", "in_progress", ""),
		card("r3", "read", "completed", ""),
		compaction,
		card("e1", "edit", "completed", ""),
		sdui.MutedText("Turn ended"),
		card("e2", "edit", "completed", ""),
	})

	groups := map[string]string{}
	summaries := map[string]any{}
	for _, n := range nodes {
		if g, ok := n.Props["group"].(string); ok {
			groups[n.ID] = g
		}
		if s, ok := n.Props["groupSummary"]; ok {
			summaries[n.ID] = s
		}
	}
	assert.Equal(t, map[string]string{
		"r1": "r1/actions", "x1": "r1/actions", "s1": "r1/actions", "r2": "r1/actions",
		"a1": "a1/actions", "r3": "r3/actions", "c": "c/actions", "e1": "e1/actions", "e2": "e2/actions",
	}, groups)
	assert.Equal(t, map[string]any{"r1": toolGroupSummary{Count: 4, Text: "4 actions: read 2 files, 1 search, 1 command", Failed: 1}}, summaries)
}

func TestGroupSummaryOrdersKindsByCountThenByKind(t *testing.T) {
	t.Parallel()
	kinds := func(ks ...string) []sdui.Node {
		var out []sdui.Node
		for _, k := range ks {
			out = append(out, sdui.ToolCard(k, sdui.ToolCardProps{Kind: k, Title: k}))
		}
		return out
	}
	cases := []struct {
		kinds []string
		want  string
	}{
		{[]string{"other", "switch_mode", "agent", "think", "move", "delete", "edit", "execute", "fetch", "search", "read"}, "11 actions: read 1 file, 1 search, 1 fetch, 1 command, edited 1 file, deleted 1 file, moved 1 file, 1 thought, 1 agent, 1 mode switch, 1 other tool"},
		{[]string{"fetch", "edit", "edit", "unknown", "mcp"}, "5 actions: edited 2 files, 2 other tools, 1 fetch"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, summarizeGroup(kinds(c.kinds...)).Text)
	}
}

func TestTranscriptEntriesCarryThePluginsToolGroup(t *testing.T) {
	t.Parallel()
	tool := func(seq, id, kind string) string {
		return `{"turn":1,"seq":` + seq + `,"kind":"session/update","payload":{"sessionUpdate":"tool_call","toolCallId":"` + id + `","kind":"` + kind + `","title":"` + id + `","status":"completed"}}`
	}
	s, _ := seqSession(t, seqPrompt, tool("2", "t1", "read"), tool("3", "t2", "edit"), tool("4", "t3", "agent"), tool("5", "t4", "read"),
		`{"turn":1,"seq":6,"kind":"session/update","payload":{"sessionUpdate":"tool_call","toolCallId":"h1","name":"`+openItemsTool+`","kind":"other","title":"Open items","status":"completed"}}`,
		tool("7", "t5", "read"),
		`{"turn":1,"seq":8,"kind":"session/update","payload":{"sessionUpdate":"agent_message_chunk","messageId":"m1","content":{"type":"text","text":"ok"}}}`,
		tool("9", "t6", "read"))

	got := map[string]string{}
	for _, en := range s.view(0).Entries {
		raw, _ := json.Marshal(en)
		var wire struct {
			Group string `json:"toolGroup"`
		}
		_ = json.Unmarshal(raw, &wire)
		if en.Kind == entryTool {
			got[en.ID] = wire.Group
		}
	}
	assert.Equal(t, map[string]string{"t1": "t1", "t2": "t1", "t3": "t3", "t4": "t4", "h1": "", "t5": "t4", "t6": "t6"}, got)
}
