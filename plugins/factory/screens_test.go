package main

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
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

func (e *screenEnv) allPages() []sdui.Node {
	b := e.board()
	c, _ := e.a.waitAtGate(e.t, b)
	gate := gatePage(b.ID, c.Step, c.ID)
	e.a.setForm(testWS, gate, pageForm{Kind: formAsk})
	_, err := e.a.store.mutateBoard(e.t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Ends = endsPR; return nil })
	require.NoError(e.t, err)
	last := e.a.testCard(e.t, b, "security", stateWorking)
	last, _, err = e.a.advance(e.t.Context(), testWS, last.ID, "merge", devAgent, "")
	require.NoError(e.t, err)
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
	for _, id := range []string{pageNeeds, boardPage(b.ID), card, gate, gatePage(b.ID, last.Step, last.ID), profile, team, newAgentPage(b.ID, "qa"), rolePage(b.ID, "qa"), howto, mergeFormPage(b.ID), rulePage(b.ID), journal, pageIdea, pageMine, pageMorning} {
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

func TestPagesPassTheCatalog(t *testing.T) {
	e := newScreenEnv(t)
	for _, page := range e.allPages() {
		assert.NoError(t, internalsdui.Validate(page.ForSlot()))
		assert.Empty(t, findNodes(page, func(n sdui.Node) bool { return n.Type == "sheet" }))
	}
	_, err := internalsdui.CompileScreen(sdui.Screen{Tree: e.a.homeTree(testWS)}, nil, nil)
	assert.NoError(t, err)
}
