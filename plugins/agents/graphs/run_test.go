package graphs

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

type memStore struct{}

func (memStore) Save(context.Context, *Run) error { return nil }

func (memStore) Remove(context.Context, *Run) error { return nil }

func (memStore) Removed(context.Context, string, string) (string, bool, error) { return "", false, nil }

type fakeCore struct {
	mu        sync.Mutex
	calls     []automation.CommandRequest
	next      int
	worktrees string
	errs      map[string]error
	block     map[string]bool
	on        map[string]func()
}

func (f *fakeCore) run(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	block, err := f.block[req.ID], f.errs[req.ID]
	if !block && err == nil && req.ID != "git.worktrees" {
		f.next++
	}
	next, on := f.next, f.on[req.ID]
	f.mu.Unlock()
	if on != nil {
		on()
	}
	if block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	switch req.ID {
	case "agents.new":
		return json.RawMessage(fmt.Sprintf(`{"session":"agt_%d"}`, next)), nil
	case "triggers.add":
		return json.RawMessage(fmt.Sprintf(`{"id":"tr_%d"}`, next)), nil
	case "git.worktrees":
		return json.RawMessage(cmp.Or(f.worktrees, `[]`)), nil
	case "agents.transcript":
		return json.RawMessage(`{"entries":[{"kind":"message","text":"edited x.go"}]}`), nil
	}
	return json.RawMessage(`{}`), nil
}

func (f *fakeCore) snapshot() []automation.CommandRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func testApp(t *testing.T, core *fakeCore) *app {
	t.Helper()
	a := newApp()
	a.store = memStore{}
	a.now = func() time.Time { return time.Date(2026, 10, 31, 3, 0, 0, 0, time.UTC) }
	a.runCommand = core.run
	a.callStep = core.run
	a.needs = func(ctx context.Context, workspace string, needs []runNeed) {
		args, err := json.Marshal(runNeedsArgs{Runs: needs})
		require.NoError(t, err)
		_, _ = core.run(ctx, automation.CommandRequest{ID: "fake.needs", WorkspaceID: workspace, Args: args})
	}
	a.summarize = func(context.Context, string, string, string) (string, error) { return "", harness.ErrAbsent }
	kv := map[string]json.RawMessage{}
	a.kvGet = func(_ context.Context, key string, out any) (bool, error) {
		raw, ok := kv[key]
		if !ok {
			return false, nil
		}
		return true, json.Unmarshal(raw, out)
	}
	a.kvSet = func(_ context.Context, key string, v any) error {
		raw, err := json.Marshal(v)
		kv[key] = raw
		return err
	}
	a.home = t.TempDir()
	a.managedPath = filepath.Join(a.home, "managed.json")
	a.render = func(context.Context, string) error { return nil }
	a.background = func(f func()) { f() }
	a.procStart = func(int) (time.Time, error) { return time.Time{}, os.ErrNotExist }
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: "testdata"}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: "testdata"}}}, nil
	}
	close(a.ready)
	return a
}

func runNamed(t *testing.T, a *app, graph string) *Run {
	t.Helper()
	return runWith(t, a, graph, "add a flag")
}

func trustGraph(t *testing.T, a *app, graph string) error {
	t.Helper()
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{By: testutil.Owner, ID: "agents.graph-trust", WorkspaceID: "ws1", Args: json.RawMessage(`{"graph":"` + graph + `"}`)})
	return err
}

func runWith(t *testing.T, a *app, graph, input string) *Run {
	t.Helper()
	require.NoError(t, trustGraph(t, a, graph))
	args, err := json.Marshal(runArgs{Graph: graph, Input: input})
	require.NoError(t, err)
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{By: testutil.Owner,
		ID:          "agents.graph-run",
		WorkspaceID: "ws1",
		Args:        args,
		Agent:       true,
		Caller:      "agt_boss",
	})
	require.NoError(t, err)
	r, ok := out.(*Run)
	require.True(t, ok)
	return r
}
