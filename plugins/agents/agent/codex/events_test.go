package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/harness"
)

const updateEnv = "UPDATE_GOLDEN"

// asker gives each option of a permission in turn, and one answer to each question.
type asker struct {
	harness.Events
	request, option string
	options         []string
	answer          harness.Answer
}

func (a *asker) Permission(_ context.Context, _ string, r harness.PermissionRequest) harness.PermissionOutcome {
	a.request = string(r.Params())
	if a.option == "" {
		for _, o := range r.Options {
			a.options = append(a.options, o.OptionID)
		}
		return harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
	}
	return harness.PermissionOutcome{Outcome: harness.OutcomeSelected, OptionID: a.option}
}

func (a *asker) Ask(_ context.Context, _ string, q harness.Question) harness.Answer {
	a.request = string(q.Params())
	return a.answer
}

// TestJournal pins the format of the journal, which the logs on disk and the phones from the App Store read, and what Codex gets for each answer of the user.
func TestJournal(t *testing.T) {
	files, err := filepath.Glob("../../internal/fakecodex/recordings/*.jsonl")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			raw, err := os.ReadFile(file)
			require.NoError(t, err)
			asked := &asker{answer: harness.Answer{Action: harness.AnswerAccept, Content: map[string]any{"color_custom": "Green", "question_0": "Blue", "size": "L"}}}
			c := &server{events: asked, journal: newJournal()}
			var got strings.Builder
			for line := range strings.Lines(string(raw)) {
				var m struct {
					ID     json.RawMessage `json:"id"`
					Method string          `json:"method"`
					Params json.RawMessage `json:"params"`
				}
				require.NoError(t, json.Unmarshal([]byte(line), &m))
				if len(m.ID) > 0 {
					asked.options = []string{""}
					for i := 0; i < len(asked.options); i++ {
						asked.option = asked.options[i]
						reply, err := c.Request(t.Context(), string(m.ID), m.Method, m.Params)
						require.NoError(t, err)
						raw, err := json.Marshal(reply)
						require.NoError(t, err)
						if i == 0 {
							got.WriteString("ASKS " + asked.request + "\n")
						}
						got.WriteString("  " + asked.option + " -> " + string(raw) + "\n")
					}
				}
				var n notification
				var it item
				if json.Unmarshal(m.Params, &n) == nil && json.Unmarshal(n.Item, &it) == nil && isLater(it) && m.Method == "item/completed" {
					questions := laterQuestions(it.Questions)
					got.WriteString("ASKS " + string(questionSchema(questions)) + "\n  -> " + laterPrompt(it.ID, questions, asked.answer) + "\n")
				}
				for _, e := range c.journal.translate(m.Method, m.Params) {
					body, err := json.Marshal(e.body)
					require.NoError(t, err)
					got.WriteString(e.thread + " " + string(body) + "\n")
				}
			}
			golden := filepath.Join("testdata", strings.TrimSuffix(filepath.Base(file), "jsonl")+"txt")
			if os.Getenv(updateEnv) != "" {
				require.NoError(t, os.WriteFile(golden, []byte(got.String()), 0o600))
			}
			want, err := os.ReadFile(golden)
			require.NoError(t, err)
			assert.Equal(t, string(want), got.String())
		})
	}
}
