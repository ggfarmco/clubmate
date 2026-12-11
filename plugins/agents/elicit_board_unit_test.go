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
