package mcp_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/mcp"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
)

type reply struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result struct {
		ProtocolVersion string `json:"protocolVersion"`
		Instructions    string `json:"instructions"`
		Tools           []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			InputSchema struct {
				Properties map[string]any `json:"properties"`
			} `json:"inputSchema"`
			Annotations struct {
				ReadOnlyHint    bool `json:"readOnlyHint"`
				DestructiveHint bool `json:"destructiveHint"`
			} `json:"annotations"`
		} `json:"tools"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code int `json:"code"`
	} `json:"error"`
}

type peer struct {
	in  *io.PipeWriter
	out *bufio.Reader
}

func manifest(id, commands string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[%s]}}`, id, id, commands)
}

func startCore(t *testing.T) (func(ctx context.Context) (mcp.Core, error), string) {
	t.Helper()
	_, dial, workspace := startHarness(t)
	return dial, workspace
}

func startHarness(t *testing.T) (*testutil.PluginHarness, func(ctx context.Context) (mcp.Core, error), string) {
	t.Helper()
	return startPlugins(t,
		manifest("alpha", `{"id":"alpha.say","title":"Open","description":"Opens a file.","details":"Only in the Code section.","agent":true,"provides":["editor.open"],"aliases":["graphs.open"],"args":{"properties":{"path":{"type":"string"},"origin":{"type":"string","agentHidden":true}}}},{"id":"alpha.secret","title":"Secret","hidden":true},{"id":"alpha.ws","title":"Ws","agent":true,"args":{"properties":{"workspace":{"type":"string"}}}}`),
		manifest("terminals", `{"id":"terminals.close","title":"Close Terminal","agent":true,"destructive":true,"args":{"properties":{"sessionId":{"type":"string"}}}}`),
	)
}

func startPlugins(t *testing.T, manifests ...string) (*testutil.PluginHarness, func(ctx context.Context) (mcp.Core, error), string) {
	t.Helper()
	t.Setenv("CLUBMATE_WORKSPACE_ID", "")
	h := testutil.NewHarness(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	h.Start(t, testutil.EchoPluginDirAs(t, manifests...))
	testutil.Eventually(t, func() bool {
		running := 0
		for _, st := range h.Sup.Statuses() {
			if st.State == "running" {
				running++
			}
		}
		return running == len(manifests)
	}, 5*time.Second)
	h.Client(t)
	return h, func(ctx context.Context) (mcp.Core, error) { return rpc.Dial(ctx, h.Dirs.CoreSocket()) }, p.ID
}

func noCore(context.Context) (mcp.Core, error) {
	return nil, mcp.ErrNoCore
}

func start(t *testing.T, dial func(ctx context.Context) (mcp.Core, error), workspace string) *peer {
	t.Helper()
	return startServer(t, &mcp.Server{Dial: dial, Version: "test", Workspace: workspace, Log: io.Discard})
}

func startServer(t *testing.T, srv *mcp.Server) *peer {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ctx, inR, outW)
		outW.Close()
	}()
	t.Cleanup(func() {
		inW.Close()
		cancel()
		<-done
	})
	return &peer{in: inW, out: bufio.NewReader(outR)}
}

func (p *peer) send(t *testing.T, id any, method string, params any) {
	t.Helper()
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		msg["id"] = id
	}
	if params != nil {
		msg["params"] = params
	}
	raw, err := json.Marshal(msg)
	require.NoError(t, err)
	_, err = p.in.Write(append(raw, '\n'))
	require.NoError(t, err)
}

func (p *peer) recv(t *testing.T) reply {
	t.Helper()
	lines := make(chan []byte, 1)
	go func() {
		line, _ := p.out.ReadBytes('\n')
		lines <- line
	}()
	select {
	case line := <-lines:
		var r reply
		require.NoError(t, json.Unmarshal(line, &r), string(line))
		return r
	case <-time.After(testutil.Timeout(10 * time.Second)):
		t.Fatal("no reply")
		return reply{}
	}
}

func (p *peer) call(t *testing.T, id int, method string, params any) reply {
	t.Helper()
	p.send(t, id, method, params)
	r := p.recv(t)
	require.JSONEq(t, fmt.Sprint(id), string(r.ID))
	return r
}

