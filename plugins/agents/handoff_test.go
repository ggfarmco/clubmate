package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func TestHandoffBrief(t *testing.T) {
	t.Parallel()
	view := transcriptView{
		Session: record{ID: "agt_1", Title: "Refunds", Worktree: "/r/a"},
		Turns:   []turnInfo{{Turn: 1, StopReason: "end_turn"}, {Turn: 2, CheckpointSha: "abc", StopReason: "cancelled"}},
		Entries: []*entry{
			{Kind: entryUser, Turn: 1, Text: "fix refunds"},
			{Kind: entryThought, Turn: 1, Text: "secret"},
			{Kind: entryAgent, Turn: 1, Text: "fixed"},
			{Kind: entryUser, Turn: 2, Text: strings.Repeat("é", handoffPieceLimit+5)},
		},
	}

	tests := []struct {
		name string
		view transcriptView
		note string
		task string
		want []string
		not  []string
	}{
		{"no prompts gives the note", transcriptView{}, "go", "", []string{"go"}, nil},
		{
			"digest",
			view,
			"",
			"",
			[]string{
				`continue agent session "Refunds" (agt_1) in /r/a`,
				"agents_transcript session=agt_1",
				"Task (turn 1):\nfix refunds",
				"Last prompt (turn 2):\n" + strings.Repeat("é", handoffPieceLimit) + "…",
				"Last reply (turn 1):\nfixed",
				"Last turn 2: cancelled, checkpoint abc taken before it.",
				handoffDefault,
			},
			[]string{"secret", strings.Repeat("é", handoffPieceLimit+1)},
		},
		{"note replaces the default", view, "ship it", "", []string{"\n\nship it"}, []string{handoffDefault}},
		{
			"a chain keeps the first task",
			transcriptView{Session: record{ID: "agt_2"}, Entries: []*entry{{Kind: entryUser, Turn: 1, Text: "[Clubmate handoff] older brief"}, {Kind: entryAgent, Turn: 1, Text: "read it"}}},
			"",
			"fix refunds",
			[]string{"Task (from the first session before its handoffs):\nfix refunds", "Last reply (turn 1):\nread it"},
			[]string{"older brief", "Last prompt"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := handoffBrief(tt.view, tt.note, tt.task)
			for _, w := range tt.want {
				assert.Contains(t, got, w)
			}
			for _, n := range tt.not {
				assert.NotContains(t, got, n)
			}
		})
	}
}

func TestHandoffLinks(t *testing.T) {
	t.Parallel()
	closed := transcriptView{Session: record{ID: "agt_1", Status: statusClosed, lineage: lineage{HandoffTo: "agt_2"}}}
	old := mainView(screen{View: closed, Continued: &handoffNext{Session: "agt_2", Text: continuedText, State: "Running"}})
	gone := mainView(screen{View: closed, Continued: &handoffNext{Text: continuedDeleted}})
	fresh := mainView(screen{View: transcriptView{Session: record{ID: "agt_2", Status: statusIdle, lineage: lineage{HandoffFrom: "agt_1"}}}, Composer: "agt_2/composer/0"})

	open := nodesOf(old, "button")[slices.IndexFunc(nodesOf(old, "button"), func(b sdui.Node) bool { return b.ID == "agt_1/"+handoffToNode })]
	assert.Equal(t, sdui.VariantPrimary, open.Props["variant"])
	assert.Equal(t, "cmd+return", open.Props["shortcut"])
	assert.True(t, slices.ContainsFunc(nodesOf(old, "text"), func(n sdui.Node) bool { return n.Props["text"] == "Continued in a new session · Running" }))
	assert.Empty(t, buttonIDs(old, actRetry))
	assert.Empty(t, buttonIDs(gone, actOpenHandoff))
	assert.Empty(t, buttonIDs(gone, actRetry))
	assert.Equal(t, []string{"agt_2/" + handoffFromNode}, buttonIDs(fresh, actOpenHandoff))
}

func TestContinuedFollowsTheChain(t *testing.T) {
	t.Parallel()
	add := func(a *app, rec record) {
		a.sessions[rec.ID] = newSession(rec, nil, true, func(string, bool) {})
	}
	closedTo := func(id, title, to string) record {
		return record{ID: id, Title: title, Status: statusClosed, lineage: lineage{HandoffTo: to}}
	}
	long := strings.Repeat("я", 60)
	tests := []struct {
		name string
		recs []record
		want *handoffNext
	}{
		{"not handed off", []record{{ID: "a", Title: "T", Status: statusClosed}}, nil},
		{"running successor", []record{closedTo("a", "T", "b"), {ID: "b", Title: "T", Status: statusRunning}}, &handoffNext{Session: "b", Text: continuedText, State: "Running"}},
		{"renamed successor", []record{closedTo("a", "T", "b"), {ID: "b", Title: long, Status: statusIdle}}, &handoffNext{Session: "b", Text: "Continued in “" + strings.Repeat("я", 47) + "…”", State: "Idle"}},
		{"chain opens the last", []record{closedTo("a", "T", "b"), closedTo("b", "T", "c"), {ID: "c", Title: "T", Status: statusDone}}, &handoffNext{Session: "c", Text: "Continued after 2 handoffs", State: "Done"}},
		{"a reopened session ends the chain", []record{closedTo("a", "T", "b"), {ID: "b", Title: "T", Status: statusIdle, lineage: lineage{HandoffTo: "c"}}, {ID: "c", Title: "T", Status: statusRunning}}, &handoffNext{Session: "b", Text: continuedText, State: "Idle"}},
		{"closed successor is plain", []record{closedTo("a", "T", "b"), {ID: "b", Title: "T", Status: statusClosed}}, &handoffNext{Session: "b", Text: continuedText, State: "Closed", Plain: true}},
		{"deleted successor", []record{closedTo("a", "T", "b")}, &handoffNext{Text: continuedDeleted}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a := &app{registry: newRegistry()}
			for _, rec := range tt.recs {
				add(a, rec)
			}
			assert.Equal(t, tt.want, a.continuedOf(tt.recs[0]))
		})
	}
}

