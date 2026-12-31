package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const (
	cutOld  = "agt_00000000000000a1"
	cutNext = "agt_00000000000000a2"
	cutKid  = "agt_00000000000000a3"
	cutBy   = "agt_00000000000000a4"
)

// cutHandoff starts the plugin on the records that a stop in the middle of a handoff left.
func cutHandoff(t *testing.T, env []string, old, next map[string]any) (f *fixture, workspace string) {
	t.Helper()
	repo := newRepo(t)
	f = startSeeded(t, env, map[string]any{"resume": true, "image": true, "prompt": []any{}}, func(h *testutil.PluginHarness) {
		made, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
		require.NoError(t, err)
		workspace = made.ID
		image := filepath.Join(h.Dirs.PluginState("agents"), "uploads", cutOld, "up1", "image")
		require.NoError(t, os.MkdirAll(filepath.Dir(image), 0o700))
		write(t, image, "png")
		seed := func(id string, fields map[string]any) {
			rec := map[string]any{"id": id, "workspace": workspace, "worktree": repo, "agent": "claude", "status": "idle", "createdAt": time.Now(), "updatedAt": time.Now()}
			for k, v := range fields {
				rec[k] = v
			}
			raw, err := json.Marshal(rec)
			require.NoError(t, err)
			raw = []byte(strings.ReplaceAll(string(raw), "IMAGE", image))
			require.NoError(t, h.KV.Set(t.Context(), "agents", "session/"+workspace+"/"+id, raw))
		}
		old["handing"], old["handoffNotes"], old["handoffRequest"] = cutNext, "context 300k", "req-1"
		seed(cutOld, old)
		seed(cutKid, map[string]any{"parentSession": cutOld})
		seed(cutBy, nil)
		if next != nil {
			next["handoffFrom"] = cutOld
			seed(cutNext, next)
		}
	})
	return f, workspace
}

func brief() map[string]any { return map[string]any{"id": "handoff-" + cutNext, "text": "BRIEF go on"} }

func waitingPrompts() []map[string]any {
	return []map[string]any{
		{"id": "q1", "text": "USER one", "attachments": []map[string]any{{"kind": "image", "path": "IMAGE", "name": "image", "mimeType": "image/png"}}},
		{"id": "q2", "text": "AGENT two", "from": cutBy, "relayed": true},
	}
}

func TestAStopAfterEachStepOfAHandoffLeavesOneSessionWithEachPromptOnce(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		old, next map[string]any
		goesOn    string
	}{
		"4, the intent": {old: map[string]any{"status": "done", "queue": waitingPrompts()}, goesOn: cutOld},
		"5, the heir":   {old: map[string]any{"status": "done", "queue": waitingPrompts()}, next: map[string]any{"queue": []any{brief()}}, goesOn: cutNext},
		"6, the close":  {old: map[string]any{"status": "closed", "queue": waitingPrompts()}, next: map[string]any{"queue": []any{brief()}}, goesOn: cutNext},
		"7, the queue": {
			old:    map[string]any{"status": "closed", "queue": waitingPrompts()},
			next:   map[string]any{"queue": append([]map[string]any{brief()}, waitingPrompts()...), "applied": []map[string]any{{"id": "q1", "state": "done", "at": time.Now()}, {"id": "q2", "state": "done", "at": time.Now()}}},
			goesOn: cutNext,
		},
		"8, the link": {old: map[string]any{"status": "closed", "handoffTo": cutNext}, next: map[string]any{"queue": append([]map[string]any{brief()}, waitingPrompts()...)}, goesOn: cutNext},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, workspace := cutHandoff(t, nil, c.old, c.next)

			old := f.waitRecord(t, workspace, cutOld, "an end of the handoff", func(r record) bool { return r.Handing == "" && (r.HandoffTo != "" || c.goesOn == cutOld) })
			f.waitStatus(t, workspace, c.goesOn, "done")
			texts := func() string {
				var out []string
				for _, p := range f.calls(t, "session/prompt") {
					out = append(out, promptText(t, p))
				}
				return strings.Join(out, "\n")
			}
			want := []string{"USER one", "AGENT two"}
			if c.goesOn == cutNext {
				want = append(want, "BRIEF go on")
				assert.Equal(t, "closed", old.Status)
				assert.Equal(t, cutNext, old.HandoffTo)
				assert.Equal(t, cutNext, f.session(t, workspace, cutKid).ParentSession)
			} else {
				assert.Empty(t, f.session(t, workspace, cutNext).ID)
			}
			testutil.Eventually(t, func() bool {
				all := texts()
				for _, w := range want {
					if !strings.Contains(all, w) {
						return false
					}
				}
				return true
			}, wait)
			testutil.Never(t, func() bool {
				all := texts()
				for _, w := range want {
					if strings.Count(all, w) != 1 {
						return true
					}
				}
				return false
			}, 300*time.Millisecond)
			if c.next != nil {
				assert.Len(t, f.calls(t, "session/new"), 1, "one agent runs")
			}
		})
	}
}

