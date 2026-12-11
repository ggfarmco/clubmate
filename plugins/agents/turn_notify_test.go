package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

type notePost struct {
	Workspace, Session, Title, Message, Kind string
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
