package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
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

func (f *fakeUI) ShowPlace(_ context.Context, _, route string, params sdui.Params) error {
	return f.Focus(context.Background(), "", "", route+"?"+sdui.ParamsKey(params))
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

// cardScreens are the screens of one card with each form that it can open, on the Mac and on the phone.
func (e *screenEnv) cardScreens(c Card) []sdui.Screen {
	out := []sdui.Screen{}
	for _, view := range []string{"", kindDetails, kindTimeline, kindSteps, kindText} {
		out = append(out, readCardForm(e.t, e.a, screenCard, sdui.Params{paramCard: c.ID, paramView: view}))
	}
	for _, kind := range []string{formAsk, formBack, formDiscuss, formMove, formEdit, formWait, formWaits, formAttach, formReview} {
		out = append(out, readCardForm(e.t, e.a, screenCard, formParams(cardPage(c.ID), c.ID, "", kind)))
	}
	return out
}

func (e *screenEnv) allPages() []sdui.Node {
	b := e.board()
	c, _ := e.a.waitAtGate(e.t, b)
	talk, _ := e.a.waitAtGate(e.t, b)
	args := discussArgs{Card: talk.ID}
	reply, err := discussCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	cmd := agentCmd(nil)
	cmd.Caller = "agt_" + reply.(discussReply).Run
	_, err = discussResultCommand(e.a, e.t.Context(), cmd, discussResultArgs{Note: "Keep the phone field, make it optional.", Next: nextApprove})
	require.NoError(e.t, err)
	last := e.a.testCard(e.t, b, "security", stateWorking)
	last, _, err = e.a.advance(e.t.Context(), testWS, last.ID, "merge", devAgent, "")
	require.NoError(e.t, err)
	work := e.a.testCard(e.t, b, "dev", stateWorking)
	_, err = e.a.store.mutateCard(e.t.Context(), testWS, work.ID, func(l *Card) error {
		l.After = []CardWait{{Card: c.ID, No: c.Number, Step: l.Step, By: userLocal, Why: "It needs the table."}}
		return nil
	})
	require.NoError(e.t, err)
	stuck := e.a.testCard(e.t, b, "dev", stateBlocked)
	var out []sdui.Node
	for _, card := range []Card{c, talk, last, work, stuck} {
		for _, sc := range e.cardScreens(card) {
			out = append(out, sc.Tree)
		}
	}
	return append(out, readCardForm(e.t, e.a, screenNeeds, nil).Tree)
}

func TestPagesPassTheCatalog(t *testing.T) {
	e := newScreenEnv(t)
	for _, page := range e.allPages() {
		assert.Empty(t, findNodes(page, func(n sdui.Node) bool { return n.Type == "sheet" }))
	}
	board := sdui.Params{paramBoard: e.a.store.boards(testWS)[0].ID}
	routes := map[string]pluginsdk.ScreenFunc{routeHome: e.a.homeScreen, screenIdea: e.a.ideaScreen}
	for route, page := range livePages() {
		routes[route] = func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
			return e.a.liveScreen(ctx, route, page, r)
		}
	}
	for route, draw := range routes {
		for _, more := range []sdui.Params{nil, {formFilter: "1"}, {paramView: viewSpend}, {paramSaid: "Export\nDone."}} {
			params := maps.Clone(board)
			maps.Copy(params, more)
			screen, err := draw(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: route, Params: params})
			require.NoError(t, err)
			_, err = internalsdui.CompileScreen(screen, nil, nil)
			assert.NoError(t, err, "%s %v", route, params)
		}
	}
}

const (
	bigForward = "s1→s2 s7 · s2→s3 o1 o2 o3 o4 o5 · s3→s4 · s4→s5 · s5→s6 · s6→s7 · s7→s8 · s8→s9 s11 · s9→s10 x1 · s10→s11 · s11→s12 · s12→s13 · s13→s14 · s14→done · o1→s3 o2 o3 o4 o5 s6 s10 · o2→s3 o3 o4 o5 s6 s10 · o3→s3 o4 o5 s6 s10 · o4→s3 o5 s6 s10 · o5→s3 s6 s10 · x1→s10"
	bigBack    = "s2→s1 · s3→s2 s1 · s4→s3 s1 · s5→s3 s1 · s6→s3 s2 s1 o1 o2 o3 o4 o5 · s7→s3 s2 s1 · s8→s7 s2 s1 · s9→s7 s1 · s10→s7 s3 s2 s1 o1 o2 o3 o4 o5 · s11→s7 s2 s1 · s12→s3 · s13→s7 · s14→s13 · o1→s1 · o2→s1 · o3→s1 · o4→s1 · o5→s1 · x1→s7 s2 s1"
)

