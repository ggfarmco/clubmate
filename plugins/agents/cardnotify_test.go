package main_test

import (
	"slices"
	"testing"

	"clubmate/internal/testutil"
)

func notesOf(notes []notePost, session string) []notePost {
	return slices.DeleteFunc(slices.Clone(notes), func(n notePost) bool { return n.Session != session })
}

func TestRestartWithAnOpenCardPostsNoSecondNotification(t *testing.T) {
	t.Parallel()
	d := startDone(t, map[string]any{"rounds": 1}, map[string]any{}, nil)
	req := d.cardAtCap(t)
	d.f.waitNotes(t, func(n []notePost) bool { return len(notesOf(n, d.session)) == 1 })

	d.f.restartPlugin(t, d.workspace)

	d.f.postItems(t, d.workspace, d.session, decision("Lists"))
	testutil.Eventually(t, func() bool { return d.f.session(t, d.workspace, d.session).OpenCount == 1 && d.held(t).Request == req }, wait)
	testutil.Never(t, func() bool { return len(notesOf(d.f.notes(t), d.session)) > 1 }, quiet)
}
