package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/contract"
)

func TestEnvChangedKeepsGateEnvOnGitFailure(t *testing.T) {
	t.Parallel()
	old := map[string]string{agentSessionEnv: "agt_1", "CLUBMATE_LAND_COMMON": "/r/.git"}
	assert.False(t, envChanged(old, map[string]string{agentSessionEnv: "agt_1"}))
	assert.True(t, envChanged(old, map[string]string{agentSessionEnv: "agt_1", "CLUBMATE_LAND_COMMON": "/s/.git"}))
	assert.False(t, envChanged(old, old))
}

func TestAFailedTokenCallDoesNotRestartTheProcess(t *testing.T) {
	t.Parallel()
	old := map[string]string{agentSessionEnv: "agt_1", contract.SecretsCallerEnv: "cst_a", contract.SecretsURLEnv: "http://127.0.0.1:1"}
	assert.False(t, envChanged(old, map[string]string{agentSessionEnv: "agt_1"}))
	assert.True(t, envChanged(old, map[string]string{agentSessionEnv: "agt_1", contract.SecretsCallerEnv: "cst_a", contract.SecretsURLEnv: "http://127.0.0.1:2"}))
	gated := map[string]string{agentSessionEnv: "agt_1", contract.SecretsCallerEnv: "cst_a", "CLUBMATE_LAND_COMMON": "/r/.git"}
	assert.False(t, envChanged(gated, map[string]string{agentSessionEnv: "agt_1", contract.SecretsCallerEnv: "cst_a"}))
	assert.True(t, envChanged(map[string]string{agentSessionEnv: "agt_1"}, map[string]string{agentSessionEnv: "agt_1", contract.SecretsCallerEnv: "cst_a"}))
}

func TestInheritedCallerTokenIsDropped(t *testing.T) {
	t.Setenv(contract.SecretsCallerEnv, "cst_core")
	t.Setenv(contract.SecretsURLEnv, "http://127.0.0.1:1")
	assert.NotContains(t, strings.Join(agentEnv("wsp_1"), "\n"), "CLUBMATE_SECRETS_")
}
