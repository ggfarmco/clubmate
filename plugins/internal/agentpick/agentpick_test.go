package agentpick

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTargetFindsTheOwnerOfEveryControlNode(t *testing.T) {
	for id, owner := range map[string]string{
		"cj_a/agent":                           "cj_a",
		"cj_a/agent/panel":                     "cj_a",
		"cj_a/agent/a/0":                       "cj_a",
		"graph:g/node/agent/agent":             "graph:g/node/agent",
		"graph:g/node/agent/agent/m/12":        "graph:g/node/agent",
		"graph:g/node/agent/agent/reset/codex": "graph:g/node/agent",
		"graph:g/node/agent/agent/panel":       "graph:g/node/agent",
	} {
		got, ok := Target(id)
		assert.True(t, ok, id)
		assert.Equal(t, owner, got, id)
	}
	for _, id := range []string{"cj_a/agents", "cj_a/agent/x/0", "cj_a/agent/a/b", "cj_a/run"} {
		_, ok := Target(id)
		assert.False(t, ok, id)
	}
}
