package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func TestSendBackGoesToTheStepOfTheOpenDialog(t *testing.T) {
	for name, tc := range map[string]struct {
		level int
		late  bool
		picks map[string]string
	}{
		"the close of the dialog comes before its send": {level: 1, late: true, picks: map[string]string{"/1": "analyst"}},
		"a closed dialog left an old pick":              {picks: map[string]string{"/0": "analyst", "/1": "architect"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newScreenEnv(t)
			b := e.board()
			c, r := e.a.waitAtGate(t, b)
			page := gatePage(b.ID, "architect", c.ID)
			_, ref := pageOf(page)
			act := func(node, action string, value any) {
				raw, err := json.Marshal(value)
				require.NoError(t, err)
				_, err = e.a.gateAct(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, NodeID: page + node, Action: action, Value: raw}, page, ref, true)
				require.NoError(t, err)
			}
			act("/askOpen", actionAskOpen, map[string]bool{"open": true})
			act("/backOpen", actionBackOpen, map[string]bool{"open": true})
			act("/askOpen", actionAskOpen, map[string]bool{"open": false})
			require.Equal(t, formBack, e.a.form(testWS, page).Kind)
			e.a.editForm(testWS, page, func(f *pageForm) { f.Level = tc.level })
			send, _ := e.a.gateForm(testWS, page, b, c, r, e.a.form(testWS, page), true).Props["action"].(string)

			if tc.late {
				act("/backOpen", actionBackOpen, map[string]bool{"open": false})
			}
			values := map[string]string{page + notesNode: "Name the files"}
			for level, step := range tc.picks {
				values[page+stepsNode+level] = step
			}
			act("/form/send/"+r.ID, send, values)
			sent, _ := e.a.store.request(testWS, r.ID)
			require.NotNil(t, sent.Verdict)
			assert.Equal(t, "analyst", sent.Verdict.To)
		})
	}
}
