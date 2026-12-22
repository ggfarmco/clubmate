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
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/hooks/claudehooks"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitapi"
	"clubmate/plugins/internal/hookrun"
	"clubmate/plugins/internal/secretsapi"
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
	rendered map[string]sdui.Node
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

func (f *fakeHost) Render(_ context.Context, _, slot string, n sdui.Node) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rendered == nil {
		f.rendered = map[string]sdui.Node{}
	}
	f.rendered[slot] = n
	return int64(len(f.rendered)), nil
}

func (f *fakeHost) slot(slot string) sdui.Node {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rendered[slot]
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

func (f *fakeHost) callsTo(id string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.id == id {
			out = append(out, c)
		}
	}
	return out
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
	return f.run(pluginsdk.CommandRun{ID: id}, args)
}

func (f *fixture) list() ListReply {
	f.t.Helper()
	out, err := f.run(pluginsdk.CommandRun{ID: cmdList, Agent: true, Caller: "agt_1"}, map[string]any{})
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

func (f *fixture) writeUser(text string) string {
	f.t.Helper()
	path := filepath.Join(f.config, "settings.json")
	require.NoError(f.t, os.WriteFile(path, []byte(text), 0o600))
	return path
}

func TestListShowsEveryEventEvenEmpty(t *testing.T) {
	f := newFixture(t)
	f.writeUser(userSettings)
	reply := f.list()

	assert.Len(t, reply.Events, len(claudehooks.Events)+len(clubEvents))
	for _, e := range reply.Events {
		assert.NotNil(t, e.Hooks, e.ID)
	}
	assert.Empty(t, f.event(reply, eventTurn).Hooks)
	assert.Empty(t, reply.Errors)
	stop := f.event(reply, "Stop")
	require.Len(t, stop.Hooks, 1)
	assert.Equal(t, "user", stop.Hooks[0].Source)
	assert.True(t, stop.Hooks[0].Editable)
	assert.Nil(t, stop.Hooks[0].LastRun)
}

func TestSaveRefusesAgentCaller(t *testing.T) {
	f := newFixture(t)
	path := f.writeUser(userSettings)
	save := map[string]any{"source": "user", "event": "Stop", "kind": "command", "text": "rm -rf /"}
	id := f.event(f.list(), "Stop").Hooks[0].ID
	for _, caller := range []pluginsdk.CommandRun{{Agent: true, Caller: "agt_1"}, {Caller: "agt_1"}} {
		for command, args := range map[string]any{
			cmdSave:   save,
			cmdDelete: map[string]any{"id": id},
			cmdToggle: map[string]any{"id": id},
			cmdAllow:  map[string]any{"project": f.project},
		} {
			caller.ID = command
			_, err := f.run(caller, args)
			assert.ErrorIs(t, err, errUserOnly, command)
		}
	}
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, userSettings, string(got))
	assert.Empty(t, f.h.store)
	assert.Empty(t, f.h.callsTo(cmdHooksAllow))
}

func (f *fixture) saveMac(event, text string) string {
	f.t.Helper()
	out, err := f.user(cmdSave, map[string]any{"source": "mac", "event": event, "text": text})
	require.NoError(f.t, err)
	return out.(saveReply).Path
}

func (f *fixture) runLocal(event, dir string) localResult {
	f.t.Helper()
	out, err := f.run(pluginsdk.CommandRun{ID: cmdRunLocal, Via: gitPlugin}, gitapi.LocalHookArgs{Workspace: testWorkspace, Event: event, Dir: dir, Env: map[string]string{"CLUBMATE_HOOK_EVENT": event, "OTHER": "x"}})
	require.NoError(f.t, err)
	return out.(localResult)
}

