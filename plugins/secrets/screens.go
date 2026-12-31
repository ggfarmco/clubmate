package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	routeSettings    = "secrets.settings"
	routeEdit        = "secrets.edit"
	routeImport      = "secrets.import"
	routeRules       = "secrets.rules"
	routeProfile     = "secrets.profile"
	routeRecord      = "secrets.record"
	routeTrail       = "secrets.audit.list"
	routeTrailRecord = "secrets.audit.record"

	paramTab      = "tab"
	paramSecret   = "secret"
	paramSession  = "session"
	paramDecision = "decision"
	paramLimit    = "limit"
	paramNote     = "note"
	paramName     = "name"
	paramRequest  = "request"
	paramEnv      = "env"
	paramFile     = "file"
	paramProfile  = "profile"
	paramRecord   = "record"
	valueSeen     = "seen"

	drawEvery = time.Minute
	drawPause = time.Second
	drawWait  = 10 * time.Second
	readWait  = time.Second
	readRetry = 5 * time.Second
	readsKept = 32
	notesKept = 32
)

var (
	errNoObject = errors.New("invalid_params: the action does not name its object")
	errStale    = pluginsdk.WithReason(contract.ReasonStale, errors.New("it was changed in another place. Look at it again before you save"))
)

func (p *plugin) addRoutes(h *pluginsdk.Host) {
	for route, draw := range map[string]pluginsdk.ScreenFunc{
		routeSettings: p.settingsScreen, routeEdit: p.editScreen, routeImport: p.importScreen, routeRules: p.rulesScreen, routeProfile: p.profileScreen,
		routeRecord: p.recordScreen, routeTrail: p.trailScreen, routeTrailRecord: p.recordScreen,
	} {
		h.Route(route, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
			if err := p.waitReady(ctx); err != nil {
				return sdui.Screen{}, err
			}
			return draw(ctx, r)
		})
	}
	for route, actions := range p.actions() {
		for action, act := range actions {
			h.On(route, action, p.owned(act))
		}
	}
}

func (p *plugin) actions() map[string]map[string]pluginsdk.ActionFunc {
	return map[string]map[string]pluginsdk.ActionFunc{
		routeSettings: {
			actEdit: p.goTo(routeEdit), actRules: p.goTo(routeRules), actShow: p.showInAudit, actDelete: p.pressDelete,
			actDays: p.keepDays, actExport: p.exportFromPage,
			actAllowRefused: p.allowRefused, actDismiss: p.dismissRefused, actRemoveJob: p.removeJob, actAllowJob: p.allowFromForm,
		},
		routeEdit:    {actSave: p.pressSave, actDelete: p.pressDelete, actShow: p.showInAudit, actKeyWrite: p.exportFromForm},
		routeImport:  {actReadEnv: p.readEnv, actSaveEnv: p.saveEnv},
		routeRules:   {actSaveRules: p.pressRules},
		routeProfile: {actDeleteProfile: p.deleteProfile},
	}
}

// owned keeps a press for the owner on this computer, and shows what the action changed before the answer goes back.
func (p *plugin) owned(act pluginsdk.ActionFunc) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if err := p.waitReady(ctx); err != nil {
			return sdui.Result{}, err
		}
		if !ev.IsOwnerHere() {
			return sdui.Result{}, errUserOnly
		}
		res, err := act(ctx, ev)
		p.invalidate(ctx)
		if err != nil {
			return sdui.Result{}, pressError(err)
		}
		return res, nil
	}
}

func pressError(err error) error {
	return &pressFailed{text: sentence(err), err: err}
}

type pressFailed struct {
	text string
	err  error
}

func (e *pressFailed) Error() string { return e.text }

func (e *pressFailed) Unwrap() error { return e.err }

func (p *plugin) waitReady(ctx context.Context) error {
	select {
	case <-p.ready:
		return nil
	case <-ctx.Done():
		return errNotReady
	}
}

func pressed[T any](ev pluginsdk.UIEvent) (T, error) {
	var v T
	if json.Unmarshal(ev.Value, &v) != nil {
		return v, errNoObject
	}
	return v, nil
}

// nameOf is the secret that a press names: the value of a button, or the row of a menu.
func nameOf(ev pluginsdk.UIEvent) (string, error) {
	in, _ := pressed[nameArgs](ev)
	if in.Name == "" {
		in.Name = ev.Item
	}
	if in.Name == "" {
		return "", errNoObject
	}
	return in.Name, nil
}

func (p *plugin) stored(ctx context.Context, name string) (Secret, error) {
	s, ok, err := p.secret(ctx, name)
	if err == nil && !ok {
		err = pluginsdk.ErrGone
	}
	return s, err
}

func (p *plugin) goTo(route string) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		name, err := nameOf(ev)
		if err != nil {
			return sdui.Result{}, err
		}
		if _, err := p.stored(ctx, name); err != nil {
			return sdui.Result{}, err
		}
		return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: sdui.Params{paramName: name}}}}, nil
	}
}

