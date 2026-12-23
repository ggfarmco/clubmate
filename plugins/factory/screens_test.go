package main

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/shortcuttest"
)

type fakeUI struct {
	mu      sync.Mutex
	gate    chan struct{}
	renders []string
	trees   map[string]sdui.Node
	drops   []string
	pages   []contract.Activity
	focused []string
}

func (f *fakeUI) Render(_ context.Context, _, slot string, n sdui.Node) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renders = append(f.renders, slot)
	f.trees[slot] = n
	if gate := f.gate; gate != nil {
		f.mu.Unlock()
		<-gate
		f.mu.Lock()
	}
	return 1, nil
}

func (f *fakeUI) DropSlot(_ context.Context, _, slot string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.drops = append(f.drops, slot)
	return nil
}

func (f *fakeUI) Invalidate(context.Context, string, string, sdui.Params) error {
	return nil
}

func (f *fakeUI) Focus(_ context.Context, _, _, slot string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.focused = append(f.focused, slot)
	return nil
}

func (f *fakeUI) FocusNode(_ context.Context, _, _, slot, _ string) error {
	return f.Focus(context.Background(), "", "", slot)
}

func (f *fakeUI) PublishPages(_ context.Context, _ string, list []contract.Activity) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages = slices.Clone(list)
	return nil
}

func (e *screenEnv) published(page string) bool {
	e.ui.mu.Lock()
	defer e.ui.mu.Unlock()
	return slices.ContainsFunc(e.ui.pages, func(p contract.Activity) bool { return p.ID == pageActivity(page) })
}

func (f *fakeUI) rendered() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.renders)
}

func (f *fakeUI) tree(slot string) (sdui.Node, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, ok := f.trees[slot]
	return n, ok
}

type screenEnv struct {
	*pullEnv
	ui *fakeUI
}

func newScreenEnv(t *testing.T) *screenEnv {
	return newScreenEnvAt(t, time.Now)
}

func newScreenEnvAt(t *testing.T, now func() time.Time) *screenEnv {
	e := &pullEnv{t: t, kv: newMemKV(), fx: newFakeExecutor(), host: &fakeHost{pages: map[string]string{}, dots: map[string]int{}}}
	ui := &fakeUI{trees: map[string]sdui.Node{}}
	a := newTestAppOn(t, e.kv, now)
	a.wire(e.fx, e.host)
	a.uiHost = ui
	t.Cleanup(a.stopWork)
	a.startLoop()
	e.a = a
	return &screenEnv{pullEnv: e, ui: ui}
}

func (e *screenEnv) show(ids ...string) {
	var views []string
	for _, id := range ids {
		views = append(views, pageActivity(id))
	}
	raw, err := json.Marshal(contract.UIScreen{Workspace: testWS, Section: factorySection, Views: views})
	require.NoError(e.t, err)
	e.a.screenEvent(e.t.Context(), raw)
}

func (e *screenEnv) event(id, action string, value any) (any, error) {
	raw, err := json.Marshal(value)
	require.NoError(e.t, err)
	return e.a.uiEvent(e.t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(id), Action: action, Value: raw})
}

func (e *screenEnv) phoneEvent(id, action string, value any) (any, error) {
	raw, err := json.Marshal(value)
	require.NoError(e.t, err)
	return e.a.uiEvent(e.t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, Action: action, Value: raw})
}

func findNodes(n sdui.Node, keep func(sdui.Node) bool) []sdui.Node {
	var out []sdui.Node
	if keep(n) {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, findNodes(c, keep)...)
	}
	return out
}

func nodeByID(t *testing.T, n sdui.Node, id string) sdui.Node {
	t.Helper()
	found := findNodes(n, func(x sdui.Node) bool { return x.ID == id })
	require.Len(t, found, 1, "node %s", id)
	return found[0]
}

func treeJSON(t *testing.T, n sdui.Node) string {
	raw, err := json.Marshal(n)
	require.NoError(t, err)
	return string(raw)
}

