package pluginsdk

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/sdui"
)

const (
	liveInterval = 50 * time.Millisecond
	liveRetryMax = 10 * time.Second
	liveExprs    = 1024
	maxReadBytes = sdui.MaxFrame
	smallFrame   = 16 << 10
	defaultRows  = 50
	maxRows      = 200
)

type RowsRequest struct {
	ScreenRequest
	List string
	sdui.RowsAsk
}

type Rows struct {
	Rows       []sdui.Node
	Start, End bool
}

type RowsFunc func(ctx context.Context, r RowsRequest) (Rows, error)

type Blob struct {
	Path string
	Type string
}

type BlobFunc func(ctx context.Context, r ScreenRequest, ref string) (Blob, error)

type live struct {
	epoch string
	rev   atomic.Int64
	exprs *sdui.ParseCache

	mu    sync.Mutex
	rows  map[string]RowsFunc
	blobs map[string]BlobFunc
	open  map[screenRef]*liveScreen
	views map[string]*liveView
}

type liveScreen struct {
	req   ScreenRequest
	views []*liveView
	named []namedRows
	dirty bool
	timer *time.Timer
	due   time.Time
	pause time.Duration

	work  sync.Mutex
	drawn drawnScreen
	last  time.Time
}

type drawnScreen struct {
	sdui.LiveScreen
	state map[string]sdui.StateDef
	sum   [sha256.Size]byte
}

type namedRows struct {
	list          string
	changed, gone []string
}

type liveView struct {
	id     string
	screen *liveScreen
	ref    screenRef
	sees   sdui.View
	shown  *sdui.Live
	rev    int64
}

func newLive() *live {
	return &live{epoch: id.New("ep"), exprs: sdui.NewParseCache(liveExprs), rows: map[string]RowsFunc{}, blobs: map[string]BlobFunc{}, open: map[screenRef]*liveScreen{}, views: map[string]*liveView{}}
}

func (h *Host) Rows(route string, fn RowsFunc) {
	l := h.screens.live
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rows[route] = fn
}

func (h *Host) Blob(route string, fn BlobFunc) {
	l := h.screens.live
	l.mu.Lock()
	defer l.mu.Unlock()
	l.blobs[route] = fn
}

func (h *Host) RowsChanged(ctx context.Context, workspaceID, route string, params sdui.Params, list string, changed, gone []string) {
	h.refreshLive(ctx, workspaceID, route, params, func(sc *liveScreen) {
		sc.named = append(sc.named, namedRows{list: list, changed: changed, gone: gone})
	})
}

func (h *Host) refreshLive(ctx context.Context, workspaceID, route string, params sdui.Params, note func(*liveScreen)) {
	l, key := h.screens.live, sdui.ParamsKey(params)
	var hit []*liveScreen
	l.mu.Lock()
	for ref, sc := range l.open {
		if ref.route == route && ref.workspace == workspaceID && (params == nil || ref.params == key) {
			sc.dirty = true
			note(sc)
			hit = append(hit, sc)
		}
	}
	l.mu.Unlock()
	now := ctx.Value(revsKey{}) != nil
	for _, sc := range hit {
		if now {
			h.drawLive(ctx, sc)
		} else {
			h.scheduleLive(sc, liveInterval)
		}
	}
}

