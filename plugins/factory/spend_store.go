package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/internal/agentsapi"
)

const (
	spendSettle    = 10 * time.Second
	spendSettleEnv = "CLUBMATE_FACTORY_SPEND_SETTLE"
	spendTimeout   = 2 * time.Minute

	groupPlanning = "planning"
	groupCode     = "code"
	groupChecks   = "checks"
	groupRetro    = "retro"
)

var (
	planningKinds = []string{"spike"}
	checkKinds    = []string{"review", "test", "ui-check"}
)

type cardSpending struct {
	Card     string         `json:"card"`
	Sessions []spendSession `json:"sessions"`
}

type spendSession struct {
	agentsapi.SpendSession
	By    Address `json:"by,omitempty"`
	Group string  `json:"group,omitempty"`
	Gone  bool    `json:"gone,omitempty"`
	Seat  bool    `json:"-"`
}

type spendReader struct {
	settle time.Duration
	wake   chan struct{}
	mu     sync.Mutex
	all    bool
	due    map[string]bool
}

func newSpendReader() *spendReader {
	settle := spendSettle
	if d, err := time.ParseDuration(os.Getenv(spendSettleEnv)); err == nil {
		settle = d
	}
	return &spendReader{settle: settle, wake: make(chan struct{}, 1), due: map[string]bool{}}
}

func (r *spendReader) ask(ws string) {
	r.mu.Lock()
	if ws == "" {
		r.all = true
	} else {
		r.due[ws] = true
	}
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *spendReader) take() (due []string, all bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ws := range r.due {
		due = append(due, ws)
	}
	all = r.all
	clear(r.due)
	r.all = false
	slices.Sort(due)
	return due, all
}

func (a *app) spendEvent(ev pluginsdk.Event) {
	if a.spends == nil {
		return
	}
	if ws, all := spendTouched(ev); all || ws != "" {
		a.spends.ask(ws)
	}
}

func (a *app) spendLoop() {
	defer a.pl.wg.Done()
	ctx := a.pl.bg
	a.spends.ask("")
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.spends.wake:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(a.spends.settle):
		}
		due, all := a.spends.take()
		if all {
			due = a.knownWorkspaces(ctx)
		}
		for _, ws := range due {
			if err := a.readSpend(ctx, ws); err != nil && ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "factory: read the spend of %s: %v\n", ws, err)
			}
		}
	}
}

func (a *app) readSpend(ctx context.Context, ws string) error {
	if err := a.store.ensure(ctx, ws); err != nil {
		return err
	}
	if len(a.store.cards(ws, "")) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, spendTimeout)
	defer cancel()
	got, err := fetchSpend(ctx, a.host, ws, a.store.spendHave(ws))
	if err != nil {
		return err
	}
	return a.store.saveSpend(ctx, ws, got, func(card string) map[string]Address { return a.whoRan(ctx, ws, card) })
}

func (a *app) whoRan(ctx context.Context, ws, card string) map[string]Address {
	out := map[string]Address{}
	keep := func(run string, by Address) {
		if run != "" && fillerKind(by) && !isUserAddress(by) {
			out[sessionOf(run)] = by
		}
	}
	if dayretro.IsDay(card) {
		d, _ := a.days.Day(ws, card)
		for _, s := range d.Seats() {
			keep(s.Run, s.Agent)
		}
		return out
	}
	for _, r := range a.store.requestsOf(ws, card) {
		keep(deciderRunOf(r), r.To)
	}
	if err := a.tl.load(ctx, ws, card); err != nil {
		fmt.Fprintf(os.Stderr, "factory: read the thread of %s: %v\n", card, err)
	}
	for _, e := range a.tl.list(ws, card, 0, a.tl.count(ws, card)) {
		keep(e.Run, e.By)
	}
	if cl, ok := a.store.claim(ws, card); ok {
		keep(cl.Run, cl.Agent)
	}
	for _, p := range a.store.pastRuns(ws, card) {
		if p.Seat != "" {
			keep(p.Run, p.Agent)
		}
	}
	return out
}

func (s *store) spending(ws, card string) cardSpending {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return cardSpending{Card: card}
	}
	return cardSpending{Card: card, Sessions: slices.Clone(st.spends[card].Sessions)}
}

func (s *store) weeks(ws string) []agentsapi.SpendWeek {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	return slices.Clone(st.weeks)
}

func (s *store) spendHave(ws string) []agentsapi.SpendHave {
	s.mu.RLock()
	defer s.mu.RUnlock()
	have := []agentsapi.SpendHave{}
	for _, c := range s.state[ws].spends {
		for _, sess := range c.Sessions {
			if !sess.Gone && !sess.Missing {
				have = append(have, agentsapi.SpendHave{Session: sess.Session, Rev: sess.Rev})
			}
		}
	}
	return have
}

func (s *store) saveSpend(ctx context.Context, ws string, got agentsapi.Spend, whoRan func(card string) map[string]Address) error {
	defer s.lock(ws)()
	rows := map[string][]agentsapi.SpendSession{}
	for _, row := range got.Sessions {
		rows[row.Card] = append(rows[row.Card], row)
	}
	var errs []error
	save := func(id, name string, b Board) bool {
		old := s.spending(ws, id)
		next := old.with(rows[id], b, func() map[string]Address { return whoRan(id) })
		if sameJSON(old, next) {
			return false
		}
		if err := s.h.StorageSet(ctx, spendKey(ws, id), next); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			return false
		}
		s.mu.Lock()
		s.state[ws].spends[id] = next
		s.mu.Unlock()
		return true
	}
	for _, c := range s.cardsAll(ws) {
		b, _ := s.board(ws, c.Board)
		if save(c.ID, "card #"+cardNo(c), b) {
			s.touched(ws, c.ID, "")
		}
	}
	for _, day := range s.spentDays(ws, rows) {
		if save(day, "daily retro "+day, Board{}) {
			s.touched(ws, "", "")
		}
	}
	return errors.Join(append(errs, s.saveWeeksLocked(ctx, ws, got.Weeks))...)
}

