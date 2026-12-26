package sdui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"

	"clubmate/pkg/sdui"
)

const (
	coreStorage  = "@core"
	legacyPrefix = "legacy/"
	selectAction = "select"
)

type LegacyEvent struct {
	Route   string
	Params  sdui.Params
	Handled bool
}

type legacyIndex struct {
	bySlot  map[string]ScreenRoute
	byRoute map[string]ScreenRoute
	details map[string]ScreenRoute
	lists   []ScreenRoute
}

type legacyRow struct {
	ID       string      `json:"id"`
	Children []legacyRow `json:"children"`
	Rows     []legacyRow `json:"rows"`
}

type legacyReply struct {
	Result json.RawMessage `json:"result"`
	Nav    *sdui.Nav       `json:"nav"`
}

func (a *Adapter) Backs(slot string) bool {
	_, ok := a.legacy.bySlot[slot]
	return ok
}

func (a *Adapter) Event(ctx context.Context, workspaceID, viewer string, pairing int64, slot, nodeID, action string, value json.RawMessage) (LegacyEvent, error) {
	def, ok := a.legacy.bySlot[slot]
	if !ok {
		return LegacyEvent{}, fmt.Errorf("slot %q backs no screen", slot)
	}
	u := a.unit(workspaceID, viewer)
	u.mu.Lock()
	defer u.mu.Unlock()
	if row, forward, ok := a.rowChoiceLocked(u, slot, nodeID, action, value); ok {
		if err := a.chooseLocked(ctx, u, pairing, slot, row); err != nil {
			return LegacyEvent{}, err
		}
		if !forward {
			return LegacyEvent{Handled: true}, nil
		}
	}
	return LegacyEvent{Route: def.ID, Params: a.paramsLocked(ctx, u, def)}, nil
}

func (a *Adapter) Reply(ctx context.Context, workspaceID, viewer string, pairing int64, slot string, raw json.RawMessage) (json.RawMessage, error) {
	var reply legacyReply
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &reply); err != nil {
			return nil, fmt.Errorf("decode the reply of slot %q: %w", slot, err)
		}
	}
	if reply.Nav != nil {
		if err := a.navigate(ctx, workspaceID, viewer, pairing, slot, *reply.Nav); err != nil {
			a.logger.Warn("follow the navigation of a reply", "slot", slot, "err", err)
		}
	}
	if len(reply.Result) == 0 {
		return json.RawMessage("null"), nil
	}
	return reply.Result, nil
}

func (a *Adapter) ScreenTree(workspaceID, slot string) ([]byte, bool) {
	u := a.unit(workspaceID, "")
	u.mu.Lock()
	defer u.mu.Unlock()
	h := u.holds[slot]
	if h == nil {
		return nil, false
	}
	content, ok := a.screens.content(h.key)
	if !ok || content.tree == nil {
		return nil, false
	}
	return content.tree.JSON(), true
}

func (a *Adapter) navigate(ctx context.Context, workspaceID, viewer string, pairing int64, slot string, nav sdui.Nav) error {
	from, row := "", ""
	target := nav.Push
	if target == nil {
		target = nav.Replace
	}
	switch {
	case target != nil:
		def, ok := a.legacy.byRoute[target.Route]
		if !ok || def.Legacy.From == "" {
			return nil
		}
		if row = target.Params[def.Legacy.Param]; !usableRow(row) {
			return nil
		}
		from = def.Legacy.From
	case nav.Pop:
		from = a.legacy.bySlot[slot].Legacy.From
	}
	if from == "" {
		return nil
	}
	u := a.unit(workspaceID, viewer)
	u.mu.Lock()
	defer u.mu.Unlock()
	return a.chooseLocked(ctx, u, pairing, from, row)
}

func (a *Adapter) rowChoiceLocked(u *legacyUnit, slot, nodeID, action string, value json.RawMessage) (row string, forward, ok bool) {
	detail, paired := a.legacy.details[slot]
	h := u.holds[slot]
	if !paired || h == nil {
		return "", false, false
	}
	content, found := a.screens.content(h.key)
	if !found || content.tree == nil {
		return "", false, false
	}
	content.tree.Walk(func(n sdui.KeyedNode) bool {
		if n.ID != nodeID {
			return true
		}
		on, opens := selectsInto(n, detail.ID)
		if !opens {
			return false
		}
		event, sends := on.event()
		want := stringProp(n, "action", selectAction)
		if sends {
			want = event.Action
		}
		ok = action == want && json.Unmarshal(value, &row) == nil && usableRow(row)
		forward = sends || want != selectAction
		return false
	})
	return row, forward, ok
}

func (a *Adapter) selectedLocked(ctx context.Context, u *legacyUnit, from string, detail ScreenRoute, list screenContent) string {
	chosen, _ := a.choiceLocked(ctx, u, from)
	if chosen != "" && (detail.Legacy.AnyRow || hasRow(list.tree, detail.ID, chosen)) {
		return chosen
	}
	var meta sdui.ScreenMeta
	if err := json.Unmarshal(list.meta, &meta); err != nil || !usableRow(meta.DefaultParam) {
		return ""
	}
	return meta.DefaultParam
}

