package rpc_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

// board is a plugin in this process, on the real SDK and the real core, that stands for the Factory.
type board struct {
	rpc.Router
	conn     *jsonrpc2.Conn
	host     *pluginsdk.Host
	commands []rpc.Command

	mu    sync.Mutex
	on    map[string]string // the board of each card
	drawn []string
	heard []string
	asks  int
	// slow runs in a press before its effect.
	slow func(context.Context, pluginsdk.UIEvent) error
}

func (b *board) Commands() []rpc.Command { return slices.Clone(b.commands) }

func (b *board) Resolve(id string) (rpc.Command, bool) {
	i := slices.IndexFunc(b.commands, func(c rpc.Command) bool { return c.ID == id })
	if i < 0 {
		return rpc.Command{}, false
	}
	return b.commands[i], true
}

func (b *board) Available(string) bool { return true }

func (b *board) call(ctx context.Context, method string, raw json.RawMessage) (json.RawMessage, error) {
	var out json.RawMessage
	err := b.conn.Call(ctx, method, raw, &out)
	if refused, ok := errors.AsType[*jsonrpc2.Error](err); ok {
		return nil, &rpc.PluginError{PluginID: "factory", Method: method, Message: refused.Message, Reason: contract.RefusalIn(refused.Data).Reason}
	}
	return out, err
}

func (b *board) Command(ctx context.Context, _ rpc.Command, run json.RawMessage) (json.RawMessage, error) {
	return b.call(ctx, "command.run", run)
}

func (b *board) UIEvent(ctx context.Context, _ string, ev json.RawMessage) (json.RawMessage, error) {
	return b.call(ctx, "ui.act", ev)
}

func (b *board) ScreenCall(ctx context.Context, _, method string, raw json.RawMessage) (json.RawMessage, error) {
	return b.call(ctx, method, raw)
}

func (b *board) ScreenLeft(ctx context.Context, _, view string) error {
	return b.conn.Notify(ctx, sdui.MethodViewClose, sdui.ViewRef{View: view})
}

