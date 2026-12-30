package acpconn_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/agents/agent/claude"
	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/harness/harnesstest"
)

const script = `{"resume": true, "steering": true%s, "prompt": [
	{"match": "SAY", "echo": true},
	{"match": "HOLD", "echo": true}, {"match": "HOLD", "wait": "never"},
	{"match": "ASK", "elicitation": {"mode": "form", "message": "Which one?", "requestedSchema": {"type": "object", "properties": {"q": {"type": "string"}}}}},
	{"match": "TOOL", "permission": {"toolCall": {"toolCallId": "t1", "title": "ls"}, "options": [{"optionId": "yes", "name": "Yes", "kind": "allow_once"}, {"optionId": "no", "name": "No", "kind": "reject_once"}]}},
	{"match": "BAD HOOK", "permission": {"toolCall": {"toolCallId": "t2", "title": "ls"}, "options": [{"optionId": "no", "name": "No", "kind": "reject_once"}]}},
	{"match": "DIE", "exit": 1},
	{"match": "USED", "update": {"sessionUpdate": "usage_update", "size": 200000, "used": 1000}}]}`

func TestHarness(t *testing.T) {
	fake := testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent")
	env := func(t *testing.T, more string) []string {
		path := filepath.Join(t.TempDir(), "script.json")
		require.NoError(t, os.WriteFile(path, fmt.Appendf(nil, script, more), 0o600))
		return []string{"FAKEAGENT_SCRIPT=" + path}
	}
	cannot := map[harnesstest.Ability]string{
		harnesstest.Quotas: "ACP has no request for the limits: they come from the files of the agent",
		harnesstest.Text:   "ACP has no text without a session",
	}
	t.Run("claude", func(t *testing.T) {
		harnesstest.Run(t, harnesstest.Subject{Agent: claude.New(), Command: fake, Env: env(t, `, "fork": true`), Cannot: cannot})
	})
	t.Run("codex", func(t *testing.T) {
		less := maps.Clone(cannot)
		less[harnesstest.Fork] = "codex-acp opens no branch of a thread"
		less[harnesstest.Hooks] = "codex-acp runs no hook of Clubmate"
		harnesstest.Run(t, harnesstest.Subject{Agent: codex.New(), Command: fake, Env: env(t, ""), Cannot: less})
	})
}