func routeBoard(steps []string, forward, back string) Board {
	b := developmentBoard()
	b.Title, b.Template, b.Steps, b.Moves = "Bike rental", "", nil, nil
	for _, id := range steps {
		s := Step{ID: id, Title: "Step " + id, Role: "developer", Column: columnProgress}
		if id == "done" {
			s.Role, s.Column = "", columnDone
		}
		b.Steps = append(b.Steps, s)
	}
	for i, text := range []string{forward, back} {
		for line := range strings.SplitSeq(text, " · ") {
			from, to, _ := strings.Cut(line, "→")
			for _, t := range strings.Fields(to) {
				b.Moves = append(b.Moves, Move{From: from, To: t, Back: i == 1, Cap: 15 * i})
			}
		}
	}
	return b
}

func largestBoard() Board {
	var steps, forward, back []string
	step := func(i int) string { return fmt.Sprintf("m%d", i) }
	for i := range maxSteps {
		steps = append(steps, step(i))
	}
	for i := range 39 {
		forward = append(forward, step(i)+"→"+step(i+1))
	}
	for i := 40; i < maxSteps; i++ {
		forward = append(forward, step(i-40)+"→"+step(i), step(i)+"→"+step(i-38))
	}
	for i := 0; len(forward)+len(back) < maxMoves; i++ {
		from, to := i%maxSteps, i/maxSteps
		if move := step(from) + "→" + step(to); from > to && !slices.Contains(forward, move) {
			back = append(back, move)
		}
	}
	return routeBoard(steps, strings.Join(forward, " · "), strings.Join(back, " · "))
}

func TestTheLargestBoardIsDrawnWithAllItsMoves(t *testing.T) {
	big := routeBoard(strings.Fields("s1 s2 s3 s4 s5 s6 s7 s8 s9 s10 s11 s12 s13 s14 o1 o2 o3 o4 o5 x1 done"), bigForward, bigBack)
	for _, board := range []Board{big, largestBoard()} {
		assert.NoError(t, checkBoard(board))
		e := newScreenEnv(t)
		b, err := e.a.store.addBoard(t.Context(), testWS, board, Editor{By: userLocal})
		assert.NoError(t, err)
		want := map[string]int{}
		for _, m := range b.Moves {
			want[fmt.Sprint(m.From, m.To, m.Back)] = 2
			if m.To == "done" {
				want[fmt.Sprint(m.From, m.To, m.Back)] = 1
			}
		}
		page := readRoom(t, e.a, screenWorkflow, sdui.Params{paramBoard: b.ID, paramForm: formPicture}).Tree.Children[0]
		got := map[string]int{}
		for _, n := range findNodes(page, func(n sdui.Node) bool { return n.Type == "graph" }) {
			nodes, _ := n.Props["nodes"].([]sdui.GraphNode)
			for _, step := range nodes {
				for _, g := range step.Pick.Groups {
					for _, ref := range g.Steps {
						from, to := step.ID, strings.ToLower(cmp.Or(ref.ID, strings.TrimPrefix(ref.Label, "Step ")))
						if g.Kind == sdui.MovesFrom || g.Kind == sdui.MovesReturns {
							from, to = to, from
						}
						got[fmt.Sprint(from, to, g.Kind == sdui.MovesBack || g.Kind == sdui.MovesReturns)]++
					}
				}
			}
		}
		assert.Equal(t, want, got)
	}
}

func TestThePathLeavesAGateWhereAnApprovalSendsTheCard(t *testing.T) {
	b := routeBoard(strings.Fields("s1 s2 s3 s4 done"), "s1→s2 · s2→done s3 · s3→s4 · s4→done", "s3→s1")
	assert.Equal(t, []string{"s1", "s2", "s3", "s4"}, workflowOf(b).Main)
	b.Steps[1].Gate = &Gate{Decider: userLocal}
	w := workflowOf(b)
	assert.Equal(t, []string{"s1", "s2"}, w.Main)
	assert.Equal(t, "goes on to Step done, also to Step s3", w.waysOn("s2", w.alsoText(w.More["s2"])))
}

func TestWorkflowCountsTheMovesOfANewStepInItsRow(t *testing.T) {
	old := routeBoard(strings.Fields("s1 s2 s3 done"), "s1→s2 · s2→s3 · s3→done", "s2→s1")
	next := routeBoard(strings.Fields("s1 n1 s2 done"), "s1→n1 · n1→s2 · s2→done", "s2→s1 · n1→s1")
	next.Source = map[string]Source{"n1": {Kind: sourceAssumption}, "n1>s2": {Kind: sourceAssumption}, "s1>n1": {Kind: sourceAssumption}, "n1>s1": {Kind: sourceWords, Words: "it may go back"}}
	all := boardChanges(old, next, func(a Address) string { return string(a) })
	assert.Equal(t, []string{
		"Step added: Step n1, with 2 moves · role Developer · column In progress",
		"Step removed: Step s3, with 2 moves · role Developer · column In progress",
		"Move added: Step s2 → Step done",
		"Move added: Step n1 → Step s1 · back move · at most 15 times",
		"Move removed: Step s1 → Step s2",
		"Main way on from Step s1: Step s2 → Step n1",
		"Main way on from Step s2: Step s3 → Step done",
	}, changeTexts(foldStepMoves(old, next, all)))
}
