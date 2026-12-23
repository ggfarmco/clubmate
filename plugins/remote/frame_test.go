package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"clubmate/pkg/pluginsdk"
)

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