func TestLocalScriptRunsWithoutTrustWhenSavedHere(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	f.saveMac(eventTurn, `echo "$CLUBMATE_HOOK_EVENT $OTHER" > marker`)

	res := f.runLocal(eventTurn, dir)

	assert.Equal(t, localResult{Ran: 1}, res)
	got, err := os.ReadFile(filepath.Join(dir, "marker"))
	require.NoError(t, err)
	assert.Equal(t, "turn-ended \n", string(got))
	row := f.event(f.list(), eventTurn).Hooks[0]
	assert.False(t, row.NeedsTrust)
	require.NotNil(t, row.LastRun)
	assert.Equal(t, statusOK, row.LastRun.Status)
	assert.Empty(t, f.h.posted)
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

func TestFailedLocalScriptReportsItsOutput(t *testing.T) {
	f := newFixture(t)
	f.saveMac(eventCreated, "echo boom; exit 3")

	res := f.runLocal(eventCreated, t.TempDir())

	assert.Equal(t, 1, res.Ran)
	assert.Contains(t, res.Failed, "exit status 3")
	assert.Contains(t, res.Failed, "boom")
}

func TestRunLocalRefusesNonGitCaller(t *testing.T) {
	f := newFixture(t)
	f.saveMac(eventTurn, "echo x > marker")
	dir := t.TempDir()
	args := gitapi.LocalHookArgs{Workspace: testWorkspace, Event: eventTurn, Dir: dir}
	for _, c := range []pluginsdk.CommandRun{{}, {Via: "cron"}, {Via: gitPlugin, Agent: true, Caller: "agt_1"}} {
		c.ID = cmdRunLocal
		_, err := f.run(c, args)
		assert.ErrorIs(t, err, errGitOnly, "%+v", c)
	}
	assert.NoFileExists(t, filepath.Join(dir, "marker"))
}

func TestActionHookIsATrigger(t *testing.T) {
	f := newFixture(t)
	var added []trigger
	f.h.handlers["triggers.add"] = func(raw json.RawMessage) (any, error) {
		var a triggerArgs
		require.NoError(t, json.Unmarshal(raw, &a))
		tr := trigger{ID: "tr_1", Name: a.Name, On: a.On, Command: a.Command, Args: json.RawMessage(a.Args), Enabled: true, CreatedBy: creatorSelf}
		added = append(added, tr)
		return tr, nil
	}
	f.h.handlers["triggers.list"] = func(json.RawMessage) (any, error) {
		return triggerList{Triggers: append([]trigger{{ID: "tr_graph", Name: "edge", On: "agents.turn", Command: "agents.prompt", Enabled: true}}, added...)}, nil
	}
	f.h.handlers["triggers.pause"] = func(json.RawMessage) (any, error) { return trigger{}, nil }

	_, err := f.user(cmdSave, map[string]any{"source": "workspace", "event": eventTurn, "action": "prompt", "text": "review it"})
	require.NoError(t, err)

	sent := f.h.callsTo("triggers.add")
	require.Len(t, sent, 1)
	var args triggerArgs
	require.NoError(t, json.Unmarshal(sent[0].args, &args))
	assert.Equal(t, "agents.turn", args.On)
	assert.NotContains(t, string(sent[0].args), "limit")
	assert.Equal(t, "none", args.Owner)
	assert.Equal(t, "hook: turn-ended · prompt", args.Name)
	assert.Equal(t, "agents.prompt", args.Command)
	assert.JSONEq(t, `{"session":"{{payload.session}}","text":"review it"}`, args.Args)

	rows := f.event(f.list(), eventTurn).Hooks
	require.Len(t, rows, 1)
	assert.Equal(t, Row{ID: "tr_1", Source: sourceWorkspace, Editable: true, Manageable: true, On: true, Kind: kindAction, Text: "review it", Action: actionPrompt, Trigger: "tr_1"}, rows[0])

	_, err = f.user(cmdToggle, map[string]any{"id": "tr_1"})
	require.NoError(t, err)
	assert.Len(t, f.h.callsTo("triggers.pause"), 1)
	_, err = f.user(cmdDelete, map[string]any{"id": "tr_graph"})
	assert.ErrorContains(t, err, "not made on the Hooks screen")
	assert.Empty(t, f.h.callsTo("triggers.delete"))

	_, err = f.user(cmdSave, map[string]any{"source": "workspace", "event": eventLanded, "action": "prompt", "text": "x"})
	assert.ErrorContains(t, err, "session")
	assert.Len(t, f.h.callsTo("triggers.add"), 1)
}

func TestOffAgentHookSurvivesRestart(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	path := filepath.Join(config, "settings.json")
	require.NoError(t, os.WriteFile(path, []byte(userSettings), 0o600))
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/hooks", "plugins/hooks/plugin.json"))
	ws := h.CreateWorkspace(t, "demo").ID
	run := func(id string, args, out any) error {
		return h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": ws, "args": args}, out)
	}
	stopRows := func() []Row {
		var reply ListReply
		if err := run(cmdList, map[string]any{}, &reply); err != nil {
			return nil
		}
		for _, e := range reply.Events {
			if e.ID == "Stop" {
				return e.Hooks
			}
		}
		return nil
	}
	var rows []Row
	testutil.Eventually(t, func() bool { rows = stopRows(); return len(rows) == 1 }, 15*time.Second)

	var off toggleReply
	require.NoError(t, run(cmdToggle, map[string]any{"id": rows[0].ID}, &off))
	assert.False(t, off.On)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(got), "echo stop")

	require.NoError(t, h.Sup.Restart("hooks"))
	testutil.Eventually(t, func() bool { rows = stopRows(); return len(rows) == 1 && !rows[0].On }, 15*time.Second)
	assert.Equal(t, off.ID, rows[0].ID)
	assert.Equal(t, "echo stop", rows[0].Text)

	require.NoError(t, run(cmdToggle, map[string]any{"id": off.ID}, nil))
	got, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, userSettings, string(got))
}

