package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSlotRanSendsOnlyTheIDAndTheTime(t *testing.T) {
	t.Setenv(agentSessionEnv, "agt_0123456789abcdef")
	long := strings.Repeat("x", 3<<20)
	var calls []map[string]any
	call := func(_ context.Context, args map[string]any) error {
		calls = append(calls, args)
		return errors.New("the plugin does not answer")
	}

	slotRan(t.Context(), strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"cat a"},"tool_response":{"stdout":"`+long+`"},"tool_use_id":"toolu_1","duration_ms":4095}`), call)
	slotRan(t.Context(), strings.NewReader(`{"tool_name":"Bash","tool_use_id":"toolu_2"}`), call)

	assert.Equal(t, []map[string]any{{"call": "toolu_1", "ms": int64(4095)}}, calls)
}