func TestPageIsTheSameInTheViewSlotAndOnThePhone(t *testing.T) {
	e := newScreenEnv(t)
	c := e.card(e.board(), "dev", "Add a login", time.Now())
	id := cardPage(c.ID)

	e.show(id)

	mac, ok := e.ui.tree(viewSlot(id))
	require.True(t, ok)
	phone, err := e.a.pageScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}})
	require.NoError(t, err)
	withLine, _ := withKeyLine(phone.Tree, macKeyLine(id))
	withLine, _ = withBack(withLine, id, "Dev")
	assert.JSONEq(t, treeJSON(t, mac), treeJSON(t, withLine))
	assert.Contains(t, treeJSON(t, mac), "Add a login")
}

func TestViewSlotIsDroppedWhenItsActivityLeaves(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.show(boardPage(b.ID), pageNeeds)

	e.show(pageNeeds)

	assert.Equal(t, []string{viewSlot(boardPage(b.ID))}, e.ui.drops)
}

func TestOnlyBoardAndListPagesArePublished(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.card(b, "dev", "A card", time.Now())

	var ids []string
	testutil.Eventually(t, func() bool {
		e.ui.mu.Lock()
		defer e.ui.mu.Unlock()
		ids = ids[:0]
		for _, p := range e.ui.pages {
			ids = append(ids, p.ID)
		}
		return len(ids) == 3
	}, waitFor)
	assert.Equal(t, []string{"factory:page/needs", "factory:page/morning", "factory:page/board:" + b.ID}, ids)
}

func TestUnknownPageShowsGone(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	text := func(id string) any { return e.a.pageTree(t.Context(), testWS, id).Props["text"] }

	assert.Equal(t, textGone, text("nope"))
	assert.Equal(t, textGone, text("card:fc_missing"))
	assert.Equal(t, textGone, text("gate:"+b.ID+":dev"))
}

func (e *screenEnv) allPages() []sdui.Node {
	b := e.board()
	c, _ := e.a.waitAtGate(e.t, b)
	gate := gatePage(b.ID, c.Step, c.ID)
	e.a.setForm(testWS, gate, pageForm{Kind: formAsk})
	card := cardPage(c.ID)
	e.a.setForm(testWS, card, pageForm{Kind: formMove})
	ag := e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer", "QA"}})
	profile, team, howto := agentPage(ag.ID, b.ID), kindTeam+":"+b.ID, howtoPage(b.ID)
	e.a.setForm(testWS, profile, pageForm{Kind: formEdit})
	e.a.setForm(testWS, rolePage(b.ID, "qa"), pageForm{Kind: formFill, Step: "qa"})
	e.a.setForm(testWS, howto, pageForm{Kind: formChange})
	e.a.setForm(testWS, rulePage(b.ID), pageForm{Kind: formRule})
	e.a.warmRuntimes(e.t.Context(), testWS)
	journal := journalPage(b.ID, journalFilter{})
	e.a.prepare(e.t.Context(), testWS, journal)
	var out []sdui.Node
	for _, id := range []string{pageNeeds, boardPage(b.ID), card, gate, profile, team, newAgentPage(b.ID, "qa"), rolePage(b.ID, "qa"), howto, mergeFormPage(b.ID), rulePage(b.ID), journal, pageIdea, pageMine, pageMorning} {
		out = append(out, e.a.pageTree(e.t.Context(), testWS, id))
	}
	out = append(out, e.a.pageTreeFor(e.t.Context(), testWS, team, true))
	for _, f := range []pageForm{{Kind: formNewAgent}, {Kind: formFill, Step: "qa"}} {
		e.a.setForm(testWS, team, f)
		out = append(out, e.a.pageTreeFor(e.t.Context(), testWS, team, true))
	}
	for _, kind := range []string{formMerge, formRule} {
		f := newMergeForm(b)
		f.Kind = kind
		e.a.setForm(testWS, howto, f)
		out = append(out, e.a.pageTreeFor(e.t.Context(), testWS, howto, true))
	}
	return out
}

