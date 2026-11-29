package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnvChangedKeepsGateEnvOnGitFailure(t *testing.T) {
	t.Parallel()
	old := map[string]string{agentSessionEnv: "agt_1", "CLUBMATE_LAND_COMMON": "/r/.git"}
	assert.False(t, envChanged(old, map[string]string{agentSessionEnv: "agt_1"}))
	assert.True(t, envChanged(old, map[string]string{agentSessionEnv: "agt_1", "CLUBMATE_LAND_COMMON": "/s/.git"}))
	assert.False(t, envChanged(old, old))
}