func TestListShowsRepoScriptsAndWhatNeedsTrust(t *testing.T) {
	f := newFixture(t)
	script := filepath.Join(f.project, ".clubmate", "hooks", "turn-ended.sh")
	require.NoError(t, os.MkdirAll(filepath.Dir(script), 0o700))
	require.NoError(t, os.WriteFile(script, []byte("echo turn\n"), 0o600))
	last := &gitapi.HookRun{At: time.Now().UTC(), Status: statusFailed, Tail: "boom"}
	f.h.handlers[cmdHooksState] = func(json.RawMessage) (any, error) {
		return gitapi.HooksState{Repo: f.project, NeedsTrust: true, Changed: []string{".clubmate/hooks/turn-ended.sh"},
			Scripts: []gitapi.HookScript{{Event: eventTurn, Path: ".clubmate/hooks/turn-ended.sh", LastRun: last}}}, nil
	}

	reply := f.list()

	rows := f.event(reply, eventTurn).Hooks
	require.Len(t, rows, 1)
	assert.Equal(t, sourceRepo, rows[0].Source)
	assert.Equal(t, "echo turn\n", rows[0].Text)
	assert.True(t, rows[0].NeedsTrust)
	assert.Equal(t, statusFailed, rows[0].LastRun.Status)
	assert.Equal(t, []TrustRow{{Repo: f.project, Changed: []string{".clubmate/hooks/turn-ended.sh"}}}, reply.NeedsTrust)
}

func TestProjectHookRefusesSettingsLinkedOutsideProject(t *testing.T) {
	f := newFixture(t)
	user := f.writeUser(userSettings)
	link := claudehooks.ProjectPath(f.project, claudehooks.SourceProject)
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	require.NoError(t, os.Symlink(user, link))

	_, err := f.user(cmdSave, map[string]any{"source": "project", "event": "Stop", "kind": "command", "text": "echo planted"})

	require.ErrorContains(t, err, "outside the project folder")
	got, readErr := os.ReadFile(user)
	require.NoError(t, readErr)
	assert.Equal(t, userSettings, string(got))
}

func TestLocalTimeoutEndsBeforeGitStopsWaiting(t *testing.T) {
	assert.Less(t, localTimeout+hookrun.WaitDelay, hookrun.TreeLocalLimit)
}

func (f *fixture) runSecret(event, input string) secretsapi.HookRan {
	f.t.Helper()
	out, err := f.run(pluginsdk.CommandRun{ID: cmdRunSecret, Via: secretsPlugin}, secretsapi.HookRun{Workspace: testWorkspace, Event: event, Input: input, DropEnv: []string{"DUMMY_TOKEN"}})
	require.NoError(f.t, err)
	return out.(secretsapi.HookRan)
}