func TestHandoffChainList(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry()}
	recs := []record{
		{ID: "a", Title: "T", Status: statusClosed, lineage: lineage{HandoffTo: "b"}},
		{ID: "b", Title: "T", Status: statusClosed, lineage: lineage{HandoffFrom: "a", HandoffTo: "c"}},
		{ID: "c", Title: "T", Status: statusRunning, lineage: lineage{HandoffFrom: "b"}},
		{ID: "x", Status: statusIdle},
		{ID: "y", Status: statusIdle, lineage: lineage{HandoffFrom: "x"}},
	}
	for _, rec := range recs {
		a.sessions[rec.ID] = newSession(rec, nil, true, func(string, bool) {})
	}
	assert.Nil(t, a.handoffChain(recs[4]))
	assert.Equal(t, []string{"a", "x", ""}, []string{a.chainOf(recs[2]), a.chainOf(recs[4]), a.chainOf(record{ID: "z"})})
	chain := a.handoffChain(recs[1])
	assert.Equal(t, []chainEntry{{Session: "a", Title: "T", State: "Closed"}, {Session: "b", Title: "T", State: "Closed"}, {Session: "c", Title: "T", State: "Running"}}, chain)

	view := mainView(screen{View: transcriptView{Session: recs[1]}, Chain: chain})
	lists := nodesOf(view, "list")
	i := slices.IndexFunc(lists, func(n sdui.Node) bool { return n.ID == "b/"+chainNode })
	require.GreaterOrEqual(t, i, 0)
	items := lists[i].Props["items"].([]sdui.Item)
	assert.Equal(t, []string{"1. T", "2. T", "3. T"}, []string{items[0].Label, items[1].Label, items[2].Label})
	assert.Equal(t, []bool{false, true, false}, []bool{items[0].Disabled, items[1].Disabled, items[2].Disabled})

	pick := func(id string) string {
		target, err := a.handoffTarget(pluginsdk.UIEvent{Value: []byte(`"` + chainPrefix + id + `"`)}, recs[1], chainNode)
		require.NoError(t, err)
		return target
	}
	assert.Equal(t, "c", pick("c"))
	assert.Empty(t, pick("b"))
	assert.Empty(t, pick("x"))

	delete(a.sessions, "a")
	var got []string
	for _, rec := range recs[1:3] {
		info := sessionInfo{record: rec}
		a.handoffInfo(&info, rec)
		got = append(got, info.Chain)
	}
	assert.Equal(t, []string{"a", "a"}, got)
}

func buttonIDs(n sdui.Node, action string) []string {
	var out []string
	for _, b := range nodesOf(n, "button") {
		if b.Props["action"] == action {
			out = append(out, b.ID)
		}
	}
	return out
}

func TestLateChildWakeFollowsHandoff(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry(), watchdog: newWatchdog()}
	a.watchdog.delay = time.Hour
	a.sessions["old"] = newSession(record{ID: "old", Status: statusClosed, lineage: lineage{HandoffTo: "new"}}, nil, true, func(string, bool) {})
	a.watchdog.pending["old"] = map[string]string{"kid": "1/done"}

	a.flushWake("old")

	assert.Equal(t, map[string]map[string]string{"new": {"kid": "1/done"}}, a.watchdog.pending)
}

func TestHandoffMovesOpenWaits(t *testing.T) {
	t.Parallel()
	a := &app{watchdog: newWatchdog()}
	release := a.watchWait("old", []string{"kid"})

	a.endHandoff("old", "new")

	assert.True(t, a.watchdog.waitingLocked("new", "kid"))
	release()
	assert.Empty(t, a.watchdog.waits)
}

func TestHandoffWhy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		rec     record
		used    int
		limit   int
		want    string
		landing bool
	}{
		{"off", record{HandoffLanded: "main"}, 900_000, handoffLimit, "", false},
		{"context under the limit", record{Handoff: handoffContext}, handoffLimit, handoffLimit, "", false},
		{"context over the limit", record{Handoff: handoffContext, HandoffLanded: "main"}, 412_345, handoffLimit, "context 412k", false},
		{"context over a set limit", record{Handoff: handoffContext}, 150_000, 100_000, "context 150k", false},
		{"landed", record{Handoff: handoffLanded, HandoffLanded: "main"}, 900_000, handoffLimit, "landed into main", true},
		{"either prefers context", record{Handoff: handoffEither, HandoffLanded: "main"}, 300_000, handoffLimit, "context 300k", false},
		{"never skips context", record{Handoff: handoffContext}, 900_000, -1, "", false},
		{"never keeps landing", record{Handoff: handoffEither, HandoffLanded: "main"}, 900_000, -1, "landed into main", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, landing := handoffWhy(tt.rec, tt.used, tt.limit)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.landing, landing)
		})
	}
}
