package main

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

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
	old := mainView(screen{View: transcriptView{Session: record{ID: "agt_1", Status: statusClosed, lineage: lineage{HandoffTo: "agt_2"}}}})
	fresh := mainView(screen{View: transcriptView{Session: record{ID: "agt_2", Status: statusIdle, lineage: lineage{HandoffFrom: "agt_1"}}}, Composer: "agt_2/composer/0"})

	assert.Equal(t, []string{"agt_1/" + handoffToNode}, buttonIDs(old, actOpenHandoff))
	assert.Empty(t, buttonIDs(old, actRetry))
	assert.Equal(t, []string{"agt_2/" + handoffFromNode}, buttonIDs(fresh, actOpenHandoff))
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
