package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/secretsapi"
)

const testWorkspace = "ws_1"

type published struct {
	Topic   string
	Payload json.RawMessage
}

type fakeHost struct {
	mu       sync.Mutex
	storage  map[string]json.RawMessage
	events   []published
	trees    map[string]json.RawMessage
	commands map[string]func(workspace string, args json.RawMessage) (any, error)
	setErr   func(key string) error
	spaces   []pluginsdk.Workspace
	hosted   []string
	notes    []map[string]any
	noProcs  bool
	approve  func(params map[string]any) error
}

func newFakeHost() *fakeHost {
	none := func(string, json.RawMessage) (any, error) { return []any{}, nil }
	return &fakeHost{
		storage:  map[string]json.RawMessage{},
		trees:    map[string]json.RawMessage{},
		commands: map[string]func(string, json.RawMessage) (any, error){"agents.sessions": none, "terminals.instances": none, "hooks.run-secret": func(string, json.RawMessage) (any, error) { return secretsapi.HookRan{}, nil }},
		spaces:   []pluginsdk.Workspace{{ID: testWorkspace, Name: "clubmate"}, {ID: "ws_2", Name: "other"}},
	}
}

func (f *fakeHost) StorageGet(_ context.Context, key string, out any) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, ok := f.storage[key]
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
	defer f.mu.Unlock()
	if f.setErr != nil {
		if err := f.setErr(key); err != nil {
			return err
		}
	}
	f.storage[key] = raw
	return nil
}

func (f *fakeHost) StorageDelete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.storage, key)
	return nil
}

func (f *fakeHost) StorageList(_ context.Context, prefix string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, key := range slices.Sorted(maps.Keys(f.storage)) {
		if strings.HasPrefix(key, prefix) {
			out = append(out, key)
		}
	}
	return out, nil
}

func (f *fakeHost) Publish(_ context.Context, topic string, payload any) (pluginsdk.Event, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return pluginsdk.Event{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, published{Topic: topic, Payload: raw})
	return pluginsdk.Event{Seq: int64(len(f.events))}, nil
}

func (f *fakeHost) Call(_ context.Context, method string, params, _ any) error {
	if method == approveMethod && f.approve != nil {
		return f.approve(params.(map[string]any))
	}
	if method != "notify.post" {
		return fmt.Errorf("unexpected call %s", method)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	var note map[string]any
	if err := json.Unmarshal(raw, &note); err != nil {
		return err
	}
	f.notes = append(f.notes, note)
	return nil
}

func (f *fakeHost) noted() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.notes)
}

func (f *fakeHost) Subscribe(context.Context, string, int64) (string, error) { return "sub", nil }

func (f *fakeHost) Render(ctx context.Context, workspace, slot string, n sdui.Node) (int64, error) {
	raw, err := json.Marshal(n)
	if err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	f.trees[workspace+"/"+slot] = raw
	return 1, nil
}

func (f *fakeHost) RunCommand(ctx context.Context, id, workspace string, args any, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	f.mu.Lock()
	fn, ok := f.commands[id]
	f.mu.Unlock()
	if !ok {
		return fmt.Errorf("unexpected command %s", id)
	}
	reply, err := fn(workspace, raw)
	if err != nil || out == nil {
		return err
	}
	if raw, err = json.Marshal(reply); err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (f *fakeHost) ListWorkspaces(context.Context) ([]pluginsdk.Workspace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.spaces), nil
}

func (f *fakeHost) RegisterAgentProcess(_ context.Context, _ string, pid int, _ string) (pluginsdk.ProcessRoot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noProcs {
		return pluginsdk.ProcessRoot{}, assert.AnError
	}
	return pluginsdk.ProcessRoot{PID: pid}, nil
}

func (f *fakeHost) SetAgentProcessSessions(_ context.Context, _ int, sessions []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hosted = append(f.hosted, sessions...)
	return nil
}

