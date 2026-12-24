package asking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"
)

const storePrefix = "flow/"

var ErrStale = errors.New("this request is not on the screen any more")

type FlowID struct {
	Workspace string
	Client    string
}

type Flows struct {
	mu     sync.Mutex
	store  Store
	passes map[FlowID]*Pass
	busy   map[FlowID]string
	reads  reads
}

func storeKey(id FlowID) string {
	return storePrefix + id.Client + "/" + id.Workspace
}

func (f *Flows) Load(ctx context.Context, store Store, id FlowID) error {
	f.mu.Lock()
	_, ok := f.passes[id]
	f.mu.Unlock()
	if ok {
		return nil
	}
	var stored Pass
	if _, err := store.Get(ctx, storeKey(id), &stored); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.passes == nil {
		f.store, f.passes, f.busy = store, map[FlowID]*Pass{}, map[FlowID]string{}
	}
	if _, ok := f.passes[id]; !ok {
		f.passes[id] = &stored
	}
	return nil
}

func (f *Flows) editLocked(id FlowID, edit func(*Pass)) Pass {
	p := f.passes[id]
	if p == nil {
		return Pass{}
	}
	before, _ := json.Marshal(p)
	edit(p)
	if after, err := json.Marshal(p); err != nil || string(after) != string(before) {
		if err := f.store.Set(storeKey(id), p); err != nil {
			fmt.Fprintln(os.Stderr, "agents: save the decision flow:", err)
		}
	}
	return p.clone()
}

func (f *Flows) edit(id FlowID, edit func(*Pass)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.editLocked(id, edit)
}

func (f *Flows) editStep(id FlowID, key string, edit func(*Pass)) {
	f.edit(id, func(p *Pass) {
		if p.Current == key {
			edit(p)
		}
	})
}

func (f *Flows) Pass(id FlowID) Pass {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p := f.passes[id]; p != nil {
		return p.clone()
	}
	return Pass{}
}

func (f *Flows) Turn(id FlowID) (int, string) {
	p := f.Pass(id)
	return p.turn, p.Current
}

func (f *Flows) Start(id FlowID, from string) {
	f.edit(id, func(p *Pass) { *p = Pass{Open: true, From: from, turn: p.turn + 1} })
}

func (f *Flows) StartAt(id FlowID, key string) {
	f.edit(id, func(p *Pass) { *p = Pass{Open: true, Current: key, turn: p.turn + 1} })
}

func (f *Flows) End(id FlowID) {
	f.edit(id, func(p *Pass) { *p = Pass{turn: p.turn + 1} })
	f.KeepReads(id.Workspace)
}

func (f *Flows) Forget(store Store, workspace string, clients ...string) {
	f.mu.Lock()
	for id := range f.passes {
		if id.Workspace == workspace {
			delete(f.passes, id)
			delete(f.busy, id)
		}
	}
	for _, client := range clients {
		store.Delete(storeKey(FlowID{Workspace: workspace, Client: client}))
	}
	f.mu.Unlock()
	f.KeepReads(workspace)
}

func (f *Flows) OpenElsewhere(workspace string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for id, p := range f.passes {
		if p.Open && id.Workspace != workspace && !slices.Contains(out, id.Workspace) {
			out = append(out, id.Workspace)
		}
	}
	return out
}

func (f *Flows) Settle(id FlowID, turn int, steps, items []string, marks Marks) (Pass, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fresh := true
	p := f.editLocked(id, func(p *Pass) {
		if fresh = p.turn == turn; fresh {
			p.settle(steps, items, marks, f.busy[id])
		}
	})
	return p, fresh
}

func (f *Flows) Again(id FlowID) {
	f.editStep(id, "", func(p *Pass) { p.Later, p.Seen = nil, nil })
}

func (f *Flows) OpenItems(id FlowID) {
	f.editStep(id, "", func(p *Pass) { p.Items, p.Known, p.Later, p.Seen, p.Last = true, nil, nil, nil, "" })
}

func (f *Flows) Next(id FlowID, key string) {
	f.editStep(id, key, func(p *Pass) {
		if p.Gone {
			p.moveTo("")
		}
	})
}

func (f *Flows) PutOff(id FlowID, key string, mark time.Time) {
	f.editStep(id, key, func(p *Pass) { p.putOff(key, mark) })
}

func (f *Flows) ShowForm(id FlowID, key, form string, d Draft) {
	f.editStep(id, key, func(p *Pass) { p.fill(form, d) })
}

func (f *Flows) PickAgent(id FlowID, key, pick string) {
	f.editStep(id, key, func(p *Pass) { p.Pick = pick })
}

func (f *Flows) SeeNote(id FlowID, key string, rev int) {
	f.editStep(id, key, func(p *Pass) {
		if p.Rev > 0 {
			p.Rev = rev
		}
	})
}

func (f *Flows) ToggleForm(id FlowID, key, form string) {
	f.editStep(id, key, func(p *Pass) {
		if p.Form == form {
			form = ""
		}
		p.fill(form, Draft{})
	})
}

func (f *Flows) PickBack(id FlowID, key, step string) {
	f.editStep(id, key, func(p *Pass) { p.Back = step })
}

func (f *Flows) ShowMore(id FlowID, key string) {
	f.editStep(id, key, func(p *Pass) { p.More++ })
}

func (f *Flows) ShowWhole(id FlowID, key string) {
	f.editStep(id, key, func(p *Pass) { p.Whole = true })
}

func (f *Flows) Remember(id FlowID, key string, shown Shown) {
	f.editStep(id, key, func(p *Pass) { p.Shown = shown })
}

func (f *Flows) Claim(id FlowID, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.passes[id]
	if p == nil || key == "" || p.Current != key || p.Gone {
		return false, ErrStale
	}
	if f.busy[id] == key {
		return false, nil
	}
	f.busy[id] = key
	return true, nil
}

func (f *Flows) Finish(id FlowID, key string, r Result) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.busy[id] == key {
		delete(f.busy, id)
	}
	f.editLocked(id, func(p *Pass) {
		if p.Current == key {
			p.finish(key, r)
		}
	})
}