func TestAHandoffThatStoppedHalfWayKeepsTheMessagesAndGoesOnFromARepeat(t *testing.T) {
	t.Parallel()
	f, workspace := cutHandoff(t, nil, map[string]any{"status": "closed", "queue": waitingPrompts()}, map[string]any{"queue": []any{brief()}})
	f.waitStatus(t, workspace, cutNext, "done")
	image := filepath.Join(f.h.Dirs.PluginState("agents"), "uploads", cutNext, "up1", "image")
	data, err := os.ReadFile(image)
	require.NoError(t, err)
	assert.Equal(t, "png", string(data))
	var again struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": cutOld, "request": "req-1"}, &again))
	assert.Equal(t, cutNext, again.Session)
	require.ErrorContains(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": cutOld, "request": "req-2"}, nil), "already handed off")
}

func TestAWriteThatFailsInAHandoffKeepsItOpenForARepeat(t *testing.T) {
	t.Parallel()
	var locked string
	repo := newRepo(t)
	var workspace string
	f := startSeeded(t, nil, map[string]any{"resume": true, "prompt": []any{}}, func(h *testutil.PluginHarness) {
		made, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
		require.NoError(t, err)
		workspace = made.ID
		locked = filepath.Join(h.Dirs.PluginState("agents"), "uploads", cutOld, "up1", "file")
		require.NoError(t, os.MkdirAll(filepath.Dir(locked), 0o700))
		require.NoError(t, os.WriteFile(locked, []byte("x"), 0o000))
		for id, rec := range map[string]map[string]any{
			cutOld:  {"status": "closed", "handing": cutNext, "handoffRequest": "req-1", "queue": []map[string]any{{"id": "q1", "text": "USER one", "attachments": []map[string]any{{"kind": "file", "path": locked}}}}},
			cutNext: {"status": "idle", "handoffFrom": cutOld, "queue": []any{brief()}},
		} {
			rec["id"], rec["workspace"], rec["worktree"], rec["agent"], rec["createdAt"], rec["updatedAt"] = id, workspace, repo, "claude", time.Now(), time.Now()
			raw, err := json.Marshal(rec)
			require.NoError(t, err)
			require.NoError(t, h.KV.Set(t.Context(), "agents", "session/"+workspace+"/"+id, raw))
		}
	})
	type row struct {
		ID  string `json:"id"`
		Can struct {
			Actions map[string]struct{ Code, Text string } `json:"actions"`
		} `json:"can"`
	}
	refused := func() string {
		var rows []row
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &rows))
		for _, r := range rows {
			require.NotEqual(t, cutNext, r.ID, "the new session shows before the handoff is over")
			if r.ID == cutOld {
				return r.Can.Actions["handoff"].Code
			}
		}
		return ""
	}
	require.Equal(t, "notFinished", refused())
	require.ErrorContains(t, f.run(t, workspace, "agents.resume", map[string]any{"session": cutOld}, nil), "handed off")
	f.prompt(t, workspace, cutOld, "USER later")
	require.ErrorContains(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": cutOld, "request": "req-2"}, nil), "not finished")
	require.Error(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": cutOld, "request": "req-1"}, nil))
	require.Empty(t, f.calls(t, "session/prompt"))

	require.NoError(t, os.Chmod(locked, 0o600))
	var again struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": cutOld, "request": "req-1"}, &again))
	assert.Equal(t, cutNext, again.Session)
	f.waitStatus(t, workspace, cutNext, "done")
	prompts := f.calls(t, "session/prompt")
	require.NotEmpty(t, prompts)
	var all string
	for _, p := range prompts {
		all += promptText(t, p)
	}
	assert.Equal(t, 1, strings.Count(all, "BRIEF go on"))
	assert.Equal(t, 1, strings.Count(all, "USER one"))
	assert.Equal(t, 1, strings.Count(all, "USER later"))
	assert.Less(t, strings.Index(all, "USER one"), strings.Index(all, "USER later"))
}
