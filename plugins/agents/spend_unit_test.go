package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

type spendLines struct {
	path string
	base time.Time
}

func (l spendLines) at(minute int) time.Time {
	return l.base.Add(time.Duration(minute) * time.Minute)
}

func (l spendLines) add(t *testing.T, minute int, kind string, payload any) {
	t.Helper()
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	line, err := json.Marshal(envelope{Session: "agt_1", Kind: kind, TS: l.at(minute), Payload: raw})
	require.NoError(t, err)
	l.write(t, string(line)+"\n")
}

func (l spendLines) write(t *testing.T, text string) {
	t.Helper()
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString(text)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

func (l spendLines) prompt(t *testing.T, minute int) {
	l.add(t, minute, kindPrompt, map[string]any{"prompt": []any{}})
}

func (l spendLines) say(t *testing.T, minute int) {
	l.add(t, minute, kindUpdate, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "hi"}})
}

func (l spendLines) cost(t *testing.T, minute int, usd float64) {
	l.add(t, minute, kindUpdate, map[string]any{"sessionUpdate": "usage_update", "used": 1, "size": 10, "cost": map[string]any{"amount": usd, "currency": "USD"}})
}

func (l spendLines) end(t *testing.T, minute int) {
	l.add(t, minute, kindTurnEnd, map[string]any{"stopReason": "end_turn"})
}

func (l spendLines) read(t *testing.T, s *spendLog) ([]string, string) {
	t.Helper()
	info, err := os.Stat(l.path)
	require.NoError(t, err)
	pieces, open, err := s.upTo(l.path, info.Size())
	require.NoError(t, err)
	var out []string
	for _, p := range pieces {
		out = append(out, fmt.Sprintf("%.0f–%.0f $%.2f", p.From.Sub(l.base).Minutes(), p.At.Sub(l.base).Minutes(), p.USD))
	}
	if open.IsZero() {
		return out, ""
	}
	return out, fmt.Sprintf("%.0f", open.Sub(l.base).Minutes())
}

func TestEachCostReportIsOnePieceWithTheTimeOfItsWork(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		lines func(l spendLines)
		want  []string
		open  string
	}{
		{"a turn, idle time after it, a second turn", func(l spendLines) {
			l.prompt(t, 0)
			l.say(t, 1)
			l.cost(t, 5, 1)
			l.end(t, 5)
			l.prompt(t, 60)
			l.cost(t, 70, 3)
			l.end(t, 70)
		}, []string{"0–5 $1.00", "60–70 $2.00"}, ""},
		{"a report after the end of its turn", func(l spendLines) {
			l.prompt(t, 0)
			l.cost(t, 5, 1)
			l.end(t, 5)
			l.say(t, 100)
			l.cost(t, 120, 4)
		}, []string{"0–5 $1.00", "100–120 $3.00"}, ""},
		{"two turns cut with no report, then one report", func(l spendLines) {
			l.prompt(t, 0)
			l.say(t, 1)
			l.prompt(t, 10)
			l.say(t, 11)
			l.prompt(t, 20)
			l.cost(t, 30, 9)
		}, []string{"0–30 $9.00"}, ""},
		{"a new process counts from zero", func(l spendLines) {
			l.prompt(t, 0)
			l.cost(t, 5, 4)
			l.prompt(t, 6)
			l.cost(t, 9, 1.5)
		}, []string{"0–5 $4.00", "6–9 $1.50"}, ""},
		{"work that no report covers", func(l spendLines) {
			l.prompt(t, 0)
			l.cost(t, 5, 1)
			l.prompt(t, 8)
			l.say(t, 9)
		}, []string{"0–5 $1.00"}, "8"},
		{"a tool result that only talks about cost", func(l spendLines) {
			l.prompt(t, 0)
			l.cost(t, 5, 1)
			l.add(t, 6, kindUpdate, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "x", "cost": map[string]any{"amount": 99}, "rawOutput": `{"kind":"session/prompt","sessionUpdate":"usage_update","tool_call":1}`})
		}, []string{"0–5 $1.00"}, ""},
	} {
		l := spendLines{path: filepath.Join(t.TempDir(), "log.jsonl"), base: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)}
		c.lines(l)
		pieces, open := l.read(t, &spendLog{})
		assert.Equal(t, c.want, pieces, c.name)
		assert.Equal(t, c.open, open, c.name)
	}
}

func TestTheSpendOfALogIsReadOnFromWhereItStood(t *testing.T) {
	t.Parallel()
	l := spendLines{path: filepath.Join(t.TempDir(), "log.jsonl"), base: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)}
	var s spendLog
	l.prompt(t, 0)
	l.cost(t, 5, 1)
	l.write(t, `{"kind":"session/pro`)
	pieces, _ := l.read(t, &s)
	assert.Equal(t, []string{"0–5 $1.00"}, pieces)
	l.write(t, "\n")
	l.prompt(t, 7)
	l.cost(t, 9, 3)
	pieces, _ = l.read(t, &s)
	assert.Equal(t, []string{"0–5 $1.00", "7–9 $2.00"}, pieces)
}

func TestCardTreeHoldsEachSessionOfACardOnce(t *testing.T) {
	t.Parallel()
	card := func(id, step string) *agentsapi.Card { return &agentsapi.Card{ID: id, Step: step} }
	rows := cardTree([]record{
		{ID: "dev", Agent: "claude", Card: card("c1", "dev")},
		{ID: "kid", lineage: lineage{ParentSession: "dev"}},
		{ID: "grandkid", lineage: lineage{ParentSession: "kid"}},
		{ID: "aside", lineage: lineage{ParentSession: "dev"}, Aside: &asideInfo{}},
		{ID: "reviewer", GateFor: &gateFor{Lander: "kid"}},
		{ID: "next", lineage: lineage{HandoffFrom: "dev"}},
		{ID: "next-kid", lineage: lineage{ParentSession: "next"}},
		{ID: "kid-of-a-lost-handoff", lineage: lineage{ParentSession: "dev", HandoffFrom: "deleted"}},
		{ID: "copy", lineage: lineage{HandoffTo: "after-copy", ImportedFrom: "dev", HandoffFrom: "dev"}},
		{ID: "after-copy", lineage: lineage{HandoffFrom: "copy"}},
		{ID: "codex", Agent: "codex", Card: card("c2", "design")},
		{ID: "revert", Card: card("c1~revert", "dev")},
		{ID: "stranger"},
	})
	got := map[string]string{}
	for _, r := range rows {
		_, twice := got[r.Session]
		assert.False(t, twice, r.Session)
		got[r.Session] = r.Card + " " + r.Step + " " + r.Under + " " + r.Parent
	}
	assert.Equal(t, map[string]string{
		"dev": "c1 dev  ", "kid": "c1 dev child dev", "grandkid": "c1 dev child kid", "aside": "c1 dev child dev",
		"reviewer": "c1 dev gate kid", "next": "c1 dev handoff dev", "next-kid": "c1 dev child next",
		"kid-of-a-lost-handoff": "c1 dev child dev", "codex": "c2 design  ", "revert": "c1~revert dev  ",
	}, got)
	assert.True(t, rows[0].Reports)
}
