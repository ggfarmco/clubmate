package main_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/cli"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

type connectRequest struct {
	ID    string        `json:"id"`
	From  string        `json:"from"`
	Repos []connectRepo `json:"repos"`
}

type connectRepo struct {
	Path    string `json:"path"`
	URL     string `json:"url"`
	Name    string `json:"name"`
	Reason  string `json:"reason"`
	LandsBy string `json:"landsBy"`
	Source  string `json:"source"`
	State   string `json:"state"`
	Facts   *struct {
		Branch string `json:"branch"`
		Clean  bool   `json:"clean"`
	} `json:"facts"`
}

type connectResult struct {
	Request  string `json:"request"`
	Status   string `json:"status"`
	Next     string `json:"next"`
	RaisedOn string `json:"raisedOn"`
	Repos    []struct {
		Path  string `json:"path"`
		URL   string `json:"url"`
		State string `json:"state"`
	} `json:"repos"`
}

type connectAnswer map[string]any

func startGit(t *testing.T, script map[string]any) *fixture {
	t.Helper()
	return start(t, script, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
}

func (f *fixture) runFrom(t *testing.T, workspace, caller, command string, args, out any) error {
	t.Helper()
	return f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": workspace, "args": args, "caller": caller}, out)
}

func (f *fixture) connect(t *testing.T, workspace, caller string, repos ...map[string]any) connectResult {
	t.Helper()
	var out connectResult
	require.NoError(t, f.runFrom(t, workspace, caller, "agents.connect-repo", map[string]any{"repos": repos}, &out))
	return out
}

func (f *fixture) folders(t *testing.T, workspace string) []contract.Folder {
	t.Helper()
	p, err := f.h.Svc.GetWorkspace(t.Context(), workspace)
	require.NoError(t, err)
	return p.Folders
}

func (f *fixture) folderPaths(t *testing.T, workspace string) []string {
	t.Helper()
	var out []string
	for _, folder := range f.folders(t, workspace) {
		out = append(out, folder.Path)
	}
	return out
}

func (f *fixture) agentsPID(t *testing.T) int {
	t.Helper()
	for _, st := range f.h.Sup.Statuses() {
		if st.ID == "agents" {
			return st.PID
		}
	}
	return 0
}

func cm(t *testing.T, args ...string) error {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := cli.NewRoot(&stdout, &stderr)
	root.SetArgs(args)
	return root.Execute()
}

func cmRun(t *testing.T, command string, args any) error {
	t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(t, err)
	return cm(t, "command", "run", command, "--args", string(raw))
}

func (f *fixture) cmEnv(t *testing.T, workspace string) {
	t.Helper()
	t.Setenv("CLUBMATE_STATE_DIR", f.h.Dirs.State)
	t.Setenv("CLUBMATE_RUNTIME_DIR", f.h.Dirs.Runtime)
	t.Setenv("CLUBMATE_WORKSPACE_ID", workspace)
}

func TestCmInAnAgentSessionIsNotTheUser(t *testing.T) {
	f := startGit(t, map[string]any{})
	first, second, third := newRepo(t), newRepo(t), newRepo(t)
	workspace := f.workspace(t, first)
	session := f.doneSession(t, workspace)
	closing := f.doneSession(t, workspace)
	answer := func(repo string) map[string]any {
		res := f.connect(t, workspace, session, map[string]any{"path": repo})
		return map[string]any{"request": res.Request, "answers": []connectAnswer{{"path": repo, "action": "connect"}}}
	}
	toSecond, toThird := answer(second), answer(third)
	f.cmEnv(t, workspace)
	t.Setenv("CLUBMATE_AGENT_SESSION", session)

	require.ErrorContains(t, cmRun(t, "agents.connect-answer", toSecond), "only the user")
	assert.Equal(t, []string{first}, f.folderPaths(t, workspace))

	require.NoError(t, cmRun(t, "agents.close", map[string]any{"session": closing}))
	assert.Equal(t, "closed", f.session(t, workspace, closing).Status)

	t.Setenv("CLUBMATE_AGENT_SESSION", "agt_of_another_core")
	require.NoError(t, cmRun(t, "agents.connect-answer", toSecond))
	assert.Equal(t, []string{first, second}, f.folderPaths(t, workspace))

	t.Setenv("CLUBMATE_AGENT_SESSION", "")
	require.NoError(t, cmRun(t, "agents.connect-answer", toThird))
	assert.Equal(t, []string{first, second, third}, f.folderPaths(t, workspace))
}