func (b *board) run(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	switch cmd.ID {
	case "factory.nest":
		return nil, h.RunCommandFor(ctx, "agt_forged", "factory.see", cmd.WorkspaceID, nil, nil)
	case "factory.shout":
		return nil, h.Broadcast(ctx, "shout", cmd.WorkspaceID, nil)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch cmd.ID {
	case cmdid.FactoryAccessBoards:
		b.asks++
		var p contract.AccessBoards
		if err := json.Unmarshal(cmd.Args, &p); err != nil || cmd.Via != pluginsdk.ViaCore {
			return nil, errors.Join(err, errors.New("only the core"))
		}
		out := contract.AccessBoardsResult{}
		for _, id := range p.IDs {
			if at := b.on[id]; at != "" {
				out.Boards = append(out.Boards, at)
			}
		}
		return out, nil
	case "factory.hear", "factory.hear-owner":
		b.heard = append(b.heard, cmd.ID)
	}
	return cmd.By, nil
}

func (b *board) take(list *[]string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	got := *list
	*list = nil
	return got
}

func startBoard(t *testing.T, h *testutil.PluginHarness) *board {
	card, none := &contract.On{Kind: contract.OnCard, Param: "card"}, (*contract.On)(nil)
	cards := &contract.On{Kind: contract.OnCard, Param: "cards"}
	b := &board{on: map[string]string{"c1": "b1", "c2": "b2"}}
	add := func(id, right string, on *contract.On, change func(*rpc.CommandDef)) {
		c := rpc.CommandDef{ID: "factory." + id, Right: right, On: on}
		if change != nil {
			change(&c)
		}
		b.commands = append(b.commands, rpc.Command{CommandDef: c, Plugin: "factory", Running: true})
	}
	key := func(c *rpc.CommandDef) { c.Needs, c.Doing = []string{contract.NeedsTeamKey}, "Discussing" }
	add("watch", contract.RightBoardWatch, card, nil)
	add("act", contract.RightBoardAct, card, nil)
	add("attach", contract.RightBoardWatch, cards, nil)
	add("discuss", contract.RightBoardAct, card, key)
	add("day", contract.RightBoardWatch, &contract.On{Kind: contract.OnAll}, nil)
	add("see", contract.RightWorkSee, none, nil)
	add("setup", contract.RightWorkSee, none, func(c *rpc.CommandDef) { c.Scope = "app" })
	add("inner", contract.RightOwner, none, func(c *rpc.CommandDef) { c.From = []string{"agents"} })
	add("nest", contract.RightMember, none, nil)
	add("shout", contract.RightMember, none, nil)
	add("hear", contract.RightMember, none, func(c *rpc.CommandDef) { c.Handles = []string{"shout"} })
	add("hear-owner", contract.RightOwner, none, func(c *rpc.CommandDef) { c.Handles = []string{"shout"} })
	add("access-boards", contract.RightOwner, none, nil)

	coreSide, peerSide := net.Pipe()
	b.conn = h.Srv.ServeConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), rpc.Caller{PluginID: "factory", PID: 1})
	t.Cleanup(func() { b.conn.Close() })
	ready := make(chan struct{})
	go pluginsdk.RunConn(t.Context(), peerSide, pluginsdk.Plugin{Command: b.run, Init: func(_ context.Context, h *pluginsdk.Host) error {
		defer close(ready)
		b.host = h
		draw := func(name string) pluginsdk.ScreenFunc {
			return func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
				by, asked := pluginsdk.SubjectFrom(ctx)
				who := name + ":plugin"
				if asked {
					who = name + ":" + by.Person
				}
				b.mu.Lock()
				b.drawn = append(b.drawn, who)
				b.mu.Unlock()
				press := map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: "press"}}
				top, act, code := sdui.Text("shown"), sdui.Text("act"), sdui.Text("code")
				top.ID, act.ID, code.ID = "top", "act", "code"
				act.Right, code.Right = contract.RightBoardAct, contract.RightWorkSee
				top.On, act.On, code.On = press, press, press
				root := sdui.VStack(top, act, code)
				root.ID = "root"
				return sdui.Screen{Tree: root}, nil
			}
		}
		h.Route("factory.card", draw("card"))
		h.Route("factory.home", draw("home"))
		for _, route := range []string{"factory.card", "factory.home"} {
			h.On(route, "press", func(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
				if b.slow != nil {
					return sdui.Result{}, b.slow(ctx, e)
				}
				err := h.RunCommand(ctx, "factory.see", e.WorkspaceID, nil, nil)
				return sdui.Result{}, errors.Join(err, h.Invalidate(ctx, e.WorkspaceID, route, nil))
			})
		}
		return nil
	}})
	require.NoError(t, b.conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "factory"}, nil))
	<-ready

	watch := map[string]internalsdui.ActionDef{"press": {Right: contract.RightBoardWatch}}
	routes := internalsdui.NewRoutes([]internalsdui.ScreenRoute{
		{Plugin: "factory", ScreenDef: internalsdui.ScreenDef{ID: "factory.card", Params: []string{"card"}, Right: contract.RightBoardWatch, On: card, Actions: watch}},
		{Plugin: "factory", ScreenDef: internalsdui.ScreenDef{ID: "factory.home", Presentation: "root", PerPerson: true, Right: contract.RightBoardWatch, On: &contract.On{Kind: contract.OnFilter}, Actions: watch}},
		{Plugin: "factory", ScreenDef: internalsdui.ScreenDef{ID: "work.list", Presentation: "root", Right: contract.RightWorkSee}},
	})
	sections := internalsdui.NewSections([]internalsdui.Section{{SectionDef: internalsdui.SectionDef{ID: "factory"}, Plugin: "factory"}, {SectionDef: internalsdui.SectionDef{ID: "work"}, Plugin: "factory"}})
	h.Srv.SetUI(sections, routes, b)
	return b
}

