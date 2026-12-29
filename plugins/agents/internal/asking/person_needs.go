package asking

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"clubmate/plugins/internal/agentsapi"
)

// HomeNeed is an entry of Needs you with the plugin that put it there.
type HomeNeed struct {
	Home  string
	Entry agentsapi.NeedEntry
}

// PersonNeeds keeps the entries that wait for people other than the owner, and the count that each of them was told.
// A plugin sends its entries again after a start, so they are not stored.
type PersonNeeds struct {
	mu   sync.RWMutex
	byWS map[string]map[string][]agentsapi.NeedEntry

	telling sync.Mutex
	told    map[string]map[string]int
}

// Set replaces what a plugin asks people in a workspace, and gives what was there.
func (p *PersonNeeds) Set(workspace, home string, entries []agentsapi.NeedEntry) []agentsapi.NeedEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	prev := p.byWS[workspace][home]
	if len(entries) == 0 {
		delete(p.byWS[workspace], home)
		return prev
	}
	if p.byWS == nil {
		p.byWS = map[string]map[string][]agentsapi.NeedEntry{}
	}
	if p.byWS[workspace] == nil {
		p.byWS[workspace] = map[string][]agentsapi.NeedEntry{}
	}
	p.byWS[workspace][home] = slices.Clone(entries)
	return prev
}

func (p *PersonNeeds) List(workspace string) []HomeNeed {
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []HomeNeed
	for _, home := range slices.Sorted(maps.Keys(p.byWS[workspace])) {
		for _, e := range p.byWS[workspace][home] {
			out = append(out, HomeNeed{Home: home, Entry: e})
		}
	}
	return out
}

// Of gives the workspaces where the plugin asks somebody.
func (p *PersonNeeds) Of(home string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []string
	for workspace, homes := range p.byWS {
		if len(homes[home]) > 0 {
			out = append(out, workspace)
		}
	}
	return out
}

func (p *PersonNeeds) Forget(workspace string) {
	p.mu.Lock()
	delete(p.byWS, workspace)
	p.mu.Unlock()
	p.telling.Lock()
	defer p.telling.Unlock()
	delete(p.told, workspace)
}

// Tell sends the counts of a workspace that differ from the ones told before. It counts inside its turn, so the last call sends
// the newest count. No reader waits for it, and a count that did not go out is sent at the next call.
func (p *PersonNeeds) Tell(ctx context.Context, workspace string, count func() map[string]int, send func(ctx context.Context, person string, count int) error) error {
	p.telling.Lock()
	defer p.telling.Unlock()
	now, told := count(), maps.Clone(p.told[workspace])
	if told == nil {
		told = map[string]int{}
	}
	for person := range told {
		now[person] += 0
	}
	var errs []error
	for _, person := range slices.Sorted(maps.Keys(now)) {
		if now[person] == told[person] {
			continue
		}
		if err := send(ctx, person, now[person]); err != nil {
			errs = append(errs, err)
			continue
		}
		told[person] = now[person]
	}
	if p.told == nil {
		p.told = map[string]map[string]int{}
	}
	p.told[workspace] = told
	return errors.Join(errs...)
}