func (a *Adapter) paramsLocked(ctx context.Context, u *legacyUnit, def ScreenRoute) sdui.Params {
	if h := u.holds[def.Legacy.Slot]; h != nil {
		return h.key.ParamsMap()
	}
	if def.Legacy.From == "" {
		return nil
	}
	chosen, _ := a.choiceLocked(ctx, u, def.Legacy.From)
	return def.legacyParams(chosen)
}

func (a *Adapter) choiceLocked(ctx context.Context, u *legacyUnit, from string) (string, bool) {
	if chosen, ok := u.chosen[from]; ok {
		return chosen, true
	}
	if a.kv == nil {
		return a.inheritLocked(ctx, u, from)
	}
	raw, found, err := a.kv.Get(ctx, coreStorage, choiceKey(u.unitKey, from))
	if err != nil {
		a.logger.Warn("read legacy selection", "slot", from, "err", err)
		return "", false
	}
	if !found {
		return a.inheritLocked(ctx, u, from)
	}
	var chosen string
	if json.Unmarshal(raw, &chosen) != nil {
		a.logger.Warn("legacy selection is not a string", "slot", from)
	}
	u.chosen[from] = chosen
	return chosen, true
}

func (a *Adapter) inheritLocked(ctx context.Context, u *legacyUnit, from string) (string, bool) {
	chosen, read := "", true
	if u.viewer != "" {
		shared := a.unit(u.workspace, "")
		shared.mu.Lock()
		chosen, read = a.choiceLocked(ctx, shared, from)
		shared.mu.Unlock()
	}
	if read {
		u.chosen[from] = chosen
	}
	return chosen, read
}

func (a *Adapter) chooseLocked(ctx context.Context, u *legacyUnit, pairing int64, from, row string) error {
	if !a.mayChoose(u.viewer, pairing) {
		return nil
	}
	if a.kv != nil {
		raw, err := json.Marshal(row)
		if err != nil {
			return err
		}
		if err := a.kv.Set(ctx, coreStorage, choiceKey(u.unitKey, from), raw); err != nil {
			return fmt.Errorf("keep the selection of %q: %w", from, err)
		}
	}
	u.chosen[from] = row
	a.reconcileLocked(ctx, u)
	return nil
}

func (a *Adapter) forgetChoices(ctx context.Context, workspaceID string) error {
	if a.kv == nil {
		return nil
	}
	return a.kv.DeletePrefix(ctx, coreStorage, choiceKey(unitKey{workspace: workspaceID}, ""))
}

func (d ScreenRoute) legacyParams(row string) sdui.Params {
	if row == "" {
		return nil
	}
	return sdui.Params{d.Legacy.Param: row}
}

func (d ScreenRoute) legacyApplies(workspaceID string, watched bool) bool {
	return (d.Scope == ScopeApp) == (workspaceID == "") && (d.Legacy.Mode != LegacyWatched || watched)
}

func indexLegacy(sections *Sections, routes *Routes) legacyIndex {
	ix := legacyIndex{bySlot: map[string]ScreenRoute{}, byRoute: map[string]ScreenRoute{}, details: map[string]ScreenRoute{}}
	for _, def := range routes.List() {
		if def.Legacy == nil {
			continue
		}
		if owner, ok := sections.SlotOwner(def.Legacy.Slot); !ok || owner != def.Plugin {
			continue
		}
		ix.bySlot[def.Legacy.Slot] = def
		ix.byRoute[def.ID] = def
		if from := def.Legacy.From; from != "" {
			ix.details[from] = def
		} else {
			ix.lists = append(ix.lists, def)
		}
	}
	return ix
}

func hasRow(tree *sdui.Keyed, detail, row string) bool {
	found := false
	tree.Walk(func(n sdui.KeyedNode) bool {
		if _, ok := selectsInto(n, detail); ok {
			for _, prop := range []string{"items", "rows", "dock"} {
				var rows []legacyRow
				if json.Unmarshal(n.Props[prop], &rows) == nil && containsRow(rows, row) {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

func containsRow(rows []legacyRow, id string) bool {
	return slices.ContainsFunc(rows, func(r legacyRow) bool {
		return r.ID == id || containsRow(r.Children, id) || containsRow(r.Rows, id)
	})
}

func usableRow(row string) bool {
	return row != "" && len(row) <= maxParamBytes
}

func choiceKey(of unitKey, from string) string {
	if of.viewer == "" {
		return legacyPrefix + of.workspace + "/" + from
	}
	return legacyPrefix + of.workspace + "/" + viewerSegment(of.viewer) + from
}

func viewerSegment(viewer string) string {
	return "@" + url.PathEscape(viewer) + "/"
}
