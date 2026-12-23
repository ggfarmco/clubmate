package main_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestARestartInTheMiddleOfAHandoffLeavesOneSessionAtWork(t *testing.T) {
	t.Parallel()
	const old, next, kid = "agt_00000000000000a1", "agt_00000000000000a2", "agt_00000000000000a3"
	for name, c := range map[string]struct {
		old, next map[string]any
	}{
		"before the next session is stored": {old: map[string]any{"status": "closed"}},
		"before the two are linked":         {old: map[string]any{"status": "done"}, next: map[string]any{}},
		"before the next session starts":    {old: map[string]any{"status": "closed", "handoffTo": next}, next: map[string]any{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := newRepo(t)
			var workspace string
			f := startSeeded(t, nil, map[string]any{"resume": true, "prompt": []any{}}, func(h *testutil.PluginHarness) {
				made, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
				require.NoError(t, err)
				workspace = made.ID
				seed := func(id string, fields map[string]any) {
					rec := map[string]any{"id": id, "workspace": workspace, "worktree": repo, "agent": "claude", "status": "idle", "createdAt": time.Now(), "updatedAt": time.Now()}
					for k, v := range fields {
						rec[k] = v
					}
					raw, err := json.Marshal(rec)
					require.NoError(t, err)
					require.NoError(t, h.KV.Set(t.Context(), "agents", "session/"+workspace+"/"+id, raw))
				}
				c.old["handing"], c.old["handoffNotes"] = next, "context 300k"
				seed(old, c.old)
				seed(kid, map[string]any{"parentSession": old})
				if c.next != nil {
					c.next["handoffFrom"] = old
					c.next["queue"] = []map[string]any{{"id": "q1", "text": "go on from here"}}
					seed(next, c.next)
				}
			})

			if c.next == nil {
				rec := f.waitRecord(t, workspace, old, "a session that can go on", func(r record) bool { return r.Handing == "" })
				assert.Equal(t, "closed", rec.Status)
				require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": old}, nil))
				return
			}
			f.waitStatus(t, workspace, next, "done")
			rec := f.waitRecord(t, workspace, old, "a finished handoff", func(r record) bool { return r.Handing == "" })
			assert.Equal(t, "closed", rec.Status)
			assert.Equal(t, next, rec.HandoffTo)
			assert.Equal(t, next, f.session(t, workspace, kid).ParentSession)
			prompts := f.calls(t, "session/prompt")
			require.Len(t, prompts, 1)
			assert.True(t, strings.HasSuffix(promptText(t, prompts[0]), "go on from here"))
		})
	}
}