func names(r reply) []string {
	var out []string
	for _, tool := range r.Result.Tools {
		out = append(out, tool.Name)
	}
	return out
}

func TestMCPHandshakeAndTools(t *testing.T) {
	dial, workspace := startCore(t)
	p := start(t, dial, workspace)
	init := p.call(t, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	assert.Equal(t, "2025-06-18", init.Result.ProtocolVersion)
	p.send(t, nil, "notifications/initialized", nil)
	list := p.call(t, 2, "tools/list", nil)
	tools := names(list)
	assert.Contains(t, tools, "editor_open")
	assert.NotContains(t, tools, "alpha_secret")
	assert.NotContains(t, tools, "alpha_say")
	assert.NotContains(t, tools, "alpha_ws")
	hints := map[string][2]bool{}
	for _, tool := range list.Result.Tools {
		hints[tool.Name] = [2]bool{tool.Annotations.ReadOnlyHint, tool.Annotations.DestructiveHint}
	}
	assert.Equal(t, [2]bool{true, false}, hints["workspace_list"])
	assert.Equal(t, [2]bool{false, true}, hints["terminals_close"])
	for _, tool := range list.Result.Tools {
		if tool.Name == "editor_open" {
			assert.Equal(t, "Open. Opens a file.", tool.Description)
			assert.ElementsMatch(t, []string{"path", "workspace"}, slices.Collect(maps.Keys(tool.InputSchema.Properties)))
		}
	}
	opened := p.call(t, 4, "tools/call", map[string]any{"name": "editor_open", "arguments": map[string]any{"path": "/x.go", "workspace": workspace}})
	require.False(t, opened.Result.IsError, opened.Result.Content)
	assert.JSONEq(t, `{"plugin":"alpha","args":{"path":"/x.go"}}`, opened.Result.Content[0].Text)
	res := p.call(t, 3, "tools/call", map[string]any{"name": "workspace_list", "arguments": map[string]any{}})
	require.False(t, res.Result.IsError, res.Result.Content)
	require.Len(t, res.Result.Content, 1)
	assert.Equal(t, "text", res.Result.Content[0].Type)
	assert.Contains(t, res.Result.Content[0].Text, `"name":"demo"`)
}

func TestMCPListsEveryAgentCommand(t *testing.T) {
	paths, err := filepath.Glob("../../plugins/*/plugin.json")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	var manifests []string
	var agentCommands [][]string
	for _, path := range paths {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var real struct {
			ID          string `json:"id"`
			Contributes struct {
				Commands []json.RawMessage `json:"commands"`
			} `json:"contributes"`
		}
		require.NoError(t, json.Unmarshal(data, &real))
		var commands []string
		for _, raw := range real.Contributes.Commands {
			var c struct {
				ID       string   `json:"id"`
				Agent    bool     `json:"agent"`
				Provides []string `json:"provides"`
			}
			require.NoError(t, json.Unmarshal(raw, &c))
			commands = append(commands, string(raw))
			if c.Agent {
				agentCommands = append(agentCommands, append([]string{c.ID}, c.Provides...))
			}
		}
		manifests = append(manifests, manifest(real.ID, strings.Join(commands, ",")))
	}
	_, dial, workspace := startPlugins(t, manifests...)
	var log bytes.Buffer

	tools := names(startServer(t, &mcp.Server{Dial: dial, Version: "test", Workspace: workspace, Log: &log}).call(t, 1, "tools/list", nil))

	assert.Empty(t, log.String())
	toolName := strings.NewReplacer(".", "_", "-", "_")
	for _, ids := range agentCommands {
		assert.True(t, slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(tools, toolName.Replace(id)) }), "no tool for %s", ids[0])
	}
}

func TestMCPAliasHiddenButCallable(t *testing.T) {
	dial, workspace := startCore(t)
	p := start(t, dial, workspace)
	assert.NotContains(t, names(p.call(t, 1, "tools/list", nil)), "graphs_open")
	res := p.call(t, 2, "tools/call", map[string]any{"name": "graphs_open", "arguments": map[string]any{"path": "/x.go"}})
	require.False(t, res.Result.IsError, res.Result.Content)
	assert.JSONEq(t, `{"plugin":"alpha","args":{"path":"/x.go"}}`, res.Result.Content[0].Text)
}