func TestFactoryShortcutsAreDeclared(t *testing.T) {
	e := newScreenEnv(t)
	pages := e.allPages()
	shortcuttest.RequireDeclared(t, pages...)

	raw, err := os.ReadFile(plugin.ManifestFile)
	require.NoError(t, err)
	var m plugin.Manifest
	require.NoError(t, json.Unmarshal(raw, &m))
	var declared []string
	for _, s := range m.Contributes.Shortcuts {
		declared = append(declared, s.Keys)
	}
	for _, page := range pages {
		for _, n := range findNodes(page, func(n sdui.Node) bool { return n.Type == "keys" }) {
			for _, k := range n.Props["keys"].([]string) {
				if k == sdui.KeyEsc || k == sdui.KeyTab || k == "return" {
					continue
				}
				assert.Contains(t, declared, k, "key %q of %s", k, n.ID)
			}
		}
	}
}

func TestPagesPassTheCatalog(t *testing.T) {
	e := newScreenEnv(t)
	for _, page := range e.allPages() {
		assert.NoError(t, internalsdui.Validate(page.ForSlot()))
		assert.Empty(t, findNodes(page, func(n sdui.Node) bool { return n.Type == "sheet" }))
	}
	_, err := internalsdui.CompileScreen(sdui.Screen{Tree: e.a.homeTree(testWS)}, nil, nil)
	assert.NoError(t, err)
}

type recordingExec struct {
	*fakeExecutor
	mu    sync.Mutex
	calls []string
}

func (r *recordingExec) note(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, name)
}

func (r *recordingExec) StartStep(ctx context.Context, s StepStart) (Run, error) {
	r.note("StartStep")
	return r.fakeExecutor.StartStep(ctx, s)
}

func (r *recordingExec) Deliver(ctx context.Context, d Delivery) error {
	r.note("Deliver")
	return r.fakeExecutor.Deliver(ctx, d)
}

func (r *recordingExec) Answer(ctx context.Context, run, request string, reply Reply) error {
	r.note("Answer")
	return r.fakeExecutor.Answer(ctx, run, request, reply)
}

func (r *recordingExec) OpenSession(ctx context.Context, run string, phone bool) (any, error) {
	r.note("OpenSession")
	return r.fakeExecutor.OpenSession(ctx, run, phone)
}

func (r *recordingExec) Land(ctx context.Context, run, into string) error {
	r.note("Land")
	return r.fakeExecutor.Land(ctx, run, into)
}

func (r *recordingExec) SetNeeds(ctx context.Context, ws string, needs []Need) error {
	r.note("SetNeeds")
	return r.fakeExecutor.SetNeeds(ctx, ws, needs)
}

func (r *recordingExec) Runtimes(ctx context.Context, ws, repo string) []RuntimeInfo {
	r.note("Runtimes")
	return r.fakeExecutor.Runtimes(ctx, ws, repo)
}

func TestRenderCallsNoExecutor(t *testing.T) {
	a := newTestApp(t)
	rec := &recordingExec{fakeExecutor: newFakeExecutor()}
	a.exec = rec
	b := a.testBoard(t)
	c, _ := a.waitAtGate(t, b)
	a.testCard(t, b, "dev", stateWorking)

	var trees []string
	for _, id := range []string{pageNeeds, boardPage(b.ID), cardPage(c.ID), gatePage(b.ID, c.Step, c.ID)} {
		trees = append(trees, treeJSON(t, a.pageTree(t.Context(), testWS, id)))
	}
	trees = append(trees, treeJSON(t, a.homeTree(testWS)))

	assert.Empty(t, rec.calls)
	assert.Contains(t, trees[3], "Diff · no branch yet")
	assert.True(t, strings.Contains(trees[0], "#1"))
}

func TestRevealRendersThePageBeforeItFocuses(t *testing.T) {
	e := newScreenEnv(t)
	card := e.card(e.board(), "dev", "Add a login", time.Now())

	_, err := revealCommand(e.a, t.Context(), userCmd(revealArgs{Card: card.ID}), revealArgs{Card: card.ID})

	require.NoError(t, err)
	_, ok := e.ui.tree("factory.view/page/card:" + card.ID)
	assert.True(t, ok)
}

