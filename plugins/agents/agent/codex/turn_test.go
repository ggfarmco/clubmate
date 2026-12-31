package codex

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/harness"
)

// TestOutcomeAfterBreak holds that a prompt goes out again only when Codex surely does not have it.
func TestOutcomeAfterBreak(t *testing.T) {
	turns := func(status string) []turn {
		return []turn{{ID: "t2", Status: status, Items: []turnItem{{Type: "userMessage", ClientID: "p2"}, {Type: "userMessage", ClientID: "steered"}}}, {ID: "t1", Status: turnCompleted}}
	}
	for name, c := range map[string]struct {
		turns      []turn
		prompt, id string
		want       harness.TurnEnd
	}{
		"ended after the last word":       {turns("completed"), "p2", "", harness.TurnEnded},
		"cut in the turn":                 {turns("interrupted"), "p2", "t2", harness.TurnInterrupted},
		"no end on the disk":              {turns("inProgress"), "p2", "", harness.TurnInterrupted},
		"never arrived":                   {turns("completed"), "p3", "", harness.TurnNotSent},
		"accepted, but not on the disk":   {turns("completed"), "p3", "t3", harness.TurnUnknown},
		"a prompt with no id, no answer":  {turns("completed"), "", "", harness.TurnUnknown},
		"a prompt with no id, but a turn": {turns("completed"), "", "t2", harness.TurnEnded},
	} {
		got, _ := outcomeOf(c.turns, c.prompt, c.id)
		assert.Equal(t, c.want, got.End, name)
	}
}
