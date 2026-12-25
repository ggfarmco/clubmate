package sdui

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/internal/kv"
	"clubmate/pkg/sdui"
)

const legacyRefused = "Its plugin sent a screen that could not be shown. The plugin log has the reason."

var legacyEnv = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}

const (
	awaitFirst = 2 * time.Second
	awaitLook  = 20 * time.Millisecond
)

type Adapter struct {
	store   *Store
	screens *ScreenStore
	legacy  legacyIndex
	kv      *kv.Store
	logger  *slog.Logger

	mu      sync.Mutex
	units   map[unitKey]*legacyUnit
	viewers map[string]viewerState
	backing sync.Mutex
	pairs   sync.Mutex
}

type unitKey struct {
	workspace, viewer string
}

type viewerState struct {
	pairing int64
	from    int64
}

type legacyUnit struct {
	unitKey

	mu      sync.Mutex
	holds   map[string]*legacyHold
	chosen  map[string]string
	dropped bool
}

type legacyHold struct {
	key     ScreenKey
	sub     *ScreenSub
	written legacyStamp
	shown   string
}

type legacyStamp struct {
	rev      int64
	selected string
}

func NewAdapter(store *Store, screens *ScreenStore, sections *Sections, routes *Routes, selections *kv.Store, logger *slog.Logger) *Adapter {
	a := &Adapter{
		store:   store,
		screens: screens,
		legacy:  indexLegacy(sections, routes),
		kv:      selections,
		logger:  logger,
		units:   map[unitKey]*legacyUnit{},
		viewers: map[string]viewerState{},
	}
	store.OnPut(a.slotPut)
	for slot := range a.legacy.bySlot {
		store.PerViewer(slot)
	}
	screens.OnChange(a.screenChanged)
	return a
}

func (a *Adapter) Active() bool {
	return len(a.legacy.bySlot) > 0
}

func (a *Adapter) Sync(workspaceID, viewer string) {
	if !a.Active() {
		a.store.DropViewer(workspaceID, viewer)
		return
	}
	u := a.unit(workspaceID, viewer)
	u.mu.Lock()
	defer u.mu.Unlock()
	a.reconcileLocked(context.Background(), u)
}

func (a *Adapter) ForgetViewer(ctx context.Context, viewer string, pairing int64) error {
	if viewer == "" {
		return nil
	}
	a.pairs.Lock()
	defer a.pairs.Unlock()
	a.mu.Lock()
	state := a.viewers[viewer]
	if pairing < state.pairing {
		a.mu.Unlock()
		return nil
	}
	state.from = max(state.from, pairing+1)
	a.viewers[viewer] = state
	a.mu.Unlock()
	a.clearChosen(viewer)
	defer a.clearChosen(viewer)
	if a.kv == nil {
		return nil
	}
	keys, err := a.kv.List(ctx, coreStorage, legacyPrefix)
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		if _, rest, ok := strings.Cut(strings.TrimPrefix(key, legacyPrefix), "/"); ok && strings.HasPrefix(rest, viewerSegment(viewer)) {
			errs = append(errs, a.kv.Delete(ctx, coreStorage, key))
		}
	}
	return errors.Join(errs...)
}

func (a *Adapter) PairViewer(viewer string, pairing int64) {
	a.pairs.Lock()
	defer a.pairs.Unlock()
	a.mu.Lock()
	state := a.viewers[viewer]
	state.pairing, state.from = max(state.pairing, pairing), max(state.from, pairing)
	a.viewers[viewer] = state
	a.mu.Unlock()
	for _, u := range a.unitsOf(func(key unitKey) bool { return key.viewer == viewer }) {
		u.mu.Lock()
		u.mu.Unlock()
	}
}

func (a *Adapter) clearChosen(viewer string) {
	for _, u := range a.unitsOf(func(key unitKey) bool { return key.viewer == viewer }) {
		u.mu.Lock()
		clear(u.chosen)
		u.mu.Unlock()
	}
}

func (a *Adapter) mayChoose(viewer string, pairing int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return viewer == "" || pairing >= a.viewers[viewer].from
}

func (a *Adapter) Await(ctx context.Context, workspaceID, viewer string, slots []string) {
	if viewer == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, awaitFirst)
	defer cancel()
	look := time.NewTicker(awaitLook)
	defer look.Stop()
	for a.pending(workspaceID, viewer, slots) {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
		}
	}
}