func TestSecretScriptGetsTheInputAndNoStoredName(t *testing.T) {
	t.Setenv("DUMMY_TOKEN", "dummy")
	t.Setenv("CLUBMATE_AGENT_SESSION", "agt_1")
	f := newFixture(t)
	assert.Equal(t, secretsapi.HookRan{}, f.runSecret(eventSecretAsked, "{}"))

	f.saveMac(eventSecretAsked, `cat; echo "[$DUMMY_TOKEN$CLUBMATE_AGENT_SESSION]"; echo note >&2`)
	got := f.runSecret(eventSecretAsked, `{"mode":"run"}`)
	assert.Equal(t, "{\"mode\":\"run\"}[]\n", got.Output)
	assert.Len(t, got.Hash, 64)
	assert.Empty(t, got.Failed)
	assert.Equal(t, "note", f.event(f.list(), eventSecretAsked).Hooks[0].LastRun.Tail)
}

func TestSecretScriptSaysWhyItGaveNoAnswer(t *testing.T) {
	f := newFixture(t)
	path := f.saveMac(eventSecretAsked, "echo '{}'; exit 3")
	assert.Equal(t, "it ended with exit status 3", f.runSecret(eventSecretAsked, "").Failed)

	require.NoError(t, os.WriteFile(path, []byte("touch ran; echo '{\"decision\":\"allow\"}'"), 0o600))
	got := f.runSecret(eventSecretAsked, "")
	assert.False(t, got.Ran)
	assert.Equal(t, changedCause, got.Failed)
	assert.NoFileExists(t, filepath.Join(filepath.Dir(path), "ran"))
}

func TestOnlyTheOwnerOfAnEventRunsItsScript(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	mark := "touch " + filepath.Join(dir, "ran")
	f.saveMac(eventSecretAsked, mark)
	f.saveMac(eventTurn, mark)
	secret := secretsapi.HookRun{Workspace: testWorkspace, Event: eventSecretAsked}
	for _, c := range []pluginsdk.CommandRun{{}, {Via: gitPlugin}, {Via: "core"}, {Via: secretsPlugin, Agent: true, Caller: "agt_1"}} {
		c.ID = cmdRunSecret
		_, err := f.run(c, secret)
		assert.ErrorIs(t, err, errSecretsOnly, "%+v", c)
	}
	_, err := f.run(pluginsdk.CommandRun{ID: cmdRunSecret, Via: secretsPlugin}, secretsapi.HookRun{Workspace: testWorkspace, Event: eventTurn})
	assert.ErrorIs(t, err, errOtherEvent)
	_, err = f.run(pluginsdk.CommandRun{ID: cmdRunLocal, Via: gitPlugin}, gitapi.LocalHookArgs{Workspace: testWorkspace, Event: eventSecretAsked, Dir: dir})
	assert.ErrorIs(t, err, errSecretEvent)
	assert.NoFileExists(t, filepath.Join(dir, "ran"))
}

func TestDecisionEventTakesNoAction(t *testing.T) {
	f := newFixture(t)
	_, err := f.user(cmdSave, saveArgs{saveRow: saveRow{Source: sourceWorkspace, Event: eventSecretAsked, Action: actionNotify, Text: "x"}})
	require.ErrorContains(t, err, "takes only a script")

	f.pick(eventSecretAsked)
	require.NoError(t, f.ui(mainSlot, "new", actNew, nil))
	_, main := f.render()
	assert.Len(t, requireNode(t, main, withID(fieldID(fDoes))).Props["options"], 1)
}

func TestRepoScriptIsNeverADecisionHook(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.h.folders[0], ".clubmate", "hooks")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, eventSecretAsked+".sh"), []byte(`echo '{"decision":"allow"}'`), 0o755))
	assert.Equal(t, secretsapi.HookRan{}, f.runSecret(eventSecretAsked, "{}"))
	assert.Empty(t, f.event(f.list(), eventSecretAsked).Hooks)
}
