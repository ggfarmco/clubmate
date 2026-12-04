package cli_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/cli"
	"clubmate/internal/testutil"
)

type echoed struct {
	Plugin string         `json:"plugin"`
	Args   map[string]any `json:"args"`
}

func startEcho(t *testing.T, command string) {
	t.Helper()
	startEchoPlugin(t, fmt.Sprintf(`{"id":"alpha","name":"alpha","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[%s]}}`, command))
}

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

func TestCLIOpenUsesCapability(t *testing.T) {
	startEcho(t, `{"id":"alpha.say","title":"Open","provides":["editor.open"],"args":{"properties":{"path":{"type":"string"},"line":{"type":"integer"}},"required":["path"]}}`)
	var out echoed
	require.NoError(t, json.Unmarshal(run(t, "open", "/tmp/x.go:3"), &out))
	assert.Equal(t, echoed{Plugin: "alpha", Args: map[string]any{"path": "/tmp/x.go", "line": 3.0}}, out)
}

func TestDescribeShowsDetailsAndArgsHiddenFromAgents(t *testing.T) {
	startEcho(t, `{"id":"alpha.say","title":"Open","description":"Opens a file.","details":"Only in the Code section.","agent":true,"args":{"properties":{"origin":{"type":"string","agentHidden":true}}}}`)

	out := string(run(t, "command", "describe", "alpha.say"))

	assert.Contains(t, out, "Only in the Code section.")
	assert.NotContains(t, out, "Opens a file.")
	assert.Contains(t, out, "origin (string) [not for agents]")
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

func TestCommandRunCoercesKeyValues(t *testing.T) {
	startEcho(t, `{"id":"alpha.say","title":"Say","args":{"properties":{"n":{"type":"integer"},"ok":{"type":"boolean"},"tags":{"type":"array","items":{"type":"string"}},"links":{"type":"array","items":{"type":"object","properties":{"task":{"type":"integer"}}}},"s":{"type":"string"}}}},{"id":"alpha.bare","title":"Bare"}`)
	var out echoed
	require.NoError(t, json.Unmarshal(run(t, "command", "run", "alpha.say", "n=3", "ok=true", "tags=a,b", `links=[{"task":1},{"task":2}]`, "s=x=y"), &out))
	assert.Equal(t, map[string]any{"n": 3.0, "ok": true, "tags": []any{"a", "b"}, "links": []any{map[string]any{"task": 1.0}, map[string]any{"task": 2.0}}, "s": "x=y"}, out.Args)
	var stdout, stderr bytes.Buffer
	for _, id := range []string{"alpha.say", "alpha.bare"} {
		root := cli.NewRoot(&stdout, &stderr)
		root.SetArgs([]string{"command", "run", id, "zz=1"})
		assert.ErrorContains(t, root.Execute(), `unknown arg "zz" for `+id)
	}
}

func TestResolveCommandAlias(t *testing.T) {
	startEcho(t, `{"id":"alpha.say","title":"Say","aliases":["graphs.say"],"args":{"properties":{"n":{"type":"integer"}}}}`)
	var out echoed
	require.NoError(t, json.Unmarshal(run(t, "command", "run", "graphs.say", "n=3"), &out))
	assert.Equal(t, echoed{Plugin: "alpha", Args: map[string]any{"n": 3.0}}, out)
}
