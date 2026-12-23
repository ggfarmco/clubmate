package main_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const (
	cutOffText = "Your turn was cut off by a restart"
	quiet      = 2 * time.Second
)

func longTurn(t *testing.T) map[string]any {
	t.Helper()
	return map[string]any{"resume": true, "prompt": []map[string]any{{"match": "long", "wait": holdFile(t)}}}
}

func (f *fixture) promptsTo(t *testing.T, agentSession, substr string) []string {
	t.Helper()
	var out []string
	for _, c := range f.calls(t, "session/prompt") {
		var p struct {
			SessionID string `json:"sessionId"`
		}
		require.NoError(t, json.Unmarshal(c.Params, &p))
		if text := promptText(t, c); p.SessionID == agentSession && strings.Contains(text, substr) {
			out = append(out, text)
		}
	}
	return out
}

func (f *fixture) agentID(t *testing.T, workspace, session string) string {
	t.Helper()
	var id string
	testutil.Eventually(t, func() bool {
		id = f.session(t, workspace, session).AgentSessionID
		return id != ""
	}, wait)
	return id
}
