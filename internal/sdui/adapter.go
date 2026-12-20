package sdui

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"clubmate/internal/kv"
	"clubmate/pkg/sdui"
)

const legacyRefused = "Its plugin sent a screen that could not be shown. The plugin log has the reason."

var legacyEnv = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}

type Adapter struct {
	store   *Store
	screens *ScreenStore
	legacy  legacyIndex
	kv      *kv.Store
	logger  *slog.Logger

	mu      sync.Mutex
	units   map[string]*legacyUnit
	backing sync.Mutex
}

type legacyUnit struct {
	workspace string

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
		units:   map[string]*legacyUnit{},
	}
	store.OnPut(a.slotPut)
	store.OnWatch(a.Sync)
	screens.OnChange(a.screenChanged)
	return a
}

func (a *Adapter) Active() bool {
	return len(a.legacy.bySlot) > 0
}

func (a *Adapter) Sync(workspaceID string) {
	if !a.Active() {
		return
	}
	u := a.unit(workspaceID)
	u.mu.Lock()
	defer u.mu.Unlock()
	a.reconcileLocked(context.Background(), u)
}

func (a *Adapter) Drop(ctx context.Context, workspaceID string) {
	if !a.Active() {
		return
	}
	u := a.unit(workspaceID)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.dropped = true
	for slot := range u.holds {
		u.release(slot)
	}
	if err := a.forgetChoices(ctx, workspaceID); err != nil {
		a.logger.Warn("forget legacy selections", "workspace", workspaceID, "err", err)
	}
	a.mu.Lock()
	delete(a.units, workspaceID)
	a.mu.Unlock()
}

func (a *Adapter) OpenSlot(workspaceID, slot, owner string, opts OpenOpts) *ScreenSub {
	opts.Owner, opts.Quiet = owner, true
	sub, _ := a.screens.Open(NewScreenKey(workspaceID, slot, nil), opts)
	a.follow(workspaceID, slot)
	return sub
}

func (a *Adapter) slotPut(view SlotView) {
	if a.screens.quiet(NewScreenKey(view.WorkspaceID, view.Slot, nil)) {
		a.follow(view.WorkspaceID, view.Slot)
	}
}

func (a *Adapter) follow(workspaceID, slot string) {
	a.backing.Lock()
	defer a.backing.Unlock()
	view, ok := a.store.View(workspaceID, slot)
	if !ok {
		return
	}
	key := NewScreenKey(workspaceID, slot, nil)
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
	u := a.unit(key.Workspace)
	u.mu.Lock()
	defer u.mu.Unlock()
	if h := u.holds[def.Legacy.Slot]; h != nil && h.key == key {
		a.reconcileLocked(context.Background(), u)
	}
}

func (a *Adapter) unit(workspaceID string) *legacyUnit {
	a.mu.Lock()
	defer a.mu.Unlock()
	if u := a.units[workspaceID]; u != nil {
		return u
	}
	u := &legacyUnit{workspace: workspaceID, holds: map[string]*legacyHold{}, chosen: map[string]string{}}
	if a.store.isDropped(workspaceID) {
		u.dropped = true
		return u
	}
	a.units[workspaceID] = u
	return u
}

func (a *Adapter) reconcileLocked(ctx context.Context, u *legacyUnit) {
	if u.dropped {
		return
	}
	watched := a.store.Watched(u.workspace)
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
				if !a.detailShownLocked(u, detail) {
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
	key := NewScreenKey(u.workspace, def.ID, params)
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
	view := SlotView{WorkspaceID: u.workspace, Slot: def.Legacy.Slot, Owner: def.Plugin}
	if content.stale {
		a.store.clearSlot(view.WorkspaceID, view.Slot, view.Owner)
		h.written = legacyStamp{}
		return
	}
	if content.tree == nil {
		if content.failure != "" {
			_, _ = a.store.refuse(ctx, view.WorkspaceID, view.Slot, view.Owner, errors.New(legacyRefused))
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
	if _, err := a.store.put(ctx, view, 0); err != nil {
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

func (s *Store) clearSlot(workspaceID, slot, owner string) {
	s.clear(func(key slotKey, view SlotView) bool {
		return key == slotKey{workspaceID, slot} && view.Owner == owner
	})
}
