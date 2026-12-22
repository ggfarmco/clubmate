package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const testWS = "ws_0123456789abcdef"

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "memory-git")
	if err != nil {
		panic(err)
	}
	config := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(config, []byte("[maintenance]\n\tauto = false\n[user]\n\tname = t\n\temail = t@example.com\n"), 0o600); err != nil {
		panic(err)
	}
	os.Setenv("GIT_CONFIG_GLOBAL", config)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type published struct {
	topic   string
	payload json.RawMessage
}

type fakeSession struct {
	workspace string
	worktree  string
}

type fakeHost struct {
	mu         sync.Mutex
	sessions   map[string]fakeSession
	storage    map[string]json.RawMessage
	events     []published
	calls      []string
	workspaces []pluginsdk.Workspace
	listErr    error
	handle     func(id, ws string, args any) (any, error)
	mask       func(text string) (string, error)
}

func newFakeHost() *fakeHost {
	return &fakeHost{sessions: map[string]fakeSession{}, storage: map[string]json.RawMessage{}, workspaces: []pluginsdk.Workspace{{ID: testWS, Name: "Demo"}}}
}

func (f *fakeHost) RunCommand(_ context.Context, id, ws string, args any, out any) error {
	f.mu.Lock()
	f.calls = append(f.calls, id)
	handle := f.handle
	if id == cmdid.SecretsMaskText {
		handle = maskHandle(f.mask)
	}
	var result any
	if id == cmdid.AgentsSessions {
		session := args.(map[string]string)["session"]
		var rows []map[string]string
		if s, ok := f.sessions[session]; ok && s.workspace == ws {
			rows = append(rows, map[string]string{"id": session, "worktree": s.worktree})
		}
		result = rows
	}
	f.mu.Unlock()
	if id != cmdid.AgentsSessions {
		if handle == nil {
			return fmt.Errorf("unexpected command %s", id)
		}
		var err error
		if result, err = handle(id, ws, args); err != nil {
			return err
		}
	}
	if out == nil {
		return nil
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func maskHandle(mask func(string) (string, error)) func(string, string, any) (any, error) {
	return func(_, _ string, args any) (any, error) {
		if mask == nil {
			return nil, &jsonrpc2.Error{Code: -32004}
		}
		text, err := mask(args.(secretsapi.MaskText).Text)
		return secretsapi.MaskText{Text: text}, err
	}
}

func (f *fakeHost) Call(ctx context.Context, method string, params, result any) error {
	return f.RunCommand(ctx, method, "", params, result)
}

func (f *fakeHost) StorageGet(_ context.Context, key string, out any) (bool, error) {
	f.mu.Lock()
	raw, ok := f.storage[key]
	f.mu.Unlock()
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (f *fakeHost) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.storage[key] = raw
	f.mu.Unlock()
	return nil
}

func (f *fakeHost) Subscribe(context.Context, string, int64) (string, error) { return "sub", nil }

func (f *fakeHost) Publish(_ context.Context, topic string, payload any) (pluginsdk.Event, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return pluginsdk.Event{}, err
	}
	f.mu.Lock()
	f.events = append(f.events, published{topic: topic, payload: raw})
	f.mu.Unlock()
	return pluginsdk.Event{Topic: topic, Payload: raw}, nil
}

func (f *fakeHost) ListWorkspaces(context.Context) ([]pluginsdk.Workspace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.workspaces), f.listErr
}

func (f *fakeHost) setHandle(handle func(id, ws string, args any) (any, error)) {
	f.mu.Lock()
	f.handle = handle
	f.mu.Unlock()
}

func (f *fakeHost) setWorktree(session, wt string) {
	f.setSession(testWS, session, wt)
}

func (f *fakeHost) setSession(ws, session, wt string) {
	f.mu.Lock()
	f.sessions[session] = fakeSession{workspace: ws, worktree: wt}
	f.mu.Unlock()
}

func (f *fakeHost) setWorkspaces(err error, list ...pluginsdk.Workspace) {
	f.mu.Lock()
	f.workspaces, f.listErr = list, err
	f.mu.Unlock()
}

