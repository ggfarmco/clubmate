package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

// A stop before the first answer of Codex must not lose the task, and must not send it twice.
func TestATaskThatAStopCutShortReachesCodexOnce(t *testing.T) {
	for deaf, goesOn := range map[string]int{"early": 0, "saved": 1} {
		t.Run(deaf, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			f := startEnv(t, []string{"CLUBMATE_AGENTS_COMMAND_CODEX=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakecodex"), "FAKECODEX_DIR=" + dir}, map[string]any{})
			ws := f.workspace(t, newRepo(t))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "deaf"), []byte(deaf), 0o600))
			var out startReply
			require.NoError(t, f.run(t, ws, "agents.new", map[string]any{"agent": "codex", "prompt": "the task itself"}, &out))
			prompts := func(part string) (n int) {
				for _, e := range f.transcript(t, ws, out.Session).Entries {
					if e.Kind == "user" && strings.Contains(e.Text, part) {
						n++
					}
				}
				return n
			}
			testutil.Eventually(t, func() bool {
				kept, _ := os.ReadFile(filepath.Join(dir, f.session(t, ws, out.Session).AgentSessionID+".json"))
				return prompts("the task itself") == 1 && (deaf == "early" || strings.Contains(string(kept), "inProgress"))
			}, wait)
			require.NoError(t, os.Remove(filepath.Join(dir, "deaf")))

			f.restartPlugin(t, ws)
			f.waitStatus(t, ws, out.Session, "done")
			assert.Equal(t, 1, prompts("the task itself"))
			assert.Equal(t, goesOn, prompts("cut off by a restart"))
			var thread struct{ Turns []json.RawMessage }
			raw, err := os.ReadFile(filepath.Join(dir, f.session(t, ws, out.Session).AgentSessionID+".json"))
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &thread))
			assert.Len(t, thread.Turns, 1+goesOn)
		})
	}
}
