package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func TestSSEFramesCarryTheSameJSONAsBefore(t *testing.T) {
	raw := json.RawMessage("{\n  \"type\": \"list\",\n  \"text\": \"a <b> & \\\"c\\\" \u2028 é\"\n}")
	view := pluginsdk.SlotView{WorkspaceID: "prj_\"1", Slot: "agents.main", Rev: 7, Tree: raw}
	old, err := json.Marshal(map[string]any{"workspace": view.WorkspaceID, "slot": view.Slot, "rev": view.Rev, "tree": raw})
	require.NoError(t, err)
	data, ok := strings.CutPrefix(string(uiSSEFrame(view)), "event: ui\ndata: ")
	require.True(t, ok)
	body, ok := strings.CutSuffix(data, "\n\n")
	require.True(t, ok)
	assert.NotContains(t, body, "\n")
	assert.JSONEq(t, string(old), body)

	ev := pluginsdk.Event{Seq: 12, Topic: "agents.turn", Workspace: "prj_1", Payload: raw}
	old, err = json.Marshal(wireEvent{Seq: ev.Seq, Topic: ev.Topic, Workspace: ev.Workspace, Payload: raw})
	require.NoError(t, err)
	data, ok = strings.CutPrefix(string(sseFrame(ev)), "id: 12\nevent: bus\ndata: ")
	require.True(t, ok)
	body, ok = strings.CutSuffix(data, "\n\n")
	require.True(t, ok)
	assert.NotContains(t, body, "\n")
	assert.JSONEq(t, string(old), body)
}

func BenchmarkUISSEFrame(b *testing.B) {
	var rows []string
	for i := range 4000 {
		rows = append(rows, `{"type":"row","id":"r`+strconv.Itoa(i)+`","text":"session title number `+strconv.Itoa(i)+` <draft>"}`)
	}
	view := pluginsdk.SlotView{WorkspaceID: "prj_1", Slot: "agents.main", Rev: 42, Tree: json.RawMessage(`{"type":"list","children":[` + strings.Join(rows, ",") + `]}`)}
	b.SetBytes(int64(len(view.Tree)))
	b.ReportAllocs()
	for b.Loop() {
		if uiSSEFrame(view) == nil {
			b.Fatal("empty frame")
		}
	}
}