func (f *fakeHost) commandCalls(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == id {
			n++
		}
	}
	return n
}

type testApp struct {
	*app
	h    *fakeHost
	path string
	t    *testing.T
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	return startTestApp(t, newFakeHost(), filepath.Join(t.TempDir(), "memory.db"))
}

func startTestApp(t *testing.T, h *fakeHost, path string) *testApp {
	t.Helper()
	a := newApp()
	a.claudeDir = filepath.Join(filepath.Dir(path), "claude")
	a.repoOf = func(_ context.Context, wt string) (string, error) { return wt, nil }
	st, err := OpenStore(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() {
		a.stop()
		st.Close()
	})
	require.NoError(t, a.start(t.Context(), h, st))
	return &testApp{app: a, h: h, path: path, t: t}
}

func (ta *testApp) restart() *testApp {
	ta.t.Helper()
	ta.stop()
	require.NoError(ta.t, ta.store.Close())
	return startTestApp(ta.t, ta.h, ta.path)
}

func (ta *testApp) run(id, caller string, args any, out any) error {
	return ta.runCmd(pluginsdk.CommandRun{ID: id, WorkspaceID: testWS, Agent: caller != "", Caller: caller}, args, out)
}

func (ta *testApp) runVia(id, via string, args any, out any) error {
	return ta.runCmd(pluginsdk.CommandRun{ID: id, Via: via}, args, out)
}

func (ta *testApp) runCmd(cmd pluginsdk.CommandRun, args any, out any) error {
	raw, err := json.Marshal(args)
	require.NoError(ta.t, err)
	cmd.Args = raw
	ctx, cancel := context.WithTimeout(ta.t.Context(), testutil.Timeout(10*time.Second))
	defer cancel()
	res, err := ta.command(ctx, nil, cmd)
	if err != nil || out == nil {
		return err
	}
	b, err := json.Marshal(res)
	require.NoError(ta.t, err)
	return json.Unmarshal(b, out)
}

func (ta *testApp) write(caller string, args map[string]any) writeOut {
	ta.t.Helper()
	var out writeOut
	require.NoError(ta.t, ta.run(cmdid.MemoryWrite, caller, args, &out))
	return out
}

func writeArgsFor(key, scope, title string) map[string]any {
	return map[string]any{"key": key, "scope": scope, "type": "project", "title": title, "description": title, "body": "body of " + key}
}

func (ta *testApp) search(caller, query string) []hitOut {
	ta.t.Helper()
	var out searchOut
	require.NoError(ta.t, ta.run(cmdid.MemorySearch, caller, map[string]any{"query": query}, &out))
	return out.Hits
}

func keys(hits []hitOut) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.Key)
	}
	return out
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := testutil.Spawn("git", append([]string{"-C", dir}, args...)...)
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git(t, dir, "init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600))
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func (ta *testApp) memFile(repo, name, content string) string {
	ta.t.Helper()
	dir := ta.memoryDir(repo)
	require.NoError(ta.t, os.MkdirAll(dir, 0o700))
	path := filepath.Join(dir, name)
	require.NoError(ta.t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func (ta *testApp) workspaceWith(repos ...string) {
	ta.h.setWorkspaces(nil, workspaceOf(testWS, "Demo", repos...))
}

func workspaceOf(id, name string, repos ...string) pluginsdk.Workspace {
	ws := pluginsdk.Workspace{ID: id, Name: name}
	for _, r := range repos {
		ws.Folders = append(ws.Folders, pluginsdk.Folder{Path: r})
	}
	return ws
}

func (ta *testApp) importNow() importOut {
	ta.t.Helper()
	var out importOut
	require.NoError(ta.t, ta.run(cmdid.MemoryImport, "", map[string]any{"in": testWS}, &out))
	return out
}

func memDoc(name, typ, desc, body string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\nmetadata:\n  type: " + typ + "\n---\n\n" + body + "\n"
}