func (a *Adapter) pending(workspaceID, viewer string, slots []string) bool {
	if !a.store.Watched(workspaceID, viewer) {
		return false
	}
	u := a.unit(workspaceID, viewer)
	u.mu.Lock()
	defer u.mu.Unlock()
	return !u.dropped && slices.ContainsFunc(slots, func(slot string) bool {
		def, ok := a.legacy.bySlot[slot]
		if !ok || !def.legacyApplies(workspaceID, true) || a.brokenLocked(u, slot) || a.brokenLocked(u, def.Legacy.From) {
			return false
		}
		_, shown := a.store.View(workspaceID, slot, viewer)
		return !shown
	})
}

func (a *Adapter) brokenLocked(u *legacyUnit, slot string) bool {
	h := u.holds[slot]
	if h == nil {
		return false
	}
	content, ok := a.screens.content(h.key)
	return ok && (content.stale || content.failure != "")
}

func (a *Adapter) Drop(ctx context.Context, workspaceID string) {
	if !a.Active() {
		return
	}
	a.unit(workspaceID, "")
	for _, u := range a.unitsOf(func(key unitKey) bool { return key.workspace == workspaceID }) {
		u.mu.Lock()
		u.dropped = true
		u.releaseAll()
		u.mu.Unlock()
		a.mu.Lock()
		delete(a.units, u.unitKey)
		a.mu.Unlock()
	}
	if err := a.forgetChoices(ctx, workspaceID); err != nil {
		a.logger.Warn("forget legacy selections", "workspace", workspaceID, "err", err)
	}
}

func (a *Adapter) OpenSlot(workspaceID, slot, owner string, opts OpenOpts) *ScreenSub {
	opts.Owner, opts.Quiet = owner, true
	sub, _ := a.screens.Open(NewScreenKey(workspaceID, "", slot, nil), opts)
	a.follow(workspaceID, slot)
	return sub
}

func (a *Adapter) slotPut(view SlotView) {
	if view.Viewer == "" && a.screens.quiet(NewScreenKey(view.WorkspaceID, "", view.Slot, nil)) {
		a.follow(view.WorkspaceID, view.Slot)
	}
}

func (a *Adapter) follow(workspaceID, slot string) {
	a.backing.Lock()
	defer a.backing.Unlock()
	view, ok := a.store.View(workspaceID, slot, "")
	if !ok {
		return
	}
	key := NewScreenKey(workspaceID, "", slot, nil)
	err := a.screens.renderSlot(context.Background(), key, view.Owner, view.Tree)
	if errors.Is(err, ErrInvalidTree) {
		a.screens.Refuse(key)
		a.logger.Warn("slot cannot back a screen", "slot", slot, "owner", view.Owner, "err", err)
	}
}

func (a *Adapter) screenChanged(key ScreenKey) {
	def, ok := a.legacy.byRoute[key.Route]
	if !ok {
		return
	}
	for _, u := range a.unitsOf(func(of unitKey) bool { return of.workspace == key.Workspace }) {
		u.mu.Lock()
		if h := u.holds[def.Legacy.Slot]; h != nil && h.key == key {
			a.reconcileLocked(context.Background(), u)
		}
		u.mu.Unlock()
	}
}

func (a *Adapter) unitsOf(match func(unitKey) bool) []*legacyUnit {
	a.mu.Lock()
	defer a.mu.Unlock()
	var units []*legacyUnit
	for key, u := range a.units {
		if match(key) {
			units = append(units, u)
		}
	}
	return units
}

func (a *Adapter) unit(workspaceID, viewer string) *legacyUnit {
	key := unitKey{workspaceID, viewer}
	a.mu.Lock()
	defer a.mu.Unlock()
	if u := a.units[key]; u != nil {
		return u
	}
	u := &legacyUnit{unitKey: key, holds: map[string]*legacyHold{}, chosen: map[string]string{}}
	if a.store.isDropped(workspaceID) {
		u.dropped = true
		return u
	}
	a.units[key] = u
	return u
}

