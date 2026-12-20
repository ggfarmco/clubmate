package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParentDocksTheCardsOfTheSessionsBelowIt(t *testing.T) {
	t.Parallel()
	nop := func(string, bool) {}
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	gated := func(id, parent, title, request string, minute int) *session {
		return newSession(record{ID: id, Workspace: "ws", ParentSession: parent, Title: title, Status: statusDone, CreatedAt: at.Add(time.Duration(minute) * time.Minute), LandReviews: []landReview{{Into: "main", Source: id, Request: request, Rounds: 2}}}, nil, false, nop)
	}
	root := newSession(record{ID: "r", Workspace: "ws", Title: "Board", Status: statusDone}, nil, false, nop)
	orch := newSession(record{ID: "o", Workspace: "ws", ParentSession: "r", Title: "Build", Status: statusDone}, nil, false, nop)
	t8 := gated("t8", "o", "T8", "lg_1", 1)
	fix := gated("fix", "o", "Fix", "lg_2", 2)
	a := &app{sessions: map[string]*session{"r": root, "o": orch, "t8": t8, "fix": fix}}

	below := a.cardsBelow(root.snapshot())
	require.Len(t, below, 2)
	card, ok := requestCard(screen{View: transcriptView{Session: root.snapshot()}, Below: below})
	require.True(t, ok)
	assert.Equal(t, "lg_1", card.Props["request"])
	assert.Contains(t, card.Props["caption"], "T8 · below, 1 of 2")

	own, ok := requestCard(screen{View: transcriptView{Session: t8.snapshot()}, Below: a.cardsBelow(t8.snapshot())})
	require.True(t, ok)
	assert.NotContains(t, own.Props["caption"], "below")

	assert.ElementsMatch(t, []*session{orch, root}, a.ancestors(fix))

	recs := []record{root.snapshot(), orch.snapshot(), t8.snapshot(), fix.snapshot()}
	kids := kidsOf(recs)
	assert.Equal(t, "lg_1", dockedBelow(recs[0], kids), "the phone answers only a card whose id is in the session's requests")
	assert.Equal(t, "lg_1", dockedBelow(recs[1], kids))
	assert.Empty(t, dockedBelow(recs[2], kids), "a session with its own card lists only its own")
}

func TestAStatusChangeAlsoTellsTheSessionsAboveIt(t *testing.T) {
	t.Parallel()
	nop := func(string, bool) {}
	root := newSession(record{ID: "r", Workspace: "ws"}, nil, false, nop)
	kid := newSession(record{ID: "k", Workspace: "ws", ParentSession: "r"}, nil, false, nop)
	a := &app{sessions: map[string]*session{"r": root, "k": kid}}
	n := &notifier{above: a.ancestors}
	assert.Equal(t, []*session{root}, n.ancestorsOf([]change{{session: kid, kind: changeStatus}}))
	assert.Empty(t, n.ancestorsOf([]change{{session: kid, kind: changeUsage}}))
	assert.Empty(t, n.ancestorsOf([]change{{session: kid, kind: changeStatus}, {session: root, kind: changeStatus}}))
}