func (f *fakeHost) topics(topic string) []json.RawMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []json.RawMessage
	for _, e := range f.events {
		if e.Topic == topic {
			out = append(out, e.Payload)
		}
	}
	return out
}

func (f *fakeHost) on(id string, fn func(string, json.RawMessage) (any, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commands[id] = fn
}

func (f *fakeHost) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.DeleteFunc(slices.Sorted(maps.Keys(f.storage)), func(k string) bool { return k == callerKey || k == proxyPort })
}

func (f *fakeHost) stored() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(f.storage)
	return string(raw)
}

type memValues struct {
	mu       sync.Mutex
	items    map[string][]byte
	onSave   func(name string, v []byte) error
	onLoad   func()
	failLoad string
	hold     func(name string)
}

func newMemValues() *memValues { return &memValues{items: map[string][]byte{}} }

func (m *memValues) load(_ context.Context, name string) ([]byte, error) {
	if m.hold != nil {
		m.hold(name)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onLoad != nil {
		m.onLoad()
	}
	v, ok := m.items[name]
	if !ok || m.failLoad != "" && strings.HasPrefix(name, m.failLoad+"@") {
		return nil, errNoValue
	}
	return slices.Clone(v), nil
}

func (m *memValues) save(_ context.Context, name string, v []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onSave != nil {
		if err := m.onSave(name, v); err != nil {
			return err
		}
	}
	m.items[name] = slices.Clone(v)
	return nil
}

func (m *memValues) remove(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, name)
	return nil
}

func (m *memValues) names() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Sorted(maps.Keys(m.items))
}

type testEnv struct {
	t      *testing.T
	h      *fakeHost
	values valueStore
	dir    string
	p      *plugin
	setup  func(*plugin)
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	return newEnvWith(t, newMemValues())
}

func newEnvWith(t *testing.T, values valueStore) *testEnv {
	t.Helper()
	e := &testEnv{t: t, h: newFakeHost(), values: values, dir: t.TempDir()}
	e.start()
	return e
}

func (e *testEnv) start() {
	e.t.Helper()
	p := newPlugin(e.values, e.dir)
	if e.setup != nil {
		e.setup(p)
	}
	require.NoError(e.t, p.start(e.t.Context(), e.h))
	e.t.Cleanup(p.stop)
	e.p = p
}

func (e *testEnv) restart() {
	e.t.Helper()
	e.p.stop()
	e.start()
}

func (e *testEnv) run(cmd pluginsdk.CommandRun, args, out any) error {
	e.t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(e.t, err)
	cmd.Args = raw
	if cmd.WorkspaceID == "" {
		cmd.WorkspaceID = testWorkspace
	}
	reply, err := e.p.command(e.t.Context(), cmd)
	if err != nil || out == nil {
		return err
	}
	raw, err = json.Marshal(reply)
	require.NoError(e.t, err)
	require.NoError(e.t, json.Unmarshal(raw, out))
	return nil
}

func (e *testEnv) user(id string, args, out any) error {
	e.t.Helper()
	return e.run(pluginsdk.CommandRun{ID: id}, args, out)
}

func (e *testEnv) agent(id, session string, args, out any) error {
	e.t.Helper()
	return e.run(pluginsdk.CommandRun{ID: id, Agent: true, Caller: session}, args, out)
}

func (e *testEnv) set(name, value string, more ...map[string]any) {
	e.t.Helper()
	require.NoError(e.t, e.user("secrets.set", setArgs(name, value, more...), nil))
}

func setArgs(name, value string, more ...map[string]any) map[string]any {
	args := map[string]any{"name": name, "kind": "env", "value": value, "allWorkspaces": true}
	for _, m := range more {
		maps.Copy(args, m)
	}
	return args
}

func (e *testEnv) value(name string) string {
	e.t.Helper()
	s, ok, err := e.p.secret(e.t.Context(), name)
	require.NoError(e.t, err)
	require.True(e.t, ok, name)
	v, err := e.p.loadValue(e.t.Context(), s)
	require.NoError(e.t, err)
	return string(v)
}
