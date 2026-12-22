package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func TestNamesHaveNoLimit(t *testing.T) {
	e := newEnv(t)
	for i := range maxListed + 1 {
		e.doc(fmt.Sprintf("d%04d.md", i), "")
	}
	rules := e.doc("design/board/rules.md", "# Not the name")

	res, err := e.run(pluginsdk.CommandRun{ID: "docs.names"})

	require.NoError(t, err)
	got := res.(contract.Names).Items
	require.Len(t, got, maxListed+2)
	assert.Equal(t, "d0000.md", got[0].Title)
	last := got[len(got)-1]
	assert.Positive(t, last.At)
	last.At = got[0].At
	assert.Equal(t, contract.Name{Activity: "docs:file/" + rules, Title: "rules.md", State: "design/board", Path: rules, At: got[0].At}, last)
}

func TestShownTellsOnlyWhatTheUserOpened(t *testing.T) {
	path := ""
	open := func(cmd pluginsdk.CommandRun) func(e *env) {
		return func(e *env) {
			cmd.ID = "docs.open"
			args := map[string]any{"path": path}
			if cmd.Via == agentsPlugin {
				args["gated"] = false
			}
			cmd.Args = e.args(args)
			_, err := e.run(cmd)
			require.NoError(t, err)
		}
	}
	link := func(ev pluginsdk.UIEvent) func(e *env) {
		return func(e *env) {
			raw, err := json.Marshal(path)
			require.NoError(t, err)
			ev.WorkspaceID, ev.Slot, ev.Action, ev.Value = "ws", popupSlot, "openDoc", raw
			_, err = e.d.uiEvent(t.Context(), e.h, ev)
			require.NoError(t, err)
		}
	}
	for name, c := range map[string]struct {
		do   func(e *env)
		want bool
	}{
		"the user":            {open(pluginsdk.CommandRun{}), true},
		"an agent":            {open(pluginsdk.CommandRun{Agent: true, Caller: "agt_a"}), false},
		"a caller session":    {open(pluginsdk.CommandRun{Caller: "agt_a"}), false},
		"a held agent doc":    {open(pluginsdk.CommandRun{Via: agentsPlugin}), false},
		"a link in the popup": {link(pluginsdk.UIEvent{}), true},
		"an agent's link":     {link(pluginsdk.UIEvent{Agent: true}), false},
		"a phone's link":      {link(pluginsdk.UIEvent{Device: "phone"}), false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			path = e.doc("a.md", "# A")
			c.do(e)
			var shown []published
			for _, p := range e.core.published {
				if p.Topic == shownTopic {
					shown = append(shown, p)
				}
			}
			if !c.want {
				assert.Empty(t, shown)
				return
			}
			assert.Equal(t, []published{{Topic: shownTopic, Payload: map[string]any{"workspace": "ws", "path": path}}}, shown)
		})
	}
}