func TestOnlyTheMacShowsAKeyLineAndTheBoardListsEveryKey(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	ag := e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}})
	ids := []string{
		pageNeeds, boardPage(b.ID), cardPage(c.ID), gatePage(b.ID, c.Step, c.ID), journalPage(b.ID, journalFilter{}),
		kindTeam + ":" + b.ID, agentPage(ag.ID, b.ID), howtoPage(b.ID), pageIdea, pageMine,
	}
	e.show(ids...)
	keyLines := func(n sdui.Node) []sdui.Node {
		return findNodes(n, func(n sdui.Node) bool {
			text, _ := n.Props["keys"].(string)
			return n.Type == "header" && strings.HasSuffix(text, "⌘/ all keys")
		})
	}

	for _, id := range ids {
		mac, ok := e.ui.tree(viewSlot(id))
		require.True(t, ok)
		phone, err := e.a.pageScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}})
		require.NoError(t, err)
		assert.Len(t, keyLines(mac), 1, id)
		assert.Empty(t, keyLines(phone.Tree), id)
	}

	board, _ := e.ui.tree(viewSlot(boardPage(b.ID)))
	hints := findNodes(board, func(n sdui.Node) bool { return n.Type == "keys" })[0].Props["hints"].(string)
	assert.Contains(t, hints, "⇧T team")
	assert.Contains(t, hints, "j/k card")
}

func TestEscGoesBackToThePageTheCardWasOpenedFrom(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c := e.card(b, "dev", "Back", time.Now())
	card := cardPage(c.ID)
	for _, tc := range []struct {
		from, action string
		value        any
	}{
		{boardPage(b.ID), actionOpenCard, c.ID},
		{pageNeeds, actionOpen, card},
	} {
		_, err := e.event(tc.from, tc.action, tc.value)
		require.NoError(t, err)

		_, err = e.event(card, actionKey, "esc")
		require.NoError(t, err)

		e.ui.mu.Lock()
		assert.Equal(t, viewSlot(tc.from), e.ui.focused[len(e.ui.focused)-1])
		e.ui.mu.Unlock()
	}
}

func TestEscGoesBackFromTheGateAndTheJournal(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	gate := gatePage(b.ID, c.Step, c.ID)
	journal := journalPage(b.ID, journalFilter{})
	focused := func() string {
		e.ui.mu.Lock()
		defer e.ui.mu.Unlock()
		return e.ui.focused[len(e.ui.focused)-1]
	}

	_, err := e.event(pageNeeds, actionOpen, gate)
	require.NoError(t, err)
	_, err = e.event(gate, actionKey, "esc")
	require.NoError(t, err)
	assert.Equal(t, viewSlot(pageNeeds), focused())

	_, err = e.event(boardPage(b.ID), actionOpen, gate)
	require.NoError(t, err)
	_, err = e.event(gate, actionKey, "esc")
	require.NoError(t, err)
	assert.Equal(t, viewSlot(boardPage(b.ID)), focused())

	_, err = e.event(journal, actionKey, "esc")
	require.NoError(t, err)
	assert.Equal(t, viewSlot(boardPage(b.ID)), focused())
}

func TestBoardHeaderIsOneLineWithALabeledAutomationRow(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.card(b, "analyst", "Idle", time.Now())
	page := e.a.pageTreeFor(t.Context(), testWS, boardPage(b.ID), true)

	header := findNodes(page, func(n sdui.Node) bool { return n.Type == "header" })[0]
	rows := findNodes(page, func(n sdui.Node) bool {
		return n.Type == "stack" && len(n.Children) == 4 && n.Children[3].Type == "toggle"
	})
	_, err := e.event(boardPage(b.ID), actionView, kindTeam+":"+b.ID)

	require.NoError(t, err)
	assert.NotContains(t, header.Props["meta"], "Requester")
	assert.NotContains(t, header.Props["meta"], "automation")
	assert.Equal(t, "up to 20 a day", rows[0].Children[1].Props["text"])
	assert.Empty(t, findNodes(page, func(n sdui.Node) bool { return n.Type == "list" && n.ID == boardPage(b.ID)+"/links" }))
	require.Len(t, rows, 1)
	assert.Equal(t, "Accepts cards from automation", rows[0].Children[0].Props["text"])
	e.ui.mu.Lock()
	defer e.ui.mu.Unlock()
	assert.Equal(t, viewSlot(kindTeam+":"+b.ID), e.ui.focused[len(e.ui.focused)-1])
}