func (h *Host) scheduleLive(sc *liveScreen, wait time.Duration) {
	l := h.screens.live
	l.mu.Lock()
	defer l.mu.Unlock()
	due := sc.last.Add(wait)
	if sc.timer != nil {
		if !due.Before(sc.due) {
			return
		}
		sc.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(max(0, time.Until(due)), func() {
		l.mu.Lock()
		if sc.timer == timer {
			sc.timer = nil
		}
		l.mu.Unlock()
		h.drawLive(h.screens.ctx, sc)
	})
	sc.timer, sc.due = timer, due
}

func (h *Host) drawLive(ctx context.Context, sc *liveScreen) {
	sc.work.Lock()
	defer sc.work.Unlock()
	if err := h.drawLocked(ctx, sc); err != nil {
		fmt.Fprintf(os.Stderr, "plugin: render screen %s: %v\n", sc.req.Route, err)
	}
}

func (h *Host) drawLocked(ctx context.Context, sc *liveScreen) error {
	l := h.screens.live
	l.mu.Lock()
	if !sc.dirty {
		l.mu.Unlock()
		return nil
	}
	named, views, req := sc.named, slices.Clone(sc.views), sc.req
	sc.dirty, sc.named, sc.last = false, nil, time.Now()
	l.mu.Unlock()
	if len(views) == 0 {
		return nil
	}
	drawn, err := h.draw(ctx, req, sc.drawn)
	if err != nil {
		if ReasonOf(err) != contract.ReasonGone {
			l.mu.Lock()
			sc.dirty, sc.named = true, append(named, sc.named...)
			sc.pause = min(max(2*sc.pause, liveInterval), liveRetryMax)
			pause := sc.pause
			l.mu.Unlock()
			h.scheduleLive(sc, pause)
			return err
		}
		sc.drawn = drawnScreen{}
		for _, v := range views {
			if v.shown != nil {
				v.shown = nil
				h.sendFrame(ctx, sdui.ViewFrame{View: v.id, Epoch: l.epoch, Base: v.rev, Rev: v.rev, Reset: true})
			}
		}
		return err
	}
	sc.drawn, sc.pause = drawn, 0
	h.sendChanges(ctx, sc, views, named)
	return nil
}

func (h *Host) draw(ctx context.Context, req ScreenRequest, last drawnScreen) (drawnScreen, error) {
	find := func() ScreenFunc {
		h.screens.mu.Lock()
		defer h.screens.mu.Unlock()
		return h.screens.funcs[req.Route]
	}
	fn := find()
	if fn == nil {
		h.screens.started(ctx)
		fn = find()
	}
	if fn == nil {
		return last, fmt.Errorf("screen %s: %w", req.Route, ErrNotBuilt)
	}
	if err := h.screens.admitsScreen(ctx, req); err != nil {
		return last, err
	}
	screen, err := fn(req.as(withoutRecorder(ctx)), req)
	if err != nil {
		return last, err
	}
	raw, err := sdui.CompileScreen(screen, sdui.AnyRoute, h.screens.live.exprs)
	if err != nil {
		return last, fmt.Errorf("check screen %s: %w", req.Route, err)
	}
	sum := sha256.Sum256(raw)
	if last.Tree != nil && sum == last.sum {
		last.state = screen.State
		return last, nil
	}
	read, err := sdui.ReadLive(raw)
	if err != nil {
		return last, fmt.Errorf("check screen %s: %w", req.Route, err)
	}
	return drawnScreen{LiveScreen: read, state: screen.State, sum: sum}, nil
}

type change struct {
	next  *sdui.Live
	ops   json.RawMessage
	marks json.RawMessage
	reset bool
}

func (h *Host) sendChanges(ctx context.Context, sc *liveScreen, views []*liveView, named []namedRows) {
	type step struct {
		from *sdui.Live
		tree *sdui.Keyed
	}
	l, made := h.screens.live, map[step]change{}
	for _, v := range views {
		if v.shown == nil {
			continue
		}
		key := step{from: v.shown, tree: v.sees.Of(sc.drawn.Tree)}
		c, ok := made[key]
		if !ok {
			var err error
			if c, err = changeOf(sc.drawn.Show(key.tree, v.shown), v.shown, named); err != nil {
				fmt.Fprintln(os.Stderr, "plugin: encode screen frame:", err)
				c.reset = true
			}
			made[key] = c
		}
		v.shown = c.next
		if len(c.ops) == 0 && !c.reset {
			continue
		}
		base := v.rev
		v.rev = l.rev.Add(1)
		h.sendFrame(ctx, sdui.ViewFrame{View: v.id, Epoch: l.epoch, Base: base, Rev: v.rev, Ops: c.ops, Marks: c.marks, Reset: c.reset})
	}
}

func changeOf(next, shown *sdui.Live, named []namedRows) (change, error) {
	c := change{next: next}
	ops, marks := next.Since(shown)
	for _, n := range named {
		ops = append(ops, next.Named(n.list, n.changed, n.gone)...)
	}
	if len(ops) == 0 {
		return c, nil
	}
	var err error
	if c.ops, err = json.Marshal(ops); err != nil {
		return c, err
	}
	if len(c.ops) > min(sdui.MaxFrame, max(next.Size(), smallFrame)) {
		c.ops, c.reset = nil, true
		return c, nil
	}
	c.marks, err = json.Marshal(marks)
	return c, err
}

func (h *Host) sendFrame(ctx context.Context, f sdui.ViewFrame) {
	if err := h.conn.Notify(context.WithoutCancel(ctx), sdui.MethodViewFrame, f); err != nil {
		fmt.Fprintln(os.Stderr, "plugin: send screen frame:", err)
	}
}

// join puts a view on its screen. Somebody who opens a perPerson screen with other rights than it was drawn with makes it draw again.
func (l *live) join(p sdui.ViewOpen, by *Subject) {
	ref := placeOf(p.ScreenAt)
	l.mu.Lock()
	defer l.mu.Unlock()
	sc := l.open[ref]
	if sc != nil && by != nil && !sameRights(sc.req.by, by) {
		sc.req.by, sc.dirty = by, true
	}
	if l.views[p.View] != nil {
		return
	}
	if sc == nil {
		sc = &liveScreen{req: requestAt(p.ScreenAt, by), dirty: true}
		sc.req.Gen = l.rev.Add(1)
		l.open[ref] = sc
	}
	v := &liveView{id: p.View, screen: sc, ref: ref, sees: p.For}
	sc.views = append(sc.views, v)
	l.views[p.View] = v
}

func requestAt(at sdui.ScreenAt, by *Subject) ScreenRequest {
	return ScreenRequest{WorkspaceID: at.Workspace, Route: at.Route, Params: at.Params, Person: at.Person, by: by}
}

func (l *live) request(sc *liveScreen) ScreenRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return sc.req
}

