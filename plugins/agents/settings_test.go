package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func (f *fixture) settingsTree(t *testing.T) sdui.Node {
	t.Helper()
	var root sdui.Node
	if tree := f.settingsView(t); tree != "" {
		require.NoError(t, json.Unmarshal([]byte(tree), &root))
	}
	return root
}

func TestSettingsKeepEveryControl(t *testing.T) {
	t.Parallel()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(t.TempDir()))
	workspace := f.workspace(t, newRepo(t))
	require.NoError(t, os.WriteFile(filepath.Join(selfRepo(t, f), "prompt.md"), []byte("Be brief.\n"), 0o600))
	f.setSlots(t, workspace, true, testKind(1), simKind(2))
	want := []string{
		"button self-reset self-reset",
		"button slots-add slots-add",
		"button slots-edit/sim slots-edit",
		"button slots-edit/test slots-edit",
		"select close-after close-after",
		"select finish finish",
		"select handoff-limit handoff-limit",
		"select slots-maxwait slots-maxwait",
		"toggle land-queue-speculate land-queue-speculate",
		"toggle plain-language plain-language",
		"toggle self-enabled self-enabled",
		"toggle slots-enabled slots-enabled",
	}

	testutil.Eventually(t, func() bool { return len(testutil.ControlActions(f.settingsTree(t))) == len(want) }, wait)
	assert.Equal(t, want, testutil.ControlActions(f.settingsTree(t)))
}

func TestSettingsGroupsSayWhatIsOn(t *testing.T) {
	t.Parallel()
	env, _ := slotEnv(t)
	f := startEnv(t, env, slotScript(t.TempDir()))
	workspace := f.workspace(t, newRepo(t))
	summaries := func() map[string]any {
		out := map[string]any{}
		for _, n := range f.settingsTree(t).Children {
			if n.Props["section"] == sdui.SectionGroup {
				out[n.ID] = n.Props["summary"]
			}
		}
		return out
	}
	f.setSlots(t, workspace, true, testKind(3), simKind(2))
	testutil.Eventually(t, func() bool {
		s := summaries()
		return s["automatic"] == "Handoff at 250k tokens" && s["limits"] == "up to 2 simulators, 3 tests · 8 min max wait"
	}, wait)

	f.setSlots(t, workspace, false, testKind(3), simKind(2))
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": "", "slot": "agents.settings", "nodeId": "handoff-limit", "action": "handoff-limit", "value": "never"}, nil))
	testutil.Eventually(t, func() bool {
		return assert.ObjectsAreEqual(map[string]any{"automatic": "Off", "limits": "Off"}, summaries())
	}, wait)
}
