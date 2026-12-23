package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const architect Address = "agent:fa_arch"

func (a *app) gateCard(t *testing.T, b Board, conditions ...string) Card {
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "card", Step: "architect", State: stateWorking, Conditions: conditions, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	return c
}

func (a *app) waitAtGate(t *testing.T, b Board) (Card, Request) {
	c := a.gateCard(t, b, "architecture")
	c, _, err := a.advance(t.Context(), testWS, c.ID, "dev", architect, "")
	require.NoError(t, err)
	reqs := a.store.requestsOf(testWS, c.ID)
	require.Len(t, reqs, 1)
	return c, reqs[0]
}

func TestAGateShowsTheResultOfItsWorkerNotOfOutsiders(t *testing.T) {
	e := newPullEnv(t)
	dir := t.TempDir()
	e.a.docDirs = func(context.Context, string) []string { return []string{dir} }
	own := writeFile(t, filepath.Join(dir, "own.md"), "# Own")
	other := writeFile(t, filepath.Join(dir, "other.md"), "# Other")
	b := e.board()
	c := e.card(b, "dev", "card", time.Now())
	post := func(by Address, step, text string) {
		_, err := e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: by, Step: step, Text: text})
		require.NoError(t, err)
	}
	shows := func(step string) {
		t.Helper()
		note, _ := e.a.stepSummary(testWS, c, step)
		assert.Equal(t, "Done, see "+own, note.Text)
		docs := e.a.stepDocs(t.Context(), testWS, c, step)
		require.Len(t, docs, 1)
		assert.Equal(t, "own.md", docs[0].Rel)
	}
	post(architect, "dev", "Done, see "+own)
	post("session:agt_other", "dev", "Tidy the tests, see "+other)
	post("person:p1", "dev", "Is it ready?")
	shows("dev")

	_, err := e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryMove, By: architect, From: "dev", To: "merge"})
	require.NoError(t, err)
	post("session:agt_other", "merge", "Rebase, see "+other)
	shows("merge")
}