func (rt *runtime) leaveView(ctx context.Context, req *jsonrpc2.Request) {
	var p sdui.ViewRef
	if err := decode(req, &p); err != nil {
		fmt.Fprintln(os.Stderr, "plugin: bad", req.Method+":", err)
		return
	}
	l := rt.screens.live
	l.mu.Lock()
	v := l.views[p.View]
	if v == nil {
		l.mu.Unlock()
		return
	}
	delete(l.views, p.View)
	v.screen.views = slices.DeleteFunc(v.screen.views, func(o *liveView) bool { return o == v })
	last := len(v.screen.views) == 0
	if last {
		delete(l.open, v.ref)
	}
	sc := v.screen
	l.mu.Unlock()
	if last {
		go rt.screens.closeOpen(ctx, sc)
	}
}

// closeOpen waits for a draw that runs: its ScreenFunc may keep state for this opening, and the closer must see it to drop it.
// A screen with no view is not drawn again.
func (s *screens) closeOpen(ctx context.Context, sc *liveScreen) {
	sc.work.Lock()
	req := s.live.request(sc)
	sc.work.Unlock()
	s.closeLive(ctx, req)
}

func (s *screens) closeLive(ctx context.Context, req ScreenRequest) {
	s.mu.Lock()
	fn := s.closers[req.Route]
	s.mu.Unlock()
	if fn != nil {
		fn(req.as(ctx), req)
	}
}

func (l *live) view(name string) (*liveView, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	v := l.views[name]
	if v == nil {
		return nil, WithReason(contract.ReasonNotOpen, errors.New("the screen is not open"))
	}
	return v, nil
}

func (h *Host) openView(ctx context.Context, p sdui.ViewOpen) (sdui.ViewOpened, error) {
	l := h.screens.live
	v, err := l.view(p.View)
	if err != nil {
		return sdui.ViewOpened{}, err
	}
	sc := v.screen
	sc.work.Lock()
	defer sc.work.Unlock()
	if sc.drawn.Tree == nil {
		l.mu.Lock()
		sc.dirty = true
		l.mu.Unlock()
	}
	if err := h.drawLocked(ctx, sc); err != nil {
		return sdui.ViewOpened{}, err
	}
	if sc.drawn.Tree == nil {
		return sdui.ViewOpened{}, WithReason(contract.ReasonNotOpen, errors.New("the screen was closed"))
	}
	if v.shown == nil {
		v.shown, v.rev = l.twin(sc, v), l.rev.Add(1)
	}
	out := sdui.ViewOpened{Epoch: l.epoch, Rev: v.rev}
	ops, marks, resumed := resume(v.shown, p.Have)
	if resumed {
		out.Ops = ops
	} else {
		out.Reset = v.shown.JSON()
	}
	if !resumed || len(ops) > 0 {
		out.Marks = &marks
	}
	h.screens.opened(ctx, l.request(sc), v.sees)
	return out, nil
}

