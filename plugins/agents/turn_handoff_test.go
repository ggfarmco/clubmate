package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

func TestRelayedTurnThatFailedOrWasCancelledHandsNothingOff(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]string{
		"error":     `{"turn":1,"kind":"turn_end","payload":{"error":"acp error -32603: exit status 1"}}`,
		"cancelled": `{"turn":1,"kind":"turn_end","payload":{"stopReason":"cancelled"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			lines := []string{
				`{"turn":1,"kind":"session/prompt","payload":{"prompt":[{"type":"text","text":"coder finished"}],"relayed":true}}`,
				`{"turn":1,"kind":"session/update","payload":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Half done"}}}`,
				end,
			}
			path := filepath.Join(t.TempDir(), "s.jsonl")
			require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
			s := newSession(record{ID: "agt_1", Run: &agentsapi.Run{ID: "gr_1", Next: []string{"Reviewer"}}}, newEventLog(path), false, func(string, bool) {})

			for _, en := range s.view(0).Entries {
				assert.Nil(t, en.Handoff, en.Text)
			}
		})
	}
}

func TestQueuedUserPromptMergedWithARelayedOneMakesAUserTurn(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "agt_1"}, nil, true, nil)
	s.mu.Lock()
	s.enqueueLocked(promptArgs{Text: "edge"})
	relayed, _ := s.dequeueLocked()
	s.sending = nil
	s.enqueueLocked(promptArgs{Text: "edge"})
	s.enqueueLocked(promptArgs{Text: "mine", User: true})
	merged, _ := s.dequeueLocked()
	s.mu.Unlock()

	assert.Equal(t, []bool{false, true}, []bool{relayed.User, merged.User})
	assert.Equal(t, "edge\n\nmine", merged.Text)
}
