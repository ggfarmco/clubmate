package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/docrender"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/gitrepo"
)

func TestMaterialsHoldEachSentAnswerAndShownDocOnce(t *testing.T) {
	t.Parallel()
	root := gitrepo.Canonical(t.TempDir())
	for _, name := range []string{"named", "edited", "inner", "both", "kept", "late", "bulk0", "bulk1", "bulk2", "bulk3", "bulk4", "bulk5", "bulk6", "bulk7", "bulk8"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name+".md"), []byte("# "+name+"\n"), 0o600))
	}
	doc := func(name string) string { return filepath.Join(root, name+".md") }
	start := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	var lines []string
	add := func(turn int, kind string, payload any, agent ...string) {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		e := envelope{Turn: turn, Seq: int64(len(lines) + 1), TS: start.Add(time.Duration(len(lines)) * time.Second), Kind: kind, Payload: raw}
		if len(agent) > 0 {
			e.AgentSession = agent[0]
		}
		line, err := json.Marshal(e)
		require.NoError(t, err)
		lines = append(lines, string(line))
	}
	say := func(turn int, id, text string) {
		add(turn, kindUpdate, map[string]any{"sessionUpdate": acp.UpdateAgentMessageChunk, "messageId": id, "content": map[string]any{"type": "text", "text": text}})
	}
	tool := func(turn int, id, title string, input map[string]any, agent ...string) {
		add(turn, kindUpdate, map[string]any{"sessionUpdate": acp.UpdateToolCall, "toolCallId": id, "title": title, "kind": "other", "status": "completed", "rawInput": input}, agent...)
	}
	prompt := func(turn int) {
		add(turn, kindPrompt, map[string]any{"prompt": []map[string]any{{"type": "text", "text": "go"}}})
	}
	ask := func(id, question, action string, content map[string]any) {
		params, err := json.Marshal(acp.CreateElicitationRequest{Mode: acp.ElicitationForm, Message: question, RequestedSchema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string","description":"` + question + `"}}}`)})
		require.NoError(t, err)
		add(1, kindElicitation, elicitationPayload{ID: id, Params: params})
		if action != "" {
			add(1, kindElicitationAnswer, elicitationAnswerPayload{Request: id, Response: acp.ElicitationResponse{Action: action, Content: content}})
		}
	}

	prompt(1)
	ask("q1", "Count alerts?", acp.ElicitationAccept, map[string]any{"a": "Per folder"})
	ask("q2", "Skipped?", acp.ElicitationDecline, nil)
	ask("q3", "Open?", "", nil)
	add(1, kindOpenItems, openItemsPayload{Items: []openItem{{ID: "oi-1", Kind: itemOffer, Label: "Delete the old file", State: itemOpen}, {ID: "oi-2", Kind: itemOffer, Label: "Not now", State: itemOpen}}})
	add(1, kindOpenChanged, openChange{Resolved: []openResolution{{Item: "oi-1", State: itemAnswered}, {Item: "oi-2", State: itemNo}}})
	questions := docrender.AskDoc{Questions: []docrender.AskQuestion{{ID: "a", Number: 1, Kind: askdoc.Free}}}
	for i, state := range []string{askdoc.Answered, askdoc.Cancelled} {
		request := "ask-" + strconv.Itoa(i+1)
		add(1, kindAskDoc, askdoc.Payload{Request: request, Title: "Build summary", Path: doc("edited"), Doc: questions})
		add(1, kindAskPicked, askdoc.Picked{Request: request, Event: askdoc.Event{Op: askdoc.OpText, Q: "a", Text: "Keep errors"}})
		add(1, kindAskClosed, askdoc.Closed{Request: request, State: state})
	}
	say(1, "m1", "Read `named.md` first.")
	say(1, "m2", "That is all.")
	add(1, kindPresented, presentedDoc{Path: doc("named")})
	add(1, kindUpdate, map[string]any{"sessionUpdate": acp.UpdateToolCall, "toolCallId": "e1", "kind": "edit", "status": "completed", "locations": []map[string]any{{"path": doc("edited")}}})
	add(1, kindTurnEnd, turnEndPayload{})
	prompt(2)
	for i := range 9 {
		add(2, kindPresented, presentedDoc{Path: doc(fmt.Sprintf("bulk%d", i))})
	}
	say(2, "m3", "Nine files.")
	add(2, kindTurnEnd, turnEndPayload{})
	prompt(3)
	add(3, kindUpdate, map[string]any{"sessionUpdate": acp.UpdateSubagent, "sessionId": "sub", "title": "Helper"})
	tool(3, "c1", "mcp__clubmate__docs_present", map[string]any{"path": "inner.md"}, "sub")
	add(3, kindPresented, presentedDoc{Path: doc("inner")})
	say(3, "m4", "The helper is done.")
	add(3, kindTurnEnd, turnEndPayload{})
	prompt(4)
	add(4, kindPresented, presentedDoc{Path: doc("named") + "#part"})
	again := start.Add(time.Duration(len(lines)-1) * time.Second)
	say(4, "m5", "See [the text](named.md#part) again.")
	add(4, kindTurnEnd, turnEndPayload{})
	prompt(5)
	tool(5, "c2", "mcp__clubmate__docs_present", map[string]any{"path": "both.md"}, "sub")
	add(5, kindPresented, presentedDoc{Path: doc("both")})
	add(5, kindTurnEnd, turnEndPayload{})
	prompt(6)
	tool(6, "c3", "mcp__clubmate__docs_present", map[string]any{"path": "both.md"})
	add(6, kindPresented, presentedDoc{Path: doc("both")})
	say(6, "m6", "Shown again.")
	add(6, kindTurnEnd, turnEndPayload{})
	prompt(7)
	// Release a report for the silent fifth turn after later turns started.
	add(5, kindPresented, presentedDoc{Path: doc("late")})
	for i := range 3000 {
		tool(7, "bulk"+strconv.Itoa(i), "Read", nil)
	}

	path := filepath.Join(t.TempDir(), "s.jsonl")
	f, err := os.Create(path)
	require.NoError(t, err)
	for _, line := range lines {
		fmt.Fprintln(f, line)
	}
	require.NoError(t, f.Close())
	rec := record{ID: "s", Worktree: root}
	rec.Status = statusClosed
	rec.UnreadDocs = []gatedDoc{{For: "s", Path: doc("kept"), Turn: 4}}
	s := newSession(rec, newEventLog(path), false, func(string, bool) {})

	began := time.Now()
	items := materialsOf(s.materialFacts().withFiles())
	t.Logf("read %d lines in %s", len(lines), time.Since(began))
	assert.False(t, s.loaded, "a cold session stays cold")

	at := map[string]string{}
	var titles []string
	for _, m := range items {
		where := ""
		if m.entry != nil {
			where = m.entry.Kind + "/" + m.entry.ID
		}
		_, seen := at[m.Title]
		assert.False(t, seen, "%s is there twice", m.Title)
		at[m.Title] = where
		titles = append(titles, m.Title)
		if m.Title == "named" {
			assert.Equal(t, again, m.At)
		}
	}
	assert.Equal(t, []string{"kept", `"Keep errors"`, "Yes", "Per folder", "late", "both", "named", "inner", "bulk8", "bulk7", "bulk6", "bulk5", "bulk4", "bulk3", "bulk2", "bulk1", "bulk0"}, titles)
	assert.True(t, items[0].Waits)
	assert.Equal(t, "askdoc/ask-1", at[`"Keep errors"`])
	assert.Equal(t, "elicitation/q1", at["Per folder"])
	assert.Equal(t, "agent/m5", at["named"])
	assert.Equal(t, "tool/sub", at["inner"])
	assert.Equal(t, "tool/c3", at["both"])
	assert.Equal(t, "agent/m3", at["bulk8"])
	require.Equal(t, "report/5", at["late"])
	log := logOf(screen{View: s.view(0)})
	k, _, ok := log.find("s/msg/report/5")
	require.True(t, ok)
	require.Less(t, k, len(log.rows)-1)
	require.Equal(t, 6, log.shown[log.rows[k+1].at].Turn)
	rows := log.pick([]string{"s/msg/report/5", "s/msg/report/6"})
	require.Len(t, rows, 1, "the sixth turn already has an agent reply")
	assert.Contains(t, fmt.Sprint(rows[0].Props["docCards"]), doc("late"))
}