func TestEveryListWithClickableRowsHasAnAction(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	for i, text := range []string{"one", "two"} {
		_, err := e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: userLocal, Step: "architect", Text: text, At: time.Now().Add(time.Duration(i) * time.Minute)})
		require.NoError(t, err)
	}
	ag := e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, Knowledge: &[]string{"team/dev.md"}})
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		next := *b
		next.Steps = slices.Clone(b.Steps[:len(b.Steps)-1])
		b.Pending = &next
		return nil
	})
	require.NoError(t, err)
	ids := []string{pageNeeds, boardPage(b.ID), cardPage(c.ID), gatePage(b.ID, c.Step, c.ID), agentPage(ag.ID, b.ID), kindTeam + ":" + b.ID, howtoPage(b.ID), journalPage(b.ID, journalFilter{}), pageIdea, pageMine, pageMorning}
	trees := map[string]sdui.Node{"sidebar": e.a.homeTree(testWS)}
	for _, id := range ids {
		trees[id] = e.a.pageTreeFor(t.Context(), testWS, id, true)
	}

	for id, tree := range trees {
		for _, list := range findNodes(tree, func(n sdui.Node) bool { return n.Type == "list" }) {
			items, _ := list.Props["items"].([]sdui.Item)
			clickable := slices.ContainsFunc(items, func(it sdui.Item) bool { return !it.Disabled && !it.Section })
			action, _ := list.Props["action"].(string)
			if clickable && action == "" && list.On[sdui.OnSelect].Do == "" {
				t.Errorf("list %q of %s has rows that send select and no action", list.ID, id)
			}
		}
	}
	assert.Contains(t, treeJSON(t, trees[howtoPage(b.ID)]), "waits until you switch it on")
	assert.Contains(t, treeJSON(t, trees[agentPage(ag.ID, b.ID)]), "team/dev.md")
}

func TestACallDuringADrawGetsADrawOfItsOwn(t *testing.T) {
	e := newScreenEnv(t)
	b := e.quietBoard()
	id := teamPage(b.ID)
	slot, gate := viewSlot(id), make(chan struct{})
	e.ui.mu.Lock()
	e.ui.gate = gate
	e.ui.mu.Unlock()
	var first, second sync.WaitGroup
	first.Go(func() { e.a.renderView(context.Background(), testWS, id) })
	testutil.Eventually(t, func() bool { return slices.Contains(e.ui.rendered(), slot) }, waitFor)

	gone, cancel := context.WithCancel(t.Context())
	cancel()
	e.a.renderView(gone, testWS, id)
	e.a.setForm(testWS, id, pageForm{Kind: formNewAgent})
	second.Go(func() { e.a.renderView(context.Background(), testWS, id) })
	close(gate)
	second.Wait()

	tree, _ := e.ui.tree(slot)
	assert.Contains(t, treeJSON(t, tree), "/form/name")
	first.Wait()
}

func TestAReadThatHangsDoesNotKeepThePage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newScreenEnv(t)
		b := e.quietBoard()
		c := e.card(b, "dev", "Add a login", time.Now())
		e.kv.hangLists()
		e.a.tl.cards.Clear()
		start := time.Now()

		e.a.renderView(context.Background(), testWS, cardPage(c.ID))

		assert.Equal(t, readTimeout, time.Since(start))
		tree, _ := e.ui.tree(viewSlot(cardPage(c.ID)))
		assert.Contains(t, treeJSON(t, tree), "Add a login")
	})
}
