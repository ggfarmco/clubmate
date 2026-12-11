package main_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestAutoKillSweepsAStoredWorkspaceNobodyOpened(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t)
	p := h.CreateWorkspace(t, "demo")
	require.NoError(t, h.KV.Set(t.Context(), "processes", "autokill/"+p.ID, json.RawMessage("true")))
	orphan := testutil.StartOrphanSession(t, h.Svc, p.ID)

	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/processes", "plugins/processes/plugin.json"))

	testutil.Eventually(t, func() bool { return !testutil.Alive(orphan) }, 15*time.Second)
}
