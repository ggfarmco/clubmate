package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/agents/harness"
)

// openQuestion waits for the test before it answers.
type openQuestion struct {
	asker
	asked  chan struct{}
	answer chan harness.Answer
}

func (o *openQuestion) Update(string, harness.Update) {}

func (o *openQuestion) Ask(ctx context.Context, _ string, _ harness.Question) harness.Answer {
	close(o.asked)
	select {
	case a := <-o.answer:
		return a
	case <-ctx.Done():
		return harness.Answer{Action: harness.AnswerCancel}
	}
}

// TestAnAnswerAfterTheTurn holds that a question of a new model outlives its turn: the answer starts the agent again, and a stop ends the wait.
func TestAnAnswerAfterTheTurn(t *testing.T) {
	for name, c := range map[string]struct {
		act   func(c *server, o *openQuestion)
		turns int
		want  string
	}{
		"answer": {func(c *server, o *openQuestion) {
			c.mu.Lock()
			c.threads["T"].mode = modes[0]
			c.mu.Unlock()
			o.answer <- harness.Answer{Action: harness.AnswerAccept, Content: map[string]any{"question_0": "Blue"}}
		}, 2, harness.StopEndTurn},
		"dismissed": {func(_ *server, o *openQuestion) { o.answer <- harness.Answer{Action: harness.AnswerCancel} }, 1, harness.StopEndTurn},
		"stop":      {func(c *server, _ *openQuestion) { _ = c.Cancel(context.Background(), "T") }, 1, harness.StopCancelled},
	} {
		t.Run(name, func(t *testing.T) {
			hear, say := io.Pipe()
			read, write := io.Pipe()
			t.Cleanup(func() { _ = say.Close() })
			o := &openQuestion{asked: make(chan struct{}), answer: make(chan harness.Answer, 1)}
			s := newServer(harness.Stream{In: write, Out: hear}, o, nil, process{}, guard{})
			s.threads["T"] = &thread{id: "T", mode: defaultMode()}
			prompts := make(chan string, 2)
			go func() {
				turns := 0
				for in := bufio.NewScanner(read); in.Scan(); {
					var m struct {
						ID     json.RawMessage `json:"id"`
						Params turnStartParams `json:"params"`
					}
					_ = json.Unmarshal(in.Bytes(), &m)
					turns++
					prompts <- m.Params.SandboxPolicy.Type + m.Params.Input[0].Text
					id := `{"id":"turn-` + string(rune('0'+turns)) + `","status":"completed"}`
					question := `{"method":"item/completed","params":{"threadId":"T","item":{"type":"agentMessage","id":"m","delivery":"async","questions":[{"title":"Which?","options":["Red","Blue"]}]}}}` + "\n"
					if turns > 1 {
						question = ""
					}
					_, _ = io.WriteString(say, `{"id":`+string(m.ID)+`,"result":{"turn":`+id+`}}`+"\n"+question+`{"method":"turn/completed","params":{"threadId":"T","turn":`+id+"}}\n")
				}
			}()
			var ended harness.Ended
			var err error
			done := make(chan struct{})
			go func() {
				defer close(done)
				ended, err = s.Prompt(t.Context(), "T", harness.Prompt{ID: "p", Blocks: []harness.ContentBlock{{Type: "text", Text: "ask"}}})
			}()
			<-o.asked
			testutil.Eventually(t, func() bool {
				s.mu.Lock()
				defer s.mu.Unlock()
				return s.threads["T"].run == nil
			}, 10*time.Second)
			c.act(s, o)
			<-done
			require.NoError(t, err)
			assert.Equal(t, c.want, ended.StopReason)
			require.Len(t, prompts, c.turns)
			<-prompts
			if c.turns > 1 {
				last := <-prompts
				assert.Contains(t, last, `"answer":"Blue"`)
				assert.Contains(t, last, policyReadOnly, "the mode of now, not of the first turn")
			}
		})
	}
}