func (l *live) twin(sc *liveScreen, v *liveView) *sdui.Live {
	tree := v.sees.Of(sc.drawn.Tree)
	l.mu.Lock()
	views := slices.Clone(sc.views)
	l.mu.Unlock()
	for _, o := range views {
		if o.shown != nil && o.shown.Tree == tree {
			return o.shown
		}
	}
	return sc.drawn.Show(tree, nil)
}

func resume(shown *sdui.Live, have *sdui.ScreenHave) ([]sdui.Op, sdui.Marks, bool) {
	marks := shown.Marks()
	ops, ok := shown.Resume(have)
	if !ok || len(ops) == 0 {
		return nil, marks, ok
	}
	raw, err := json.Marshal(ops)
	if err != nil || len(raw) > shown.Size() {
		return nil, marks, false
	}
	return ops, marks, true
}

func (h *Host) readView(ctx context.Context, p sdui.ViewRead) (sdui.ViewAnswer, error) {
	l := h.screens.live
	drawn, err := h.peek(ctx, p.ScreenAt)
	if err != nil {
		return sdui.ViewAnswer{}, err
	}
	shown := drawn.For(p.For, nil)
	out := sdui.ViewAnswer{Rev: l.rev.Add(1)}
	ops, marks, resumed := resume(shown, p.Have)
	if resumed && len(ops) == 0 {
		out.Same = true
		return out, nil
	}
	out.Marks = &marks
	if resumed {
		out.Ops = ops
	} else {
		out.Reset = shown.JSON()
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return sdui.ViewAnswer{}, err
	}
	if len(raw) > maxReadBytes {
		return sdui.ViewAnswer{Rev: out.Rev, Large: true}, nil
	}
	return out, nil
}

// peek takes the open screen when it was drawn with the rights of the one who asks, and else draws one for this call only.
func (h *Host) peek(ctx context.Context, at sdui.ScreenAt) (drawnScreen, error) {
	l, by := h.screens.live, personOf(ctx, at)
	if sc := l.at(at); sc != nil && sameRights(l.request(sc).by, by) {
		sc.work.Lock()
		defer sc.work.Unlock()
		if err := h.drawLocked(ctx, sc); err != nil || sc.drawn.Tree != nil {
			return sc.drawn, err
		}
	}
	req := requestAt(at, by)
	drawn, err := h.draw(ctx, req, drawnScreen{})
	if h.screens.live.at(at) == nil {
		h.screens.closeLive(ctx, req)
	}
	return drawn, err
}

func (l *live) at(at sdui.ScreenAt) *liveScreen {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.open[placeOf(at)]
}

func placeOf(at sdui.ScreenAt) screenRef {
	return screenRef{workspace: at.Workspace, route: at.Route, params: sdui.ParamsKey(at.Params), person: at.Person}
}

func (h *Host) viewAction(ctx context.Context, p sdui.ViewAction) (sdui.ViewActionFound, error) {
	out := sdui.ViewActionFound{Open: h.screens.live.at(p.ScreenAt) != nil}
	if p.Whole && !out.Open {
		return out, nil
	}
	drawn, err := h.peek(ctx, p.ScreenAt)
	if err != nil {
		return out, err
	}
	out.Rights, out.Found = drawn.Tree.Action(p.Node, p.Action)
	if p.Whole {
		out.Tree = drawn.Tree.JSON()
		return out, nil
	}
	if out.Found || p.Item == "" {
		return out, nil
	}
	for _, list := range drawn.Tree.TailLists() {
		rows, _, err := h.askRows(ctx, requestAt(p.ScreenAt, personOf(ctx, p.ScreenAt)), drawn.state, list, sdui.RowsAsk{IDs: []string{p.Item}})
		if err != nil {
			return out, err
		}
		if rows.Tree == nil {
			continue
		}
		if rights, ok := rows.Tree.Action(p.Node, p.Action); ok {
			out.Rights, out.Found = append(rights, drawn.Tree.Rights(list)...), true
			return out, nil
		}
	}
	return out, nil
}