func TestToolCallForwardsCaller(t *testing.T) {
	dial, workspace := startCore(t)
	args := map[string]any{"path": "/x.go", "workspace": workspace}
	withCaller := startServer(t, &mcp.Server{Dial: dial, Version: "test", Log: io.Discard, Caller: "agt_x"})
	res := withCaller.call(t, 1, "tools/call", map[string]any{"name": "editor_open", "arguments": args})
	require.False(t, res.Result.IsError, res.Result.Content)
	assert.JSONEq(t, `{"plugin":"alpha","args":{"path":"/x.go"},"caller":"agt_x"}`, res.Result.Content[0].Text)
}

func TestToolCallRefusesOtherWorkspace(t *testing.T) {
	dial, workspace := startCore(t)
	p := start(t, dial, workspace)
	foreign := p.call(t, 1, "tools/call", map[string]any{"name": "editor_open", "arguments": map[string]any{"path": "/x.go", "workspace": "prj_0123456789abcdef"}})
	assert.True(t, foreign.Result.IsError)
	assert.Contains(t, foreign.Result.Content[0].Text, "is not this session's workspace")
	own := p.call(t, 2, "tools/call", map[string]any{"name": "editor_open", "arguments": map[string]any{"path": "/x.go", "workspace": workspace}})
	assert.False(t, own.Result.IsError, own.Result.Content)
}

func TestMCPDestructiveDenied(t *testing.T) {
	dial, _ := startCore(t)
	p := start(t, dial, "")
	res := p.call(t, 1, "tools/call", map[string]any{"name": "terminals_close", "arguments": map[string]any{"sessionId": "ses_0123456789abcdef"}})
	assert.True(t, res.Result.IsError)
	assert.Contains(t, res.Result.Content[0].Text, "no app to approve")
}

func TestMCPFraming(t *testing.T) {
	p := start(t, noCore, "")
	init := p.call(t, 1, "initialize", map[string]any{"protocolVersion": "1999-01-01"})
	assert.Equal(t, "2025-06-18", init.Result.ProtocolVersion)
	p.send(t, nil, "notifications/whatever", nil)
	_, err := p.in.Write([]byte(`{"jsonrpc":"2.0","id":5,"result":{}}` + "\n"))
	require.NoError(t, err)
	res := p.call(t, 7, "resources/list", nil)
	require.NotNil(t, res.Error)
	assert.Equal(t, -32601, res.Error.Code)
}

func TestMCPWithoutCore(t *testing.T) {
	p := start(t, noCore, "")
	tools := names(p.call(t, 1, "tools/list", nil))
	assert.Contains(t, tools, "workspace_list")
	assert.NotContains(t, tools, "editor_open")
	res := p.call(t, 2, "tools/call", map[string]any{"name": "workspace_list", "arguments": map[string]any{}})
	assert.True(t, res.Result.IsError)
	assert.Equal(t, "Clubmate isn't running", res.Result.Content[0].Text)
}

func instructions(t *testing.T, guide string) string {
	t.Helper()
	p := startServer(t, &mcp.Server{Dial: noCore, Version: "test", Log: io.Discard, NvimGuide: guide})
	return p.call(t, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18"}).Result.Instructions
}

func TestInstructionsPointAtNvimGuide(t *testing.T) {
	guide := filepath.Join(t.TempDir(), "SKILL.md")
	require.NoError(t, os.WriteFile(guide, []byte("# guide\n"), 0o644))
	assert.Contains(t, instructions(t, guide), "To customise Clubmate's Neovim, read "+guide+" first.")
}

func TestInstructionsFitClaudeCodeCut(t *testing.T) {
	guide := filepath.Join(t.TempDir(), "SKILL.md")
	require.NoError(t, os.WriteFile(guide, []byte("# guide\n"), 0o644))
	installed := "/Applications/Clubmate.app/Contents/Resources/nvim-distro/skill/SKILL.md"
	text := strings.Replace(instructions(t, guide), guide, installed, 1)
	assert.LessOrEqual(t, utf8.RuneCountInString(text), 3800)
}

func TestInstructionsAskToParallelize(t *testing.T) {
	assert.Contains(t, instructions(t, ""), "`agents_new` with a `branch`")
}

func TestInstructionsTeachTasksAcrossRepos(t *testing.T) {
	assert.Contains(t, instructions(t, ""), "agents_connect_repo")
}

func TestInstructionsWithoutGuide(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "SKILL.md")
	assert.Equal(t, instructions(t, ""), instructions(t, missing))
	assert.NotContains(t, instructions(t, missing), "Neovim")
}

