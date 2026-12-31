package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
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
			params := sdui.Params{paramCard: c.ID, "request": r.ID}
			sc, err := e.a.cardScene(t.Context(), testWS, screenGate, params, "")
			require.NoError(t, err)
			act := func(node, action string, value any) {
				raw, err := json.Marshal(value)
				require.NoError(t, err)
				params[paramForm] = sc.visit.encoded()
				res, err := e.a.cardPress(t.Context(), pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: testWS, Route: screenGate, Params: params, Seen: sc.visit.seen, NodeID: page + node, Action: action, Value: raw})
				require.NoError(t, err)
				if res.Nav != nil && res.Nav.Replace != nil {
					params = res.Nav.Replace.Params
				}
				sc, err = e.a.cardScene(t.Context(), testWS, screenGate, params, "")
				require.NoError(t, err)
			}
			act("/askOpen", actionAskOpen, map[string]bool{"open": true})
			act("/backOpen", actionBackOpen, map[string]bool{"open": true})
			act("/askOpen", actionAskOpen, map[string]bool{"open": false})
			require.Equal(t, formBack, sc.form(testWS, page).Kind)
			sc.editForm(testWS, page, func(f *pageForm) { f.Level = tc.level })
			send, _ := sc.gateForm(testWS, page, b, c, r, sc.form(testWS, page), true).Props["action"].(string)

			drawn := sc
			if tc.late {
				act("/backOpen", actionBackOpen, map[string]bool{"open": false})
			}
			// A late submit carries the address of the open dialog.
			sc = drawn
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
