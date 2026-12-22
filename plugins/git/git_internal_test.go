package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDisplayableEscapesRuleLookalikesAtLineStart(t *testing.T) {
	t.Parallel()
	got := displayable("━━━━ .clubmate/teardown.sh\n———— x\n- item\necho ━━\n", false)
	assert.Equal(t, `\u{2501}━━━ .clubmate/teardown.sh`+"\n"+`\u{2014}——— x`+"\n- item\necho ━━\n", got)
}

func TestAgentCallsNeverDiscard(t *testing.T) {
	t.Parallel()
	app := call{args: worktreeArgs{Discard: true}, via: discardPlugin}
	assert.NoError(t, app.costRefused())
	step := call{args: worktreeArgs{Left: true}, via: discardPlugin, agentCall: true}
	assert.ErrorIs(t, step.costRefused(), errDiscardRefused)
}