type blockingCore struct {
	cancelled chan struct{}
}

func (c blockingCore) Call(ctx context.Context, method string, _, result any) error {
	switch method {
	case "command.list":
		return json.Unmarshal([]byte(`[{"id":"alpha.wait","title":"Wait","agent":true,"plugin":"alpha"}]`), result)
	case "command.capabilities":
		return nil
	}
	<-ctx.Done()
	close(c.cancelled)
	return ctx.Err()
}

func (blockingCore) Close() error {
	return nil
}

func TestToolCallStopsWhenCancelled(t *testing.T) {
	for name, stop := range map[string]func(t *testing.T, p *peer){
		"cancelled notification": func(t *testing.T, p *peer) {
			p.send(t, nil, "notifications/cancelled", map[string]any{"requestId": 7, "reason": "user interrupted"})
		},
		"stdin closed": func(_ *testing.T, p *peer) { p.in.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			core := blockingCore{cancelled: make(chan struct{})}
			p := start(t, func(context.Context) (mcp.Core, error) { return core, nil }, "ws_1")
			p.send(t, 7, "tools/call", map[string]any{"name": "alpha_wait", "arguments": map[string]any{}})
			stop(t, p)
			select {
			case <-core.cancelled:
			case <-time.After(testutil.Timeout(5 * time.Second)):
				t.Fatal("tool call kept running")
			}
		})
	}
}

func TestToolListFollowsPluginChanged(t *testing.T) {
	h, dial, workspace := startHarness(t)
	p := startServer(t, &mcp.Server{Dial: dial, Version: "test", Workspace: workspace, Log: io.Discard, Poll: time.Hour})
	require.Contains(t, names(p.call(t, 1, "tools/list", nil)), "terminals_close")
	require.NoError(t, h.Control.SetEnabled(t.Context(), "terminals", false))
	assert.Equal(t, "notifications/tools/list_changed", p.recv(t).Method)
	assert.NotContains(t, names(p.call(t, 2, "tools/list", nil)), "terminals_close")
}

type eventCore struct {
	lists        atomic.Int32
	commands     atomic.Value
	notes        chan rpc.Notification
	done         chan struct{}
	dropped      atomic.Int64
	subscribeErr error
}

func (c *eventCore) Call(_ context.Context, method string, _, result any) error {
	switch method {
	case "command.list":
		c.lists.Add(1)
		return json.Unmarshal([]byte(c.commands.Load().(string)), result)
	case "bus.subscribe":
		return c.subscribeErr
	case "bus.head", "command.capabilities":
		return nil
	}
	return fmt.Errorf("unexpected %s", method)
}

func (*eventCore) Close() error {
	return nil
}

func (c *eventCore) Notifications() <-chan rpc.Notification {
	return c.notes
}

func (c *eventCore) Done() <-chan struct{} {
	return c.done
}

func (c *eventCore) Dropped() int64 {
	return c.dropped.Load()
}

func TestToolListRelistsOnlyOnPluginChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core := &eventCore{notes: make(chan rpc.Notification, 8)}
		core.commands.Store(`[{"id":"alpha.one","title":"One","agent":true,"plugin":"alpha"}]`)
		p := startServer(t, &mcp.Server{Dial: func(context.Context) (mcp.Core, error) { return core, nil }, Version: "test", Log: io.Discard, Poll: time.Minute})
		synctest.Wait()
		p.call(t, 1, "tools/list", nil)
		time.Sleep(10 * time.Second)
		assert.EqualValues(t, 1, core.lists.Load())

		core.commands.Store(`[{"id":"alpha.one","title":"One","agent":true,"plugin":"alpha"},{"id":"alpha.two","title":"Two","agent":true,"plugin":"alpha"}]`)
		for range 3 {
			core.notes <- rpc.Notification{Method: "bus.event"}
		}
		assert.Equal(t, "notifications/tools/list_changed", p.recv(t).Method)
		time.Sleep(10 * time.Second)
		assert.EqualValues(t, 2, core.lists.Load())
	})
}

