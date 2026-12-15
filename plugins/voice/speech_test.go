package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/internal/agentsapi"
)

const turnSessionID = "agt_00000000000000a1"

func stubTurnSession(h *fakeHost, agent string, entries []map[string]any) {
	h.commands["agents.sessions"] = func(json.RawMessage) (any, error) {
		return []map[string]any{{"id": turnSessionID, "title": "Fix tests", "status": "waiting", "agent": agent}}, nil
	}
	h.commands["agents.transcript"] = func(json.RawMessage) (any, error) { return map[string]any{"entries": entries}, nil }
}

func TestPermissionIsSpokenFromItsFields(t *testing.T) {
	v, h, _ := newTestVoice(t)
	stubTurnSession(h, "claude", []map[string]any{{
		"kind": "permission", "id": "p1", "toolCall": map[string]any{"title": "Удалить worktree"},
		"options": []map[string]any{{"optionId": "a", "name": "Разрешить", "kind": "allow_once"}, {"optionId": "r", "name": "Отклонить", "kind": "reject_once"}},
	}})
	sum := &fakeCleaner{text: "never used"}

	text, mic := v.spokenText(t.Context(), testWorkspace, agentsapi.Turn{Session: turnSessionID, Status: "waiting"}, sum)

	assert.Equal(t, "Запрос разрешения: Удалить worktree. Варианты: 1 — Разрешить, 2 — Отклонить.", text)
	assert.True(t, mic)
	got, _ := sum.state()
	assert.Empty(t, got)
}

func TestQuestionOptionsAreNumbered(t *testing.T) {
	v, h, _ := newTestVoice(t)
	stubTurnSession(h, "claude", []map[string]any{{
		"kind": "elicitation", "id": "q1",
		"elicitation": map[string]any{"message": "Which branch?", "fields": []map[string]any{{"key": "b", "type": "choice", "options": []map[string]any{{"value": "m", "label": "main"}, {"value": "d", "label": "dev"}}}}},
	}})

	text, _ := v.spokenText(t.Context(), testWorkspace, agentsapi.Turn{Session: turnSessionID, Status: "waiting"}, nil)

	assert.Equal(t, "Which branch? Options: 1 — main, 2 — dev.", text)
}

func TestDoneTurnIsSummarized(t *testing.T) {
	v, h, _ := newTestVoice(t)
	long := strings.Repeat("слово ", turnReplyLimit/6+1)
	stubTurnSession(h, "claude", []map[string]any{{"kind": "agent", "text": "весь ответ"}})
	sum := &fakeCleaner{text: "Готово, тесты проходят."}

	text, mic := v.spokenText(t.Context(), testWorkspace, agentsapi.Turn{Session: turnSessionID, Status: "done", Finished: true, Reply: long}, sum)

	assert.Equal(t, "Готово, тесты проходят.", text)
	assert.True(t, mic)
	got, _ := sum.state()
	assert.Equal(t, "весь ответ", got)
}

func TestSummaryFailureFallsBack(t *testing.T) {
	v, h, _ := newTestVoice(t)
	stubTurnSession(h, "", nil)
	sum := &fakeCleaner{err: errors.New("timeout")}
	reply := "Сделал.\n\n```go\nx := 1\n```\n\n**Итог:** см. [доку](http://x) и `make test`."

	text, _ := v.spokenText(t.Context(), testWorkspace, agentsapi.Turn{Session: turnSessionID, Status: "done", Finished: true, Reply: reply}, sum)

	assert.Equal(t, "Итог: см. доку и make test.", text)
}

func TestCodexReplyIsSummarizedToo(t *testing.T) {
	v, h, _ := newTestVoice(t)
	stubTurnSession(h, "codex", nil)
	sum := &fakeCleaner{text: "Готово."}

	text, _ := v.spokenText(t.Context(), testWorkspace, agentsapi.Turn{Session: turnSessionID, Status: "done", Finished: true, Reply: "Done."}, sum)

	assert.Equal(t, "Готово.", text)
	got, _ := sum.state()
	assert.Equal(t, "Done.", got)
}

func TestUnfinishedAndStoppedTurnsGetNoSpeech(t *testing.T) {
	v, h, _ := newTestVoice(t)
	stubTurnSession(h, "claude", nil)
	for _, turn := range []agentsapi.Turn{
		{Session: turnSessionID, Status: "done", Reply: "waiting for children"},
		{Session: turnSessionID, Status: "done", Finished: true, Stopped: true, Reply: "x"},
		{Session: turnSessionID, Status: "error", Reply: "x"},
	} {
		text, mic := v.spokenText(t.Context(), testWorkspace, turn, &fakeCleaner{text: "x"})
		assert.Empty(t, text)
		assert.False(t, mic)
	}
}
