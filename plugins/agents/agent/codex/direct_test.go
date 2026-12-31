package codex_test

import (
	"testing"

	"clubmate/internal/testutil"
	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/harness/harnesstest"
)

func TestHarness(t *testing.T) {
	harnesstest.Run(t, harnesstest.Subject{
		Agent:   codex.Direct{},
		Command: testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakecodex"),
		Env:     []string{"FAKECODEX_DIR=" + t.TempDir()},
	})
}