func TestToolListRelistsOnThePollAndAfterDroppedEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core := &eventCore{notes: make(chan rpc.Notification, 8)}
		core.commands.Store(`[{"id":"alpha.one","title":"One","agent":true,"plugin":"alpha"}]`)
		p := startServer(t, &mcp.Server{Dial: func(context.Context) (mcp.Core, error) { return core, nil }, Version: "test", Log: io.Discard, Poll: time.Minute})
		synctest.Wait()
		p.call(t, 1, "tools/list", nil)

		core.commands.Store(`[{"id":"alpha.two","title":"Two","agent":true,"plugin":"alpha"}]`)
		time.Sleep(59 * time.Second)
		assert.EqualValues(t, 1, core.lists.Load())
		assert.Equal(t, "notifications/tools/list_changed", p.recv(t).Method)

		core.commands.Store(`[{"id":"alpha.three","title":"Three","agent":true,"plugin":"alpha"}]`)
		core.dropped.Add(1)
		core.notes <- rpc.Notification{Method: "ui.updated"}
		assert.Equal(t, "notifications/tools/list_changed", p.recv(t).Method)
		assert.EqualValues(t, 3, core.lists.Load())
	})
}

func TestFailedSubscribeIsLoggedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core := &eventCore{notes: make(chan rpc.Notification), subscribeErr: errors.New("bus gone")}
		core.commands.Store(`[{"id":"alpha.one","title":"One","agent":true,"plugin":"alpha"}]`)
		log := &testutil.SyncBuffer{}
		startServer(t, &mcp.Server{Dial: func(context.Context) (mcp.Core, error) { return core, nil }, Version: "test", Log: log, Poll: time.Minute})
		time.Sleep(time.Minute)
		synctest.Wait()
		assert.Equal(t, 1, strings.Count(log.String(), "follow plugin.changed: bus gone"))
	})
}

func TestToolListFollowsCoreGoingAndComing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core := &eventCore{notes: make(chan rpc.Notification), done: make(chan struct{})}
		core.commands.Store(`[{"id":"alpha.one","title":"One","agent":true,"plugin":"alpha"}]`)
		var down atomic.Bool
		dial := func(context.Context) (mcp.Core, error) {
			if down.Load() {
				return nil, mcp.ErrNoCore
			}
			return core, nil
		}
		p := startServer(t, &mcp.Server{Dial: dial, Version: "test", Log: io.Discard, Poll: time.Minute})
		synctest.Wait()
		require.Contains(t, names(p.call(t, 1, "tools/list", nil)), "alpha_one")

		down.Store(true)
		close(core.done)
		assert.Equal(t, "notifications/tools/list_changed", p.recv(t).Method)
		assert.NotContains(t, names(p.call(t, 2, "tools/list", nil)), "alpha_one")

		core.done = make(chan struct{})
		down.Store(false)
		assert.Equal(t, "notifications/tools/list_changed", p.recv(t).Method)
		assert.Contains(t, names(p.call(t, 3, "tools/list", nil)), "alpha_one")
	})
}

type homeCore struct {
	mu    sync.Mutex
	runs  []string
	lists atomic.Int32
}

