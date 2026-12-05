package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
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

func TestATurnThatWaitsForTheUsersActionAsks(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"Новых данных нет.\n\nРаунд 4 по-прежнему ждёт тебя. Включи расширение Claude in Chrome, войди в claude.ai и напиши мне — дизайнер сразу отправит раунд.": "Включи расширение Claude in Chrome, войди в claude.ai и напиши мне — дизайнер сразу отправит раунд.",
		"Промпт готов.\n\nКогда подключишь расширение и войдёшь в claude.ai, напиши — дизайнер сразу отправит раунд.":                                             "Когда подключишь расширение и войдёшь в claude.ai, напиши — дизайнер сразу отправит раунд.",
		"The prompt is ready. Sign in to claude.ai and let me know when it is done.": "Sign in to claude.ai and let me know when it is done.",
		"Ship it?": "Ship it?",
		"Готово. Напиши, если что-то не так.":                  "",
		"Done. Let me know if you want a test for it.":         "",
		"Когда дизайнер закончит, его вопросы придут ко мне.":  "",
		"Жду вердикт land-gate (`agt_de5250c1cc04ebe9`).":      "",
		"Включи расширение и напиши мне.\n\nОстальное готово.": "",
	}
	for text, want := range cases {
		assert.Equal(t, want, lastQuestion([]*entry{{Kind: entryAgent, Text: text}}), text)
	}
}
