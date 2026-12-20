package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

type notePost struct {
	Workspace, Session, Title, Message, Kind, Source, MacMessage, Request string
}

func (f *fixture) notes(t *testing.T) []notePost {
	t.Helper()
	return f.waitNotes(t, func([]notePost) bool { return true })
}

func (f *fixture) waitNotes(t *testing.T, cond func([]notePost) bool) []notePost {
	t.Helper()
	var out []notePost
	testutil.WaitEvents(t, f.h.Bus, "notify.posted", func(events []bus.Event) bool {
		out = out[:0]
		for _, e := range events {
			var p notePost
			require.NoError(t, json.Unmarshal(e.Payload, &p))
			out = append(out, p)
		}
		return cond(out)
	})
	return out
}

func (f *fixture) endsResolved(t *testing.T, session string, n int) {
	t.Helper()
	testutil.WaitEvents(t, f.h.Bus, "agents.changed", func(events []bus.Event) bool {
		got := 0
		for _, e := range events {
			var c struct{ Session, Kind, RequestKind string }
			require.NoError(t, json.Unmarshal(e.Payload, &c))
			if c.Session == session && c.Kind == "resolved" && c.RequestKind == "end" {
				got++
			}
		}
		return got == n
	})
}

func TestPostedTurnEndIsResolvedByTheNextTurnAcrossARestartAndByClose(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	ends := func(n int) {
		f.waitNotes(t, func(notes []notePost) bool { return len(notesOf(notes, session)) == n })
	}
	f.prompt(t, workspace, session, "one")
	f.waitStatus(t, workspace, session, "done")
	ends(1)
	f.restartPlugin(t, workspace)

	f.prompt(t, workspace, session, "two")
	f.endsResolved(t, session, 1)
	f.waitStatus(t, workspace, session, "done")
	ends(2)
	f.close(t, workspace, session)
	f.endsResolved(t, session, 2)
}
