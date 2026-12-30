package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestCodexRoute holds that Codex runs through its App Server unless the setting says codex-acp, and that a session that did leave it is marked for good.
func TestCodexRoute(t *testing.T) {
	for _, c := range []struct{ agent, last, setting, want string }{
		{"codex", "", "", "direct"},
		{"codex", "acp", "", "direct"},
		{"codex", "", "acp", ""},
		{"codex", "", "direct", "direct"},
		{"codex", "acp", "direct", "direct"},
		{"codex", "direct", "acp", "acp"},
		{"codex", "acp", "acp", "acp"},
		{"claude", "", "direct", ""},
	} {
		assert.Equal(t, c.want, nextRoute(c.agent, c.last, c.setting), c)
	}
}
