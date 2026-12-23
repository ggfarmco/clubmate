package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const stoodWindow = 24 * time.Hour

type LimitStood struct {
	Runtime string    `json:"runtime"`
	Count   int       `json:"count"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to,omitzero"`
}

type stood struct {
	Card    string    `json:"card"`
	Runtime string    `json:"runtime"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to,omitzero"`
}

func (a *app) limitStood(ws string) []LimitStood {
	now := a.now()
	byRuntime := map[string]*LimitStood{}
	for _, r := range a.store.stoods(ws) {
		if r.From.After(now) || !r.To.IsZero() && r.To.Before(now.Add(-stoodWindow)) {
			continue
		}
		g, ok := byRuntime[r.Runtime]
		if !ok {
			byRuntime[r.Runtime] = &LimitStood{Runtime: r.Runtime, Count: 1, From: r.From, To: r.To}
			continue
		}
		g.Count++
		if r.From.Before(g.From) {
			g.From = r.From
		}
		if g.To.IsZero() || r.To.IsZero() {
			g.To = time.Time{}
		} else if r.To.After(g.To) {
			g.To = r.To
		}
	}
	out := make([]LimitStood, 0, len(byRuntime))
	for _, g := range byRuntime {
		out = append(out, *g)
	}
	slices.SortFunc(out, func(x, y LimitStood) int { return strings.Compare(x.Runtime, y.Runtime) })
	return out
}

func limitLine(l LimitStood) string {
	what := "the limit"
	if l.Runtime != "" && l.Runtime != defaultRuntime {
		what = "the " + agentsapi.Limit{Runtime: l.Runtime}.Label() + " limit"
	}
	cards, waits, goes := "1 card", "waits", "goes on by itself"
	went := "went on by itself"
	if l.Count != 1 {
		cards, waits, goes, went = strconv.Itoa(l.Count)+" cards", "wait", "go on by themselves", "went on by themselves"
	}
	from := l.From.In(time.Local).Format(clockLayout)
	if l.To.IsZero() {
		return fmt.Sprintf("%s %s for %s since %s and %s.", cards, waits, what, from, goes)
	}
	return fmt.Sprintf("%s waited for %s, %s – %s, and %s.", cards, what, from, l.To.In(time.Local).Format(clockLayout), went)
}

func (s *store) loadStood(ctx context.Context, ws string, st *workspaceState) error {
	if err := loadEach(ctx, s.h, stoodKey(ws, ""), func(r stood) { st.stood[r.Card] = r }); err != nil {
		return fmt.Errorf("stood: %w", err)
	}
	return nil
}

func (s *store) stoods(ws string) []stood {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]stood, 0, len(st.stood))
	for _, r := range st.stood {
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y stood) int { return cmp.Or(x.From.Compare(y.From), strings.Compare(x.Card, y.Card)) })
	return out
}

func (s *store) standStartLocked(ctx context.Context, ws, card, runtime string, at time.Time) {
	s.mu.RLock()
	cur, ok := s.state[ws].stood[card]
	s.mu.RUnlock()
	if ok && cur.To.IsZero() {
		return
	}
	s.saveStoodLocked(ctx, ws, stood{Card: card, Runtime: runtime, From: at})
}

func (s *store) standEndLocked(ctx context.Context, ws, card string, at time.Time) {
	s.mu.RLock()
	cur, ok := s.state[ws].stood[card]
	s.mu.RUnlock()
	if !ok || !cur.To.IsZero() {
		return
	}
	cur.To = at
	s.saveStoodLocked(ctx, ws, cur)
}

func (s *store) saveStoodLocked(ctx context.Context, ws string, r stood) {
	if err := s.h.StorageSet(ctx, stoodKey(ws, r.Card), r); err != nil {
		fmt.Fprintf(os.Stderr, "factory: save the limit stop of card %s: %v\n", r.Card, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].stood[r.Card] = r
}

func stoodKey(ws, card string) string {
	return "stood/" + ws + "/" + card
}
