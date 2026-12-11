package cli_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/cli"
	"clubmate/internal/testutil"
)

func startEchoPlugin(t *testing.T, manifest string) {
	t.Helper()
	h := testutil.NewHarness(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	h.Start(t, testutil.EchoPluginDirAs(t, manifest))
	testutil.Eventually(t, func() bool { return h.Sup.Statuses()[0].State == "running" }, 5*time.Second)
	h.Client(t)
	t.Setenv("CLUBMATE_STATE_DIR", h.Dirs.State)
	t.Setenv("CLUBMATE_RUNTIME_DIR", h.Dirs.Runtime)
	t.Setenv("CLUBMATE_WORKSPACE_ID", p.ID)
}

func TestUIActSendsTheSessionAsCaller(t *testing.T) {
	startEchoPlugin(t, `{"id":"alpha","name":"alpha","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"alpha","title":"Alpha"}],"screens":[{"id":"alpha.list"}]}}`)
	t.Setenv("CLUBMATE_AGENT_SESSION", "")
	assert.Contains(t, string(run(t, "ui", "act", "alpha.list", "say", "--value", `"hi"`)), `"said"`)
	t.Setenv("CLUBMATE_AGENT_SESSION", "agt_0123456789abcdef")
	root := cli.NewRoot(&bytes.Buffer{}, &bytes.Buffer{})
	root.SetArgs([]string{"ui", "act", "alpha.list", "say"})
	assert.ErrorContains(t, root.Execute(), "an agent acts only on an open screen")
}

func TestSplitLine(t *testing.T) {
	tests := map[string]struct {
		file string
		line int
	}{
		"a:b.go:3":   {"a:b.go", 3},
		"x.go:0":     {"x.go", 0},
		"x.go:12:5":  {"x.go", 12},
		"src/x.go:7": {"src/x.go", 7},
		"x.go":       {"x.go", 0},
	}
	for arg, want := range tests {
		file, line := cli.SplitLine(arg)
		assert.Equal(t, want.file, file, arg)
		assert.Equal(t, want.line, line, arg)
	}
}