func (a *Adapter) reconcileLocked(ctx context.Context, u *legacyUnit) {
	if u.dropped {
		return
	}
	watched := a.store.Watched(u.workspace, u.viewer)
	if u.viewer != "" && !watched {
		u.releaseAll()
		a.store.DropViewer(u.workspace, u.viewer)
		return
	}
	for _, list := range a.legacy.lists {
		detail, paired := a.legacy.details[list.Legacy.Slot]
		if !list.legacyApplies(u.workspace, watched) {
			u.release(list.Legacy.Slot)
			if paired {
				u.release(detail.Legacy.Slot)
			}
			continue
		}
		h := a.holdLocked(u, list, nil)
		selected := map[string]string{}
		if paired {
			content, ok := a.screens.content(h.key)
			listed := ok && content.tree != nil
			row := ""
			if listed {
				row = a.selectedLocked(ctx, u, list.Legacy.Slot, detail, content)
				a.holdLocked(u, detail, detail.legacyParams(row))
			}
			a.writeLocked(ctx, u, detail, nil)
			if listed {
				if first := u.viewer != "" && h.shown == ""; !first && !a.detailShownLocked(u, detail) {
					row = h.shown
				}
				selected[detail.ID] = row
				h.shown = row
			}
		}
		a.writeLocked(ctx, u, list, selected)
	}
}

func (a *Adapter) detailShownLocked(u *legacyUnit, detail ScreenRoute) bool {
	h := u.holds[detail.Legacy.Slot]
	if h == nil {
		return true
	}
	content, ok := a.screens.content(h.key)
	return !ok || content.tree != nil || content.failure != "" || content.stale
}

func (a *Adapter) holdLocked(u *legacyUnit, def ScreenRoute, params sdui.Params) *legacyHold {
	key := NewScreenKey(u.workspace, def.ViewerOf(u.viewer), def.ID, params)
	old := u.holds[def.Legacy.Slot]
	if old != nil && old.key == key {
		return old
	}
	sub, _ := a.screens.Open(key, OpenOpts{Owner: def.Plugin, Env: legacyEnv})
	u.release(def.Legacy.Slot)
	h := &legacyHold{key: key, sub: sub}
	u.holds[def.Legacy.Slot] = h
	return h
}

func (a *Adapter) writeLocked(ctx context.Context, u *legacyUnit, def ScreenRoute, selected map[string]string) {
	h := u.holds[def.Legacy.Slot]
	if h == nil {
		return
	}
	content, ok := a.screens.content(h.key)
	if !ok {
		return
	}
	view := SlotView{WorkspaceID: u.workspace, Viewer: u.viewer, Slot: def.Legacy.Slot, Owner: def.Plugin}
	if content.stale {
		a.store.clearSlot(view)
		h.written = legacyStamp{}
		return
	}
	if content.tree == nil {
		if content.failure != "" {
			_, _ = a.store.refuse(ctx, view, errors.New(legacyRefused))
		}
		return
	}
	stamp := legacyStamp{rev: content.rev, selected: sdui.ParamsKey(selected)}
	if h.written == stamp {
		return
	}
	tree, err := Downlevel(content.tree, content.state, time.Now(), selected)
	if err != nil {
		a.logger.Error("downlevel screen", "route", def.ID, "err", err)
		return
	}
	view.Tree, view.index = tree, indexOrNil(tree)
	if _, err := a.store.put(ctx, view, 0); errors.Is(err, ErrViewerGone) {
		return
	} else if err != nil {
		a.logger.Warn("write legacy slot", "slot", view.Slot, "err", err)
		return
	}
	h.written = stamp
}

func (u *legacyUnit) release(slot string) {
	if h := u.holds[slot]; h != nil {
		h.sub.Close()
		delete(u.holds, slot)
	}
}

func (u *legacyUnit) releaseAll() {
	for slot := range u.holds {
		u.release(slot)
	}
}

func (s *ScreenStore) renderSlot(ctx context.Context, key ScreenKey, owner string, tree json.RawMessage) error {
	keyed, err := sdui.IndexSlot(tree)
	if err != nil {
		return errors.Join(ErrInvalidTree, err)
	}
	_, err = s.commit(ctx, key, owner, screenContent{tree: keyed})
	return err
}

func (s *ScreenStore) content(key ScreenKey) (screenContent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.instances[key]
	if in == nil {
		return screenContent{}, false
	}
	return in.screenContent, true
}

func (s *ScreenStore) quiet(key ScreenKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.instances[key]
	return in != nil && in.quiet
}

func (s *Store) clearSlot(of SlotView) {
	s.clear(func(key slotKey, view SlotView) bool { return key == of.key() && view.Owner == of.Owner })
}