func outcome(err error) string {
	remote, _ := errors.AsType[*rpc.RemoteError](err)
	switch {
	case err == nil:
		return "yes"
	case remote != nil && contract.RefusalIn(&remote.Data).Reason == contract.ReasonTeamKey:
		return "key"
	case errors.Is(err, rpc.ErrDenied):
		return "no"
	}
	return err.Error()
}

// A guest has one workspace and one board on a computer with two of each.
func TestAGuestReachesOnlyWhatIsTheirs(t *testing.T) {
	h := testutil.NewHarness(t)
	var child atomic.Bool
	h.Child = func(int) bool { return child.Load() }
	b := startBoard(t, h)
	folder := t.TempDir()
	mine, err := h.Svc.CreateWorkspace(t.Context(), "mine", []string{folder})
	require.NoError(t, err)
	other, err := h.Svc.CreateWorkspace(t.Context(), "other", []string{t.TempDir()})
	require.NoError(t, err)
	watch, act := []string{contract.RightBoardWatch}, []string{contract.RightBoardWatch, contract.RightBoardAct}
	var mu sync.Mutex
	grants := map[string]contract.Grant{
		"observer":    {Boards: contract.Boards{Of: map[string][]string{"b1": watch}}},
		"participant": {Boards: contract.Boards{Of: map[string][]string{"b1": act}}},
		"developer":   {Rights: []string{contract.RightWorkSee, contract.RightAgentPrompt, contract.RightLand}, Boards: contract.Boards{Of: map[string][]string{"b1": act}}},
		"changed":     {Rights: []string{contract.RightWorkSee}, Boards: contract.Boards{All: watch, Of: map[string][]string{"b2": {}}}},
	}
	h.Srv.SetGrants(func(person string) []contract.Grant {
		mu.Lock()
		defer mu.Unlock()
		g, ok := grants[person]
		if !ok {
			return nil
		}
		g.Person, g.Workspace = person, mine.ID
		return []contract.Grant{g}
	})
	mac := h.Client(t)
	child.Store(true)
	host := testutil.AdmitHost(t, h)
	guestLine := func(device, person string) *rpc.Client {
		binding := host.Bind(t, device, nil)
		conn, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })
		require.NoError(t, conn.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol}, Ticket: host.Ticket(t, device, binding)}, nil))
		h.Srv.Pretend(device, person)
		return conn
	}
	guest := func(device, person string) *testutil.ScreenClient {
		return testutil.NewScreenClient(guestLine(device, person))
	}

	type want struct{ observer, participant, developer, changed string }
	everybody := func(s string) want { return want{s, s, s, s} }
	calls := map[string]struct {
		id, workspace string
		args          map[string]any
		want          want
	}{
		"their card":                {"factory.watch", mine.ID, map[string]any{"card": "c1"}, everybody("yes")},
		"a card of another board":   {"factory.watch", mine.ID, map[string]any{"card": "c2"}, everybody("no")},
		"a card that is not there":  {"factory.watch", mine.ID, map[string]any{"card": "c9"}, everybody("no")},
		"no card":                   {"factory.watch", mine.ID, nil, everybody("no")},
		"a second key for the card": {"factory.watch", mine.ID, map[string]any{"card": "c1", "Card": "c2"}, everybody("no")},
		"one card of two is theirs": {"factory.attach", mine.ID, map[string]any{"cards": []string{"c1", "c2"}}, everybody("no")},
		"one card is unknown":       {"factory.attach", mine.ID, map[string]any{"cards": []string{"c1", "c9"}}, everybody("no")},
		"another workspace":         {"factory.watch", other.ID, map[string]any{"card": "c1"}, everybody("no")},
		"act":                       {"factory.act", mine.ID, map[string]any{"card": "c1"}, want{"no", "yes", "yes", "no"}},
		"work of an agent":          {"factory.discuss", mine.ID, map[string]any{"card": "c1"}, everybody("key")},
		"the same, a foreign card":  {"factory.discuss", mine.ID, map[string]any{"card": "c2"}, everybody("no")},
		"the sum of all boards":     {"factory.day", mine.ID, nil, everybody("no")},
		"sessions":                  {"factory.see", mine.ID, nil, want{"no", "no", "yes", "yes"}},
		"sessions elsewhere":        {"factory.see", other.ID, nil, everybody("no")},
		"the whole computer":        {"factory.setup", mine.ID, nil, everybody("no")},
		"an inner command":          {"factory.inner", mine.ID, nil, everybody("no")},
		"the question of the core":  {"factory.access-boards", mine.ID, map[string]any{"kind": "card", "ids": []string{"c1"}}, everybody("no")},
		"unknown right":             {"workspace.list", mine.ID, nil, everybody("no")},
	}
	for i, person := range []string{"observer", "participant", "developer", "changed"} {
		c := guest(person, person)
		for name, tc := range calls {
			expect := []string{tc.want.observer, tc.want.participant, tc.want.developer, tc.want.changed}[i]
			assert.Equal(t, expect, outcome(c.Call(t.Context(), "command.run", map[string]any{"id": tc.id, "workspaceId": tc.workspace, "args": tc.args}, nil)), person+": "+name)
		}
		sees := map[bool]string{true: "yes", false: "no"}[i >= 2]
		require.Error(t, c.Call(t.Context(), "command.run", map[string]any{"id": "factory.shout", "workspaceId": mine.ID}, nil))
		assert.Empty(t, b.take(&b.heard), "a broadcast that one may not hear reaches nobody")
		nested := c.Call(t.Context(), "command.run", map[string]any{"id": "factory.nest", "workspaceId": mine.ID}, nil)
		assert.Equal(t, sees == "yes", nested == nil, "%s: a plugin names a session of an agent: %v", person, nested)

		var list []contract.Workspace
		require.NoError(t, c.Call(t.Context(), "workspace.list", struct{}{}, &list))
		require.Len(t, list, 1)
		assert.Equal(t, mine.ID, list[0].ID)
		assert.Equal(t, sees == "yes", len(list[0].Folders) == 1, "paths need the right to see work")
		assert.Equal(t, "no", outcome(c.Call(t.Context(), "workspace.get", contract.IDParams{ID: other.ID}, nil)))
		assert.Equal(t, "no", outcome(c.Call(t.Context(), "bus.subscribe", contract.SubscribeParams{Pattern: "agents.usage"}, nil)))

		var screens []internalsdui.ScreenRoute
		require.NoError(t, c.Call(t.Context(), "ui.screens", map[string]string{"workspace": mine.ID}, &screens))
		assert.Equal(t, sees == "yes", slices.ContainsFunc(screens, func(r internalsdui.ScreenRoute) bool { return r.ID == "work.list" }))
		var sections []internalsdui.Section
		require.NoError(t, c.Call(t.Context(), "ui.sections", map[string]string{"workspace": mine.ID}, &sections))
		assert.Equal(t, sees == "yes", len(sections) == 2)
		assert.Equal(t, "no", outcome(c.Call(t.Context(), "command.list", map[string]string{"workspace": other.ID}, nil)))

		_, err := c.Open(t.Context(), mine.ID, "factory.card", sdui.Params{"card": "c2"})
		assert.Equal(t, "no", outcome(err))
		b.take(&b.drawn)
		shown, err := c.Open(t.Context(), mine.ID, "factory.card", sdui.Params{"card": "c1"})
		require.NoError(t, err)
		_, acts := shown.Window.Node("act")
		_, code := shown.Window.Node("code")
		assert.Equal(t, []bool{person == "participant" || person == "developer", sees == "yes"}, []bool{acts, code}, person)
		pressed, err := shown.Act(t.Context(), "top", "press", nil)
		require.NoError(t, err)
		assert.Equal(t, sees == "yes", pressed.OK, "%s: the action calls another command: %s", person, pressed.Message)
		_, err = shown.Act(t.Context(), "act", "press", nil)
		assert.Equal(t, acts, outcome(err) != "no", "a node that was cut out does not act")
		for _, who := range b.take(&b.drawn) {
			assert.Equal(t, "card:plugin", who, "a shared screen is never drawn as the one who pressed")
		}
		home, err := c.Open(t.Context(), mine.ID, "factory.home", nil)
		require.NoError(t, err)
		_, _ = home.Act(t.Context(), "top", "press", nil)
		for _, who := range b.take(&b.drawn) {
			assert.Equal(t, "home:"+person, who)
		}
		require.NoError(t, home.Close(t.Context()))
	}

	// The card moves to a board that the guest does not see while its screen is open.
	c := guest("ipad", "observer")
	shown, err := c.Open(t.Context(), mine.ID, "factory.card", sdui.Params{"card": "c1"})
	require.NoError(t, err)

	b.mu.Lock()
	b.on["c1"] = "b2"
	b.mu.Unlock()
	require.NoError(t, b.host.Call(t.Context(), contract.MethodAccessRecheck, contract.RecheckParams{Workspace: mine.ID}, nil))
	testutil.Eventually(t, shown.Stale, 5*time.Second)
	assert.Equal(t, "no", outcome(shown.Reopen(t.Context())))

	// More rights: the person's own screen is drawn again.
	home, err := c.Open(t.Context(), mine.ID, "factory.home", nil)
	require.NoError(t, err)
	b.take(&b.drawn)
	mu.Lock()
	grants["observer"] = grants["developer"]
	mu.Unlock()
	_, err = home.Rows(t.Context(), contract.RowsParams{List: "root"})
	require.Error(t, err, "the screen was opened with other rights")
	require.NoError(t, home.Reopen(t.Context()))
	assert.Equal(t, []string{"home:observer"}, b.take(&b.drawn))
	_, code := home.Window.Node("code")
	assert.True(t, code)

	// The events of the workspaces.
	line := guestLine("mac", "participant")
	require.NoError(t, line.Call(t.Context(), "bus.subscribe", contract.SubscribeParams{Pattern: contract.TopicWorkspaceUpdated}, nil))
	for _, id := range []string{other.ID, mine.ID} {
		_, err := h.Svc.RenameWorkspace(t.Context(), id, "new name")
		require.NoError(t, err)
	}
	var got struct{ Event contract.Event }
	require.NoError(t, json.Unmarshal((<-line.Notifications()).Params, &got))
	var changed contract.WorkspaceChanged
	require.NoError(t, json.Unmarshal(got.Event.Payload, &changed))
	assert.Equal(t, mine.ID, changed.Workspace)
	assert.Empty(t, changed.Info.Folders)

	// The owner, who is asked nothing of the Factory.
	b.mu.Lock()
	b.asks = 0
	b.mu.Unlock()
	phone := guestLine("phone", contract.PersonOwner)
	for _, owner := range []*rpc.Client{mac, phone} {
		for _, id := range []string{"factory.watch", "factory.see", "factory.discuss", "factory.nest", "factory.shout", "factory.setup"} {
			assert.NoError(t, owner.Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": other.ID}, nil), id)
		}
	}
	assert.Zero(t, b.asks)
	inner := map[string]any{"id": "factory.inner", "workspaceId": mine.ID, "by": contract.Subject{Person: "observer", Kind: contract.KindApp}}
	assert.NoError(t, connectAs(t, h.Srv, rpc.Caller{PluginID: "agents", PID: 1}).Call(t.Context(), "command.run", inner, nil))
	assert.Error(t, connectAs(t, h.Srv, rpc.Caller{PluginID: "git", PID: 1}).Call(t.Context(), "command.run", inner, nil))
	assert.Error(t, connectAs(t, h.Srv, rpc.Caller{PluginID: "remote", PID: 1}).Call(t.Context(), "command.run", map[string]any{"id": "factory.see", "workspaceId": mine.ID, "by": map[string]string{"kind": "app"}}, nil), "a subject with no person")
}