func (s *store) spentDays(ws string, rows map[string][]agentsapi.SpendSession) []string {
	days := map[string]bool{}
	for id := range rows {
		days[id] = dayretro.IsDay(id)
	}
	s.mu.RLock()
	for id := range s.state[ws].spends {
		days[id] = dayretro.IsDay(id)
	}
	s.mu.RUnlock()
	maps.DeleteFunc(days, func(_ string, day bool) bool { return !day })
	return slices.Sorted(maps.Keys(days))
}

func (s *store) saveWeeksLocked(ctx context.Context, ws string, got []agentsapi.SpendWeek) error {
	old := s.weeks(ws)
	next := withWeeks(old, got)
	if sameJSON(old, next) {
		return nil
	}
	if err := s.h.StorageSet(ctx, spendWeeksKey(ws), next); err != nil {
		return fmt.Errorf("weeks: %w", err)
	}
	s.mu.Lock()
	s.state[ws].weeks = next
	s.mu.Unlock()
	for _, b := range s.boards(ws) {
		s.touched(ws, "", b.ID)
	}
	return nil
}

func (s *store) loadSpend(ctx context.Context, ws string, st *workspaceState) error {
	if err := loadEach(ctx, s.h, spendKey(ws, ""), func(c cardSpending) { st.spends[c.Card] = c }); err != nil {
		return fmt.Errorf("spend: %w", err)
	}
	if _, err := s.h.StorageGet(ctx, spendWeeksKey(ws), &st.weeks); err != nil {
		return fmt.Errorf("spend weeks: %w", err)
	}
	return nil
}

func (c cardSpending) with(rows []agentsapi.SpendSession, b Board, whoRan func() map[string]Address) cardSpending {
	left := make(map[string]agentsapi.SpendSession, len(rows))
	for _, row := range rows {
		left[row.Session] = row
	}
	next := cardSpending{Card: c.Card, Sessions: make([]spendSession, 0, len(rows))}
	for _, old := range c.Sessions {
		row, here := left[old.Session]
		delete(left, old.Session)
		if here {
			old = old.with(row)
		}
		old.Gone = !here
		next.Sessions = append(next.Sessions, old)
	}
	for _, row := range left {
		row.Same = false
		next.Sessions = append(next.Sessions, spendSession{SpendSession: row})
	}
	slices.SortFunc(next.Sessions, func(x, y spendSession) int {
		return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.Session, y.Session))
	})
	var ran map[string]Address
	for i := range next.Sessions {
		sess := &next.Sessions[i]
		if group, ok := groupOf(b, sess.Step); ok {
			sess.Group = group
		}
		if sess.By != "" || sess.Parent != "" || aside(sess.Step) {
			continue
		}
		if ran == nil {
			ran = whoRan()
		}
		sess.By = ran[sess.Session]
	}
	return next
}

func (s spendSession) with(row agentsapi.SpendSession) spendSession {
	keep := row.Same || row.Missing && len(s.Pieces) > 0
	if keep {
		row.Rev, row.Missing = s.Rev, s.Missing
	}
	if keep || spent(row.Pieces) < spent(s.Pieces)-1e-6 {
		row.Pieces, row.Open = s.Pieces, s.Open
	}
	if row.Parent == "" {
		row.Parent, row.Under = s.Parent, s.Under
	}
	row.Same = false
	s.SpendSession = row
	return s
}

func spent(pieces []agentsapi.SpendPiece) float64 {
	usd := 0.0
	for _, p := range pieces {
		usd += p.USD
	}
	return usd
}

func withWeeks(old, got []agentsapi.SpendWeek) []agentsapi.SpendWeek {
	next := slices.Clone(old)
	for _, w := range got {
		i := slices.IndexFunc(next, func(o agentsapi.SpendWeek) bool { return o.From == w.From })
		switch {
		case i < 0:
			next = append(next, w)
		case next[i].Open:
			next[i] = w
		}
	}
	slices.SortFunc(next, func(x, y agentsapi.SpendWeek) int { return cmp.Compare(x.From, y.From) })
	return next
}

func aside(step string) bool {
	_, talk := agentsapi.CutTalkStep(step)
	return talk || step == retroStep
}

func gateOfTalk(step string) string {
	gate, _ := agentsapi.CutTalkStep(step)
	return gate
}

func groupOf(b Board, step string) (string, bool) {
	if step == retroStep {
		return groupRetro, true
	}
	step = gateOfTalk(step)
	s, ok := stepOf(b, step)
	switch {
	case !ok:
		return "", false
	case s.Gate != nil && s.Gate.Final, slices.Contains(checkKinds, s.Kind):
		return groupChecks, true
	case slices.Contains(planningKinds, s.Kind):
		return groupPlanning, true
	}
	return groupCode, true
}

func sameJSON(x, y any) bool {
	a, errA := json.Marshal(x)
	b, errB := json.Marshal(y)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

func spendKey(ws, card string) string {
	return "spend/" + ws + "/" + card
}

func spendWeeksKey(ws string) string {
	return "spendweeks/" + ws
}
