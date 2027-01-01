package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/askdoc"
)

// The header hides Materials on the word of hasMaterials, so it must never say none while the list has a row.
func TestHeaderSaysNoMaterialsOnlyForAnEmptyList(t *testing.T) {
	t.Parallel()
	type line struct {
		kind    string
		payload any
	}
	root := t.TempDir()
	doc := filepath.Join(root, "a.md")
	require.NoError(t, os.WriteFile(doc, []byte("# a\n"), 0o600))
	ask := func(action string) []line {
		return []line{
			{kindElicitation, elicitationPayload{ID: "q", Params: json.RawMessage(`{"mode":"form","message":"Which?","requestedSchema":{"type":"object","properties":{"a":{"type":"string"}}}}`)}},
			{kindElicitationAnswer, elicitationAnswerPayload{Request: "q", Response: harness.Answer{Action: action, Content: map[string]any{"a": "One"}}}},
		}
	}
	item := func(state string) []line {
		return []line{
			{kindOpenItems, openItemsPayload{Items: []openItem{{ID: "o", Kind: itemOffer, Label: "Delete it", State: itemOpen}}}},
			{kindOpenChanged, openChange{Resolved: []openResolution{{Item: "o", State: state}}}},
		}
	}
	askDoc := func(state string) []line {
		return []line{
			{kindAskDoc, askdoc.Payload{Request: "d", Title: "Ask", Path: doc}},
			{kindAskClosed, askdoc.Closed{Request: "d", State: state}},
		}
	}
	for name, tc := range map[string]struct {
		lines []line
		none  bool
	}{
		"nothing":           {none: true},
		"question answered": {lines: ask(harness.AnswerAccept)},
		"question skipped":  {lines: ask(harness.AnswerDecline), none: true},
		"offer taken":       {lines: item(itemAnswered)},
		"offer refused":     {lines: item(itemNo), none: true},
		"ask doc answered":  {lines: askDoc(askdoc.Answered)},
		"ask doc cancelled": {lines: askDoc(askdoc.Cancelled), none: true},
		"document shown":    {lines: []line{{kindPresented, presentedDoc{Path: doc}}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "s.jsonl")
			f, err := os.Create(path)
			require.NoError(t, err)
			for i, l := range append([]line{{kindPrompt, map[string]any{"prompt": []map[string]any{{"type": "text", "text": "go"}}}}}, tc.lines...) {
				raw, err := json.Marshal(l.payload)
				require.NoError(t, err)
				out, err := json.Marshal(envelope{Turn: 1, Seq: int64(i + 1), Kind: l.kind, Payload: raw})
				require.NoError(t, err)
				fmt.Fprintln(f, string(out))
			}
			require.NoError(t, f.Close())
			rec := record{ID: "s", Worktree: root}
			rec.Status = statusClosed
			s := newSession(rec, newEventLog(path), false, func(string, bool) {})
			assert.Equal(t, tc.none, len(materialsOf(s.materialFacts().withFiles())) == 0, "the list")
			assert.Equal(t, tc.none, s.view(0).NoMaterials, "the header")
		})
	}
}