func popped() sdui.Result { return sdui.Result{Nav: &sdui.Nav{Pop: true}} }

func replaced(route string, params sdui.Params) sdui.Result {
	return sdui.Result{Nav: &sdui.Nav{Replace: &sdui.NavTarget{Route: route, Params: params}}}
}

// event is a press with everything it needs in it, so it means the same in each window.
func event(action string, value map[string]any) sdui.Action {
	a := sdui.Event(action)
	a.Value = value
	return a
}

func showIf(n sdui.Node, expr string) sdui.Node {
	n.ShowIf = sdui.Expr(expr)
	return n
}

func bound(n sdui.Node, prop, expr string) sdui.Node {
	n.Bind = map[string]sdui.Expr{prop: sdui.Expr(expr)}
	return n
}

func field(id string) string { return "field('" + id + "')" }

func is(id, value string) string { return field(id) + " == '" + value + "'" }

func closeButton(label string) sdui.Node {
	return sdui.WithOn(sdui.WithVariant(sdui.Button("cancel", label, ""), sdui.VariantSecondary), sdui.OnTap, sdui.Action{Do: sdui.DoDismiss})
}

func submitButton(label string) sdui.Node {
	return sdui.WithShortcut(sdui.WithVariant(sdui.Button("submit", label, ""), sdui.VariantPrimary), saveKey)
}

func (p *plugin) drawLoop(ctx context.Context) {
	p.loadUses()
	t := time.NewTicker(drawEvery)
	defer t.Stop()
	for {
		p.invalidate(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(drawPause):
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-p.view.dirty:
		}
	}
}

func (p *plugin) redraw() {
	select {
	case p.view.dirty <- struct{}{}:
	default:
	}
}

func (p *plugin) invalidate(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, drawWait)
	defer cancel()
	for _, route := range []string{routeSettings, routeEdit, routeImport, routeRules, routeProfile, routeRecord} {
		logError("draw "+route, p.h.Invalidate(ctx, "", route, nil))
	}
	spaces, err := p.h.ListWorkspaces(ctx)
	logError("read the workspaces", err)
	for _, w := range spaces {
		for _, route := range []string{routeTrail, routeTrailRecord} {
			logError("draw "+route, p.h.Invalidate(ctx, w.ID, route, nil))
		}
	}
}

// reads keeps what the pages take from the disk or from a program: a drawing gets the last answer at once, and a new one is read behind it.
type reads[K comparable, V any] struct {
	fresh time.Duration

	mu     sync.Mutex
	items  map[K]*lastRead[V]
	change int
}

type lastRead[V any] struct {
	value  V
	err    error
	got    bool
	change int
	at     time.Time
	busy   chan struct{}
	late   bool
}

func (r *reads[K, V]) stale() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.change++
}

func (r *reads[K, V]) current(it *lastRead[V]) bool {
	age := time.Since(it.at)
	return it.got && it.change == r.change && (r.fresh == 0 || age < r.fresh) && (it.err == nil || age < readRetry)
}

// get says false while there is no answer yet; the page is drawn again when it comes.
func (r *reads[K, V]) get(p *plugin, key K, read func(ctx context.Context) (V, error)) (V, bool, error) {
	r.mu.Lock()
	it := r.items[key]
	if it == nil {
		if r.items == nil {
			r.items = map[K]*lastRead[V]{}
		}
		if len(r.items) >= readsKept {
			maps.DeleteFunc(r.items, func(_ K, old *lastRead[V]) bool { return old.busy == nil })
		}
		it = &lastRead[V]{}
		r.items[key] = it
	}
	if !r.current(it) && it.busy == nil {
		it.busy = make(chan struct{})
		go r.read(p, it, r.change, read)
	}
	busy := it.busy
	if !it.got && busy != nil {
		r.mu.Unlock()
		select {
		case <-busy:
		case <-time.After(readWait):
		}
		r.mu.Lock()
	}
	defer r.mu.Unlock()
	it.late = it.busy != nil
	return it.value, it.got, it.err
}

func (r *reads[K, V]) read(p *plugin, it *lastRead[V], change int, read func(ctx context.Context) (V, error)) {
	ctx, cancel := context.WithTimeout(p.bg, saveWait)
	defer cancel()
	value, err := read(ctx)
	r.mu.Lock()
	if err == nil {
		it.value = value
	}
	it.err, it.got, it.change, it.at = err, true, change, time.Now()
	close(it.busy)
	late := it.late
	it.busy, it.late = nil, false
	r.mu.Unlock()
	if late {
		p.invalidate(p.bg)
	}
}

// notes are the results of actions that a page shows after it: the address of the page names its note, so only the window that acted has it.
type notes struct {
	mu   sync.Mutex
	last int
	text map[string]string
}

func (n *notes) add(text string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.text == nil {
		n.text = map[string]string{}
	}
	n.last++
	delete(n.text, strconv.Itoa(n.last-notesKept))
	id := strconv.Itoa(n.last)
	n.text[id] = text
	return id
}

func (n *notes) get(id string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.text[id]
}