func (h *Host) askRows(ctx context.Context, req ScreenRequest, state map[string]sdui.StateDef, list string, ask sdui.RowsAsk) (sdui.LiveScreen, Rows, error) {
	l := h.screens.live
	l.mu.Lock()
	fn := l.rows[req.Route]
	l.mu.Unlock()
	if fn == nil {
		return sdui.LiveScreen{}, Rows{}, nil
	}
	found, err := fn(req.as(ctx), RowsRequest{ScreenRequest: req, List: list, RowsAsk: ask})
	if err != nil || len(found.Rows) == 0 {
		return sdui.LiveScreen{}, found, err
	}
	rows, err := sdui.CompileRows(state, found.Rows, l.exprs)
	return rows, found, err
}

func (h *Host) viewRows(ctx context.Context, p sdui.ViewRows) (sdui.RowsPage, error) {
	l := h.screens.live
	v, err := l.view(p.View)
	if err != nil {
		return sdui.RowsPage{}, err
	}
	p.Count = min(max(p.Count, 0), maxRows)
	if p.Count == 0 {
		p.Count = defaultRows
	}
	v.screen.work.Lock()
	shown, rev, state := v.shown, v.rev, v.screen.drawn.state
	v.screen.work.Unlock()
	if shown == nil {
		return sdui.RowsPage{}, WithReason(contract.ReasonNotOpen, errors.New("the screen is not open"))
	}
	found, ok := shown.Rows(p.List, p.RowsAsk)
	if !ok {
		return sdui.RowsPage{}, WithReason(contract.ReasonStale, fmt.Errorf("the screen has no list %q", p.List))
	}
	if found.Outside {
		ask := p.RowsAsk
		if len(ask.IDs) > 0 {
			ask.IDs = found.Missing
		}
		older, page, err := h.askRows(ctx, l.request(v.screen), state, p.List, ask)
		if err != nil {
			return sdui.RowsPage{}, fmt.Errorf("rows of %s: %w", p.List, err)
		}
		found = found.With(older, v.sees, page.Start, page.End)
	}
	return found.Page(rev, p)
}

// asker is the person that the core adds to a call about a perPerson screen. Their rights are those at the place of the screen.
type asker struct {
	By *Subject `json:"by"`
}

// personOf is the person for whom a perPerson screen is drawn, and nobody for a shared screen.
func personOf(ctx context.Context, at sdui.ScreenAt) *Subject {
	if at.Person == "" {
		return nil
	}
	return passedBy(ctx)
}

func (rt *runtime) liveRequest(ctx context.Context, h *Host, req *jsonrpc2.Request) (any, error) {
	var who asker
	if err := decode(req, &who); err != nil {
		return nil, err
	}
	if who.By != nil {
		ctx = WithSubject(ctx, *who.By)
	}
	switch req.Method {
	case sdui.MethodViewOpen:
		return ask(ctx, req, h.openView)
	case sdui.MethodViewRead:
		return ask(ctx, req, h.readView)
	case sdui.MethodViewRows:
		return ask(ctx, req, h.viewRows)
	case sdui.MethodViewAction:
		return ask(ctx, req, h.viewAction)
	case sdui.MethodViewBlob:
		return ask(ctx, req, h.viewBlob)
	}
	return nil, methodNotFound(req.Method)
}

func ask[P, R any](ctx context.Context, req *jsonrpc2.Request, fn func(context.Context, P) (R, error)) (any, error) {
	var p P
	if err := decode(req, &p); err != nil {
		return nil, err
	}
	return fn(ctx, p)
}

func (h *Host) viewBlob(ctx context.Context, p sdui.ViewBlob) (sdui.ViewBlobFound, error) {
	l := h.screens.live
	v, err := l.view(p.View)
	if err != nil {
		return sdui.ViewBlobFound{}, err
	}
	l.mu.Lock()
	fn := l.blobs[v.ref.route]
	l.mu.Unlock()
	if fn == nil {
		return sdui.ViewBlobFound{}, ErrGone
	}
	screen := l.request(v.screen)
	if err := h.screens.admitsScreen(ctx, screen); err != nil {
		return sdui.ViewBlobFound{}, err
	}
	blob, err := fn(screen.as(ctx), screen, p.Ref)
	return sdui.ViewBlobFound{Path: blob.Path, Type: blob.Type}, err
}

func (h *Host) Uploaded(ctx context.Context, by Subject, ref string) (string, error) {
	var out contract.BlobFound
	err := h.Call(ctx, "ui.blob.find", contract.BlobFindParams{Ref: ref, Person: by.Person, Device: by.Device}, &out)
	return out.Path, err
}
