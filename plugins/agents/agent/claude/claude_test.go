package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/agent"
)

func TestChromeFollowsClaudeCodeDefault(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	assert.False(t, chromeByDefault())
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"claudeInChromeDefaultEnabled":true}`), 0o600))
	assert.True(t, chromeByDefault())
}

func TestChromeOnlyForUnrestrictedSessions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"claudeInChromeDefaultEnabled":true}`), 0o600))
	assert.Equal(t, map[string]*string{"chrome": nil}, New().Session(agent.SessionInput{RecordID: "a", Chrome: true}).Meta.ClaudeCode.Options.ExtraArgs)
	assert.Nil(t, New().Session(agent.SessionInput{RecordID: "a", Chrome: true, Restricted: true}).Meta.ClaudeCode.Options.ExtraArgs)
	assert.Nil(t, New().Session(agent.SessionInput{RecordID: "a"}).Meta.ClaudeCode.Options.ExtraArgs)
}
