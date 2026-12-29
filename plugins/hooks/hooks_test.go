package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitapi"
)

const (
	testWorkspace = "ws1"
	userSettings  = `{
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "echo stop"}]}
    ]
  }
}
`
)

type call struct {
	id   string
	args json.RawMessage
}

type fakeHost struct {
	mu       sync.Mutex
	store    map[string]json.RawMessage
	folders  []string
	handlers map[string]func(args json.RawMessage) (any, error)
	calls    []call
	posted   []contract.Notification
	approve  error
}

func newFakeHost(folders ...string) *fakeHost {
	return &fakeHost{store: map[string]json.RawMessage{}, folders: folders, handlers: map[string]func(json.RawMessage) (any, error){}}
}

func (f *fakeHost) StorageGet(_ context.Context, key string, out any) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, ok := f.store[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (f *fakeHost) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.store[key] = raw
	return err
}

func (f *fakeHost) StorageDelete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.store, key)
	return nil
}

func (f *fakeHost) StorageList(_ context.Context, prefix string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keys []string
	for k := range f.store {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

func (f *fakeHost) RunCommandFor(ctx context.Context, _, id, workspaceID string, args any, out any) error {
	return f.RunCommand(ctx, id, workspaceID, args, out)
}

func (f *fakeHost) RunCommand(_ context.Context, id, _ string, args any, out any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.calls = append(f.calls, call{id, raw})
	h := f.handlers[id]
	f.mu.Unlock()
	if h == nil {
		return errors.New("unknown command")
	}
	res, err := h(raw)
	if err != nil || out == nil {
		return err
	}
	data, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (f *fakeHost) GetWorkspace(context.Context, string) (pluginsdk.Workspace, error) {
	ws := pluginsdk.Workspace{ID: testWorkspace}
	for _, p := range f.folders {
		ws.Folders = append(ws.Folders, contract.Folder{Path: p})
	}
	return ws, nil
}

func (f *fakeHost) Invalidate(context.Context, string, string, sdui.Params) error { return nil }

func (f *fakeHost) ShowPlace(context.Context, string, string, sdui.Params) error { return nil }

func (f *fakeHost) ClientScreens(context.Context, string) ([]contract.ClientScreen, error) {
	return nil, nil
}

func (f *fakeHost) Approve(context.Context, string, string, string, map[string]string, string) error {
	return f.approve
}

func (f *fakeHost) Call(_ context.Context, method string, params, _ any) error {
	if method != "notify.post" {
		return errors.New("unknown method")
	}
	raw, _ := json.Marshal(params)
	var req contract.Notification
	_ = json.Unmarshal(raw, &req)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posted = append(f.posted, req)
	return nil
}

type fixture struct {
	t       *testing.T
	a       *app
	h       *fakeHost
	config  string
	project string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	config, project := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	h := newFakeHost(project)
	h.handlers[cmdBuiltin] = func(json.RawMessage) (any, error) { return []agentsapi.BuiltinHook{}, nil }
	h.handlers[cmdHooksState] = func(json.RawMessage) (any, error) {
		return gitapi.HooksState{Repo: project, Changed: []string{}, Scripts: []gitapi.HookScript{}}, nil
	}
	h.handlers["triggers.list"] = func(json.RawMessage) (any, error) { return triggerList{Triggers: []trigger{}}, nil }
	a := &app{h: h, stateDir: t.TempDir(), managed: ""}
	return &fixture{t: t, a: a, h: h, config: config, project: project}
}

func (f *fixture) run(cmd pluginsdk.CommandRun, args any) (any, error) {
	f.t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(f.t, err)
	cmd.Args, cmd.WorkspaceID = raw, testWorkspace
	return f.a.command(f.t.Context(), nil, cmd)
}

func (f *fixture) user(id string, args any) (any, error) {
	return f.run(pluginsdk.CommandRun{By: testutil.Owner, ID: id}, args)
}

func (f *fixture) list() ListReply {
	f.t.Helper()
	out, err := f.run(pluginsdk.CommandRun{By: testutil.Owner, ID: cmdList, Agent: true, Caller: "agt_1"}, map[string]any{})
	require.NoError(f.t, err)
	reply, ok := out.(ListReply)
	require.True(f.t, ok)
	return reply
}

func (f *fixture) event(reply ListReply, id string) EventRow {
	f.t.Helper()
	for _, e := range reply.Events {
		if e.ID == id {
			return e
		}
	}
	f.t.Fatalf("event %s is not listed", id)
	return EventRow{}
}

func (f *fixture) saveMac(event, text string) string {
	f.t.Helper()
	out, err := f.user(cmdSave, map[string]any{"source": "mac", "event": event, "text": text})
	require.NoError(f.t, err)
	return out.(saveReply).Path
}

func (f *fixture) runLocal(event, dir string) localResult {
	f.t.Helper()
	out, err := f.run(pluginsdk.CommandRun{By: testutil.Owner, ID: cmdRunLocal, Via: gitPlugin}, gitapi.LocalHookArgs{Workspace: testWorkspace, Event: event, Dir: dir, Env: map[string]string{"CLUBMATE_HOOK_EVENT": event, "OTHER": "x"}})
	require.NoError(f.t, err)
	return out.(localResult)
}

func TestLocalScriptChangedOnDiskNeedsTrust(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	path := f.saveMac(eventTurn, "echo saved > marker")
	require.NoError(t, os.WriteFile(path, []byte("echo edited > marker"), 0o600))

	assert.Equal(t, localResult{}, f.runLocal(eventTurn, dir))
	assert.Equal(t, localResult{}, f.runLocal(eventTurn, dir))

	assert.NoFileExists(t, filepath.Join(dir, "marker"))
	reply := f.list()
	row := f.event(reply, eventTurn).Hooks[0]
	assert.True(t, row.NeedsTrust)
	assert.Equal(t, statusSkipped, row.LastRun.Status)
	assert.Equal(t, []TrustRow{{Changed: []string{eventTurn}, Mac: true}}, reply.NeedsTrust)
	assert.Len(t, f.h.posted, 1)
	assert.True(t, f.h.posted[0].Quiet)

	allowed, err := f.user(cmdAllow, map[string]any{"event": eventTurn})
	require.NoError(t, err)
	assert.Equal(t, allowReply{Allowed: true}, allowed)
	assert.Equal(t, localResult{Ran: 1}, f.runLocal(eventTurn, dir))
	got, err := os.ReadFile(filepath.Join(dir, "marker"))
	require.NoError(t, err)
	assert.Equal(t, "edited\n", string(got))
}

// The id of a settings hook is its place in the file. Gone and not stale: after a stale answer the client would save the text over the hook that has the place now.
func TestSaveOfARemovedHookNeverWritesOverTheNextOne(t *testing.T) {
	for _, remove := range []string{cmdDelete, cmdToggle} {
		f := newFixture(t)
		file := filepath.Join(f.config, "settings.json")
		require.NoError(t, os.WriteFile(file, []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo first"},{"type":"command","command":"echo second"}]}]}}`), 0o600))
		first := f.event(f.list(), "Stop").Hooks[0]
		press, err := json.Marshal(map[string]any{paramProject: f.project, paramHook: first.ID, valueSeen: seenOf(first), fEvent: "Stop", fDoes: "command", fSaveTo: "user", fText: "echo typed"})
		require.NoError(t, err)
		_, err = f.user(remove, map[string]any{"project": f.project, "id": first.ID})
		require.NoError(t, err)

		owner := contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp, Local: true}
		for range 2 {
			_, err = f.a.pressSave(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWorkspace, Route: routeEdit, Action: actSave, Value: press, By: owner})
			assert.Equal(t, contract.ReasonGone, pluginsdk.ReasonOf(err), err)
		}

		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		assert.Contains(t, string(raw), "echo second")
		assert.NotContains(t, string(raw), "echo typed")
	}
}
