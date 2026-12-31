package probe_test

import (
	"testing"

	"clubmate/internal/testutil"
	"clubmate/plugins/agents/agent/probe"
	"clubmate/plugins/agents/harness/harnesstest"
)

func TestHarness(t *testing.T) {
	harnesstest.Run(t, harnesstest.Subject{
		Agent:   probe.Agent{},
		Command: testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		Cannot: map[harnesstest.Ability]string{
			harnesstest.Resume: "the probe keeps no thread after its process ends",
			harnesstest.Fork:   "the probe opens no branch of a thread",
			harnesstest.Steer:  "the probe takes no prompt in a turn",
			harnesstest.Hooks:  "the probe runs no hook of Clubmate",
			harnesstest.Quotas: "the probe has no account",
			harnesstest.Text:   "the probe has no text without a session",
		},
	})
}
