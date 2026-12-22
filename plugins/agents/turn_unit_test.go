package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClosedSessionForgetsPromptInFlight(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "s"}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	s.mu.Lock()
	s.enqueueLocked(promptArgs{Text: "late"})
	s.dequeueLocked()
	s.beginTurnLocked()
	s.running = false
	s.mu.Unlock()

	(&app{}).closeSession(t.Context(), s, false)

	s.mu.Lock()
	s.setStatusLocked(statusIdle, "")
	s.cutTurnLocked()
	assert.Empty(t, s.storedQueueLocked())
	s.mu.Unlock()
}

func TestATurnAsksOnlyWhenItsLastWordsAskTheUser(t *testing.T) {
	t.Parallel()
	const insight = "\n\n`★ Insight ─────────`\n- %s\n`──────────────`"
	tests := []struct {
		name      string
		text      string
		itemsOpen bool
		want      string
	}{
		{name: "a step for the user", text: "Готово.\n\nСборка «0.9» ждёт тебя: нажми Allow.", want: "Сборка «0.9» ждёт тебя: нажми Allow."},
		{name: "a quoted phrase", text: "Он процитировал фразу «ждёт тебя», и Clubmate принял её за просьбу."},
		{name: "a phrase in code", text: "The row reads `waiting for you` now."},
		{name: "an insight block", text: "Done." + fmt.Sprintf(insight, "The row is waiting for you until it closes.")},
		{name: "a question before an insight block", text: "Ship it?" + fmt.Sprintf(insight, "Tests pass."), want: "Ship it?"},
		{name: "words that point at an open item", text: "Предложение собрать его ждёт тебя на карточке.", itemsOpen: true},
		{name: "a step beside an open item", text: "Войди в claude.ai и напиши мне.", itemsOpen: true, want: "Войди в claude.ai и напиши мне."},
		{name: "a question beside an open item", text: "Ship it?", itemsOpen: true, want: "Ship it?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, lastQuestion([]*entry{{Kind: entryAgent, Text: tt.text}}, tt.itemsOpen))
		})
	}
}

func TestStoredQuestionIsReadAgainFromTheLogOnLoad(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		log  string
		want string
	}{
		{"words the rule no longer counts", "The group is called «ждёт тебя» on the board.", ""},
		{"a real question", "The build is green. Ship it?", "Ship it?"},
		{"no message left in the log", "", "Stored?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "s.jsonl")
			if tt.log != "" {
				line := `{"turn":1,"kind":"session/update","payload":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"` + tt.log + `"}}}` + "\n"
				require.NoError(t, os.WriteFile(path, []byte(line), 0o600))
			}
			a := &app{sessions: map[string]*session{}}
			saved := make(chan string, 4)
			s := newSession(record{ID: "agt_1", Status: statusDone, Asks: true, Question: "Stored?"}, newEventLog(path), false, func(kind string, _ bool) { saved <- kind })
			a.sessions["agt_1"] = s

			a.readAsksAgain()

			got := s.snapshot()
			assert.Equal(t, tt.want, got.Question)
			assert.Equal(t, tt.want != "", got.Asks)
			if tt.want != "Stored?" {
				assert.Equal(t, changeStatus, <-saved)
			}
		})
	}
}