func (c *homeCore) Call(_ context.Context, method string, params, result any) error {
	switch method {
	case "command.list":
		cmds := append(rpc.PrimitiveCommands(),
			rpc.Command{CommandDef: rpc.CommandDef{ID: "backlog.list", Title: "List", Agent: true, ReadOnly: true}, Plugin: "backlog"},
			rpc.Command{CommandDef: rpc.CommandDef{ID: "backlog.add", Title: "Add", Agent: true}, Plugin: "backlog"},
		)
		raw, err := json.Marshal(cmds)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, result)
	case "command.capabilities":
		return nil
	case "workspace.list":
		c.lists.Add(1)
		return json.Unmarshal([]byte(`[{"id":"prj_project"},{"id":"prj_home","home":true},{"id":"prj_third"}]`), result)
	case "command.run":
		p := params.(map[string]any)
		c.mu.Lock()
		c.runs = append(c.runs, fmt.Sprintf("%s@%s", p["id"], p["workspaceId"]))
		c.mu.Unlock()
		return json.Unmarshal([]byte(`{}`), result)
	}
	return fmt.Errorf("unexpected %s", method)
}

func (*homeCore) Close() error {
	return nil
}

func TestHomeReadsOtherWorkspaces(t *testing.T) {
	tests := []struct {
		name      string
		workspace string
		tool      string
		target    string
		denied    string
		run       string
	}{
		{name: "home reads a project", workspace: "prj_home", tool: "backlog_list", target: "prj_project", run: "backlog.list@prj_project"},
		{name: "home writes to a project", workspace: "prj_home", tool: "backlog_add", target: "prj_project", denied: "workspace prj_project is not this session's workspace (prj_home); from Home only read tools reach other workspaces"},
		{name: "project reads home", workspace: "prj_project", tool: "backlog_list", target: "prj_home", denied: "workspace prj_home is not this session's workspace (prj_project); agents act only in their own workspace"},
		{name: "project reads a third workspace", workspace: "prj_project", tool: "backlog_list", target: "prj_third", denied: "workspace prj_third is not this session's workspace (prj_project); agents act only in their own workspace"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core := &homeCore{}
			p := start(t, func(context.Context) (mcp.Core, error) { return core, nil }, tt.workspace)
			var want []string
			for id := range 2 {
				res := p.call(t, id+1, "tools/call", map[string]any{"name": tt.tool, "arguments": map[string]any{"workspace": tt.target}})
				if tt.denied == "" {
					require.False(t, res.Result.IsError, res.Result.Content)
					want = append(want, tt.run)
					continue
				}
				require.True(t, res.Result.IsError)
				assert.Equal(t, tt.denied, res.Result.Content[0].Text)
			}
			core.mu.Lock()
			defer core.mu.Unlock()
			assert.Equal(t, want, core.runs)
			assert.Equal(t, int32(1), core.lists.Load(), "the Home answer is asked once")
		})
	}
}

func TestReadOnlyHintFollowsTheFlag(t *testing.T) {
	core := &homeCore{}
	p := start(t, func(context.Context) (mcp.Core, error) { return core, nil }, "prj_home")
	hints := map[string]bool{}
	for _, tool := range p.call(t, 1, "tools/list", nil).Result.Tools {
		hints[tool.Name] = tool.Annotations.ReadOnlyHint
	}
	assert.True(t, hints["backlog_list"])
	assert.True(t, hints["workspace_list"])
	assert.False(t, hints["backlog_add"])
}

func TestSuggestNotAgentVisible(t *testing.T) {
	type section struct {
		Suggest bool `json:"suggest"`
	}
	type command struct {
		ID     string `json:"id"`
		Hidden bool   `json:"hidden"`
		Agent  bool   `json:"agent"`
	}
	paths, err := filepath.Glob("../../plugins/*/plugin.json")
	require.NoError(t, err)
	suggesting := 0
	for _, path := range paths {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var m struct {
			ID          string `json:"id"`
			Contributes struct {
				Sections []section `json:"sections"`
				Commands []command `json:"commands"`
			} `json:"contributes"`
		}
		require.NoError(t, json.Unmarshal(data, &m))
		if !slices.ContainsFunc(m.Contributes.Sections, func(s section) bool { return s.Suggest }) {
			continue
		}
		suggesting++
		i := slices.IndexFunc(m.Contributes.Commands, func(c command) bool { return c.ID == m.ID+".suggest" })
		require.GreaterOrEqual(t, i, 0, "%s has no suggest command", m.ID)
		c := m.Contributes.Commands[i]
		assert.True(t, c.Hidden && !c.Agent, "%s must be hidden and not agent-visible", c.ID)
	}
	assert.Equal(t, 3, suggesting)
}
