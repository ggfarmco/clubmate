package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func boardCard(message string) elicitation {
	return elicitation{Mode: "form", Message: message, Fields: []elicitField{{Key: "question_0", Title: "Direction", Options: []elicitOption{{Value: "A", Label: "A", Description: "Name first"}}}}}
}

func TestBoardCardGoesBackOnceATurnAlsoAfterARestart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	card := boardCard("Dock name (design/dock-brief/round-1.html): which direction?")
	s := newSession(record{ID: "agt_1"}, newEventLog(path), true, func(string, bool) {})
	s.mu.Lock()
	s.turn = 2
	s.mu.Unlock()

	first := s.bounceBoardCard(card, "")
	again := s.bounceBoardCard(card, "")
	restarted := newSession(record{ID: "agt_1"}, newEventLog(path), false, func(string, bool) {})
	afterRestart := restarted.bounceBoardCard(card, "")
	restarted.mu.Lock()
	restarted.turn = 3
	restarted.mu.Unlock()
	nextTurn := restarted.bounceBoardCard(card, "")

	assert.Contains(t, first, "agents_ask_doc")
	assert.Contains(t, first, "design/dock-brief/round-1.html")
	assert.Empty(t, again)
	assert.Empty(t, afterRestart)
	assert.NotEmpty(t, nextTurn)
}

func TestBoardCardOfAChildGoesToItsParentAndPassesWhenNoOneAnswers(t *testing.T) {
	t.Parallel()
	card := boardCard("Which direction of round-1.html?")
	child := newSession(record{ID: "agt_2"}, newEventLog(filepath.Join(t.TempDir(), "c.jsonl")), true, func(string, bool) {})
	away := newSession(record{ID: "agt_3"}, newEventLog(filepath.Join(t.TempDir(), "a.jsonl")), true, func(string, bool) {})

	assert.Contains(t, child.bounceBoardCard(card, askDeclineChild), "your parent asks the user in an ask doc")
	assert.Empty(t, away.bounceBoardCard(card, askDeclineAway))
}

func TestBoardCardFileComesFromTheCardOrAPageShownThisTurn(t *testing.T) {
	t.Parallel()
	shown := []presentedDoc{{Path: "/r/design/x-brief/round-2.html"}, {Path: "/r/spec.md"}, {Path: "/r/ask-1.html"}}
	cases := []struct {
		name  string
		card  elicitation
		shown []presentedDoc
		want  string
	}{
		{"path in an option", elicitation{Fields: []elicitField{{Options: []elicitOption{{Description: "see boards/WCM-1.html"}}}}}, nil, "boards/WCM-1.html"},
		{"page shown, no path", boardCard("Which direction?"), shown, "/r/design/x-brief/round-2.html"},
		{"only an ask doc and a spec shown", boardCard("Which store?"), shown[1:], ""},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, boardCardFile(c.card, c.shown, []string{"/r/ask-1.html"}), c.name)
	}
}
