package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/harness"
)

func talk(id string, says ...any) transcriptView {
	v := transcriptView{Session: record{coreSection: coreSection{ID: id, Worktree: "/repo"}}}
	for _, one := range says {
		en, ok := one.(*entry)
		if !ok {
			en = &entry{Kind: entryUser, Text: one.(string)}
			v.Turns = append(v.Turns, turnInfo{Turn: len(v.Turns) + 1})
		}
		en.Turn = len(v.Turns)
		v.Entries = append(v.Entries, en)
	}
	return v
}

func reply(text string) *entry { return &entry{Kind: entryAgent, Text: text} }

// The next session has only this text. A word of the user that is not in it is named, so the agent reads it first.
func TestTheBriefOfAHandoffHasEachWordOfTheUserOrNamesItsTurn(t *testing.T) {
	t.Parallel()
	var el elicitation
	assert.NoError(t, json.Unmarshal([]byte(`{"message":"Which store?","fields":[{"key":"s","type":"choice","title":"Store","options":[{"value":"r","label":"Redis"}]}]}`), &el))
	answer := &entry{Kind: entryElicitation, Elicitation: &el, Response: &harness.Answer{Action: harness.AnswerAccept, Content: map[string]any{"s": "r"}}}
	first := talk("agt_1", "change A", reply("I plan A"), answer, "only B", reply("B it is"), "go on", reply("done B"))
	brief := handoffBrief(handoffFacts{View: first, Note: "then C", Work: handoffWork{Branch: "topic", Base: "main", Changed: []string{"b.go"}, Open: []string{"b.go"}}})
	for _, want := range []string{"change A", "Redis", "turn 2: only B", "turn 3: go on", "done B", "Branch: topic, from main", "Changed since main: b.go", "Session agt_1: turns 1-2.", "then C"} {
		assert.Contains(t, brief, want)
	}

	second := talk("agt_2", brief, reply("C started"), "no D", reply("ok"))
	again := handoffBrief(handoffFacts{View: second, Earlier: []transcriptView{first}})
	for _, want := range []string{"Task (turn 1 of the earlier session agt_1):\nchange A", "turn 2 of the earlier session agt_1: only B", "then C", "turn 2: no D", "Session agt_1: turns 1-3. Session agt_2: turns 1."} {
		assert.Contains(t, again, want)
	}
	assert.Equal(t, 1, strings.Count(again, "only B"), "a brief is not in the next one")

	long := []any{"task"}
	for i := range 20 {
		long = append(long, fmt.Sprintf("rule %d ", i)+strings.Repeat("x", 1500))
	}
	told := handoffBrief(handoffFacts{View: talk("agt_3", long...), Note: "notes", Told: true})
	assert.Contains(t, told, "rule 19 ")
	assert.NotContains(t, told, "rule 3 ")
	assert.Contains(t, told, "Session agt_3: turns 2-14.")
}
