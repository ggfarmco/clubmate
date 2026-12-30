package limits

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

const (
	usageKey      = "usage"
	usageShareKey = "usage-share"
	quotasKey     = "quotas"
	FiveHour      = "five_hour"
	SevenDay      = "seven_day"

	costMarkTTL    = 8 * 24 * time.Hour
	publishTimeout = 10 * time.Second

	weekSeconds     = 7 * 24 * 60 * 60
	closedWeeksKept = 8
)

var Windows = []string{FiveHour, SevenDay}

type Window struct {
	Used     int    `json:"used"`
	ResetsAt int64  `json:"resetsAt"`
	Status   string `json:"status,omitempty"`
}

type Alert struct {
	Window   string `json:"window"`
	Status   string `json:"status"`
	Used     int    `json:"used"`
	ResetsAt int64  `json:"resetsAt"`
}

type State struct {
	Account   string            `json:"account,omitempty"`
	Email     string            `json:"accountEmail,omitempty"`
	Windows   map[string]Window `json:"windows"`
	Alert     *Alert            `json:"alert,omitempty"`
	UpdatedAt int64             `json:"updatedAt,omitempty"`
}

type Host interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	Publish(ctx context.Context, topic string, payload any) (pluginsdk.Event, error)
}

type shareWindow struct {
	From     int64              `json:"from,omitempty"`
	ResetsAt int64              `json:"resetsAt"`
	Base     float64            `json:"base"`
	Last     float64            `json:"last"`
	Total    float64            `json:"total"`
	Sessions map[string]float64 `json:"sessions"`
}

type costMark struct {
	Amount float64 `json:"amount"`
	At     int64   `json:"at"`
}

type usageWeek struct {
	From     int64   `json:"from"`
	To       int64   `json:"to"`
	ResetsAt int64   `json:"resetsAt"`
	Rate     float64 `json:"rate"`
}

type shareState struct {
	Windows map[string]*shareWindow `json:"windows"`
	Weeks   []usageWeek             `json:"weeks,omitempty"`
}

// savedShares keeps the share of the Claude account of now where a build from before the quotas reads it.
type savedShares struct {
	shareState
	Costs map[string]costMark    `json:"costs"`
	Quota string                 `json:"quota,omitempty"`
	More  map[string]*shareState `json:"more,omitempty"`
}

type savedQuotas struct {
	Quotas   []agentsapi.Quota `json:"quotas"`
	Accounts map[string]string `json:"accounts,omitempty"`
}

// Event is what the topic agents.usage carries. State has the fields from before the quotas, for Claude alone.
type Event struct {
	State
	agentsapi.Usage
}

type Report struct {
	Event
	Sessions map[string]map[string]float64 `json:"sessions"`
}

// NoReport is the answer for somebody who may not see the subscription: each field is there and empty.
func NoReport() Report {
	return Report{Event: Event{State: State{Windows: map[string]Window{}}, Usage: agentsapi.Usage{Quotas: []agentsapi.Quota{}, Accounts: map[string]string{}}}, Sessions: map[string]map[string]float64{}}
}

type Tracker struct {
	host  Host
	mu    sync.Mutex
	pubMu sync.Mutex
	// quotas is by the id of a quota, accounts and trouble by provider.
	quotas   map[string]agentsapi.Quota
	accounts map[string]string
	trouble  map[string]string
	claude   claudeAccount
	// shares is by the id of a quota, costs by the agent's own id of a session.
	shares  map[string]*shareState
	costs   map[string]costMark
	shown   map[string]string
	files   accountFile
	reads   refresher
	OnShare func(sessions []string)
	Tree    func() Tree
	// Providers takes no lock of the Tracker.
	Providers func() []Provider
}

type Tree map[string][]string

func (t Tree) Of(id string) []string {
	if ids, ok := t[id]; ok {
		return ids
	}
	return []string{id}
}

func TreeFrom(kids map[string][]string) Tree {
	out := Tree{}
	for id := range kids {
		ids, seen := []string{id}, map[string]bool{id: true}
		for i := 0; i < len(ids); i++ {
			for _, kid := range kids[ids[i]] {
				if !seen[kid] {
					seen[kid] = true
					ids = append(ids, kid)
				}
			}
		}
		out[id] = ids
	}
	return out
}

func (u *Tracker) lineage() Tree {
	if u.Tree == nil {
		return nil
	}
	return u.Tree()
}

func (u *Tracker) Load(ctx context.Context, h Host) error {
	var old State
	if _, err := h.StorageGet(ctx, usageKey, &old); err != nil {
		return err
	}
	var saved savedQuotas
	if _, err := h.StorageGet(ctx, quotasKey, &saved); err != nil {
		return err
	}
	var shares savedShares
	if _, err := h.StorageGet(ctx, usageShareKey, &shares); err != nil {
		return err
	}
	now := time.Now()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.host = h
	u.quotas, u.accounts, u.trouble = map[string]agentsapi.Quota{}, map[string]string{}, map[string]string{}
	for _, q := range saved.Quotas {
		u.quotas[q.ID] = q
	}
	maps.Copy(u.accounts, saved.Accounts)
	u.loadClaudeLocked(old)
	u.costs = shares.Costs
	u.shares = map[string]*shareState{}
	maps.Copy(u.shares, shares.More)
	u.shares[cmp.Or(shares.Quota, u.claudeQuotaLocked())] = &shares.shareState
	prune(u.quotas, u.accounts, now)
	u.shown = u.shareLocked().keys(now, nil)
	return nil
}

// shareLocked is the share of the Claude account of now: the only provider that tells the cost of a turn.
func (u *Tracker) shareLocked() *shareState {
	id := u.claudeQuotaLocked()
	s := u.shares[id]
	if s == nil {
		s = &shareState{}
		if u.shares == nil {
			u.shares = map[string]*shareState{}
		}
		u.shares[id] = s
	}
	return s
}

func (u *Tracker) changedShares(now time.Time, tree Tree, publish bool) {
	u.mu.Lock()
	changed := u.shareChangesLocked(now, tree)
	host, onShare := u.host, u.OnShare
	u.mu.Unlock()
	if host != nil {
		go u.publish(host, publish)
	}
	if onShare != nil && len(changed) > 0 {
		onShare(changed)
	}
}

func (u *Tracker) shareChangesLocked(now time.Time, tree Tree) []string {
	cur := u.shareLocked().keys(now, tree)
	var out []string
	for id, key := range cur {
		if u.shown[id] != key {
			out = append(out, id)
		}
	}
	for id := range u.shown {
		if _, ok := cur[id]; !ok {
			out = append(out, id)
		}
	}
	u.shown = cur
	slices.Sort(out)
	return out
}

func (u *Tracker) publish(h Host, rated bool) {
	u.pubMu.Lock()
	defer u.pubMu.Unlock()
	event := u.event()
	u.mu.Lock()
	id := u.claudeQuotaLocked()
	more := maps.Clone(u.shares)
	delete(more, id)
	share, err := json.Marshal(savedShares{shareState: *u.shareLocked(), Costs: u.costs, Quota: id, More: more})
	saved := savedQuotas{Quotas: slices.Collect(maps.Values(u.quotas)), Accounts: maps.Clone(u.accounts)}
	u.mu.Unlock()
	ctx, cancel := context.WithTimeout(pluginsdk.Own("publish the usage"), publishTimeout)
	defer cancel()
	if err == nil {
		err = h.StorageSet(ctx, usageShareKey, json.RawMessage(share))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: save usage share:", err)
	}
	if !rated {
		return
	}
	if err := errors.Join(h.StorageSet(ctx, quotasKey, saved), h.StorageSet(ctx, usageKey, event.State)); err != nil {
		fmt.Fprintln(os.Stderr, "agents: save usage:", err)
	}
	if _, err := h.Publish(ctx, agentsapi.TopicUsage, event); err != nil {
		fmt.Fprintln(os.Stderr, "agents: publish:", err)
	}
}

// event has no lock while it asks for the providers: they read the sessions.
func (u *Tracker) event() Event {
	var providers []Provider
	if u.Providers != nil {
		providers = u.Providers()
	}
	now := time.Now()
	u.mu.Lock()
	defer u.mu.Unlock()
	usage := agentsapi.Usage{Quotas: listed(u.quotas, u.accounts, u.trouble, providers, now), Accounts: maps.Clone(u.accounts)}
	if usage.Accounts == nil {
		usage.Accounts = map[string]string{}
	}
	for i, q := range usage.Quotas {
		if q.Provider == claude && q.AccountID != "" && q.AccountID == AccountID(claude, u.claude.id) {
			usage.Quotas[i].Email = u.claude.email
		}
	}
	usage.Worst = worst(usage.Quotas, u.accounts)
	return Event{State: u.stateLocked(now), Usage: usage}
}

func (u *Tracker) SessionShare(ids []string) map[string]float64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.shareLocked().of(ids, time.Now())
}

func (u *Tracker) Fold(child, parent string) {
	if parent == "" {
		return
	}
	u.mu.Lock()
	moved := false
	for _, s := range u.shares {
		moved = s.fold(child, parent) || moved
	}
	host := u.host
	u.mu.Unlock()
	if moved && host != nil {
		go u.publish(host, false)
	}
}

func (s *shareState) fold(child, parent string) bool {
	moved := false
	for _, w := range s.Windows {
		if spent, ok := w.Sessions[child]; ok {
			w.Sessions[parent] += spent
			delete(w.Sessions, child)
			moved = true
		}
	}
	return moved
}

func (s *shareState) see(windows map[string]rateLimitWindow, now time.Time) {
	if s.Windows == nil {
		s.Windows = map[string]*shareWindow{}
	}
	for name, w := range windows {
		if w.ResetsAt <= now.Unix() {
			continue
		}
		cur := s.Windows[name]
		if cur == nil || now.Unix() >= cur.ResetsAt || w.Utilization < cur.Base {
			if name == SevenDay {
				s.closeWeek(now)
			}
			cur = &shareWindow{Base: w.Utilization, Last: w.Utilization, Sessions: map[string]float64{}}
			s.Windows[name] = cur
		}
		cur.ResetsAt = w.ResetsAt
		cur.Last = max(cur.Last, w.Utilization)
		if name == SevenDay && cur.From == 0 {
			cur.From = s.weekStart(cur, now)
		}
	}
}

func (s *shareState) weekStart(w *shareWindow, now time.Time) int64 {
	if w.Base > 0 {
		return now.Unix()
	}
	from := w.ResetsAt - weekSeconds
	if n := len(s.Weeks); n > 0 {
		from = max(from, s.Weeks[n-1].To)
	}
	return min(from, now.Unix())
}

func (s *shareState) week(now time.Time) (usageWeek, bool) {
	w := s.Windows[SevenDay]
	if w == nil || w.Total <= 0 || w.Last <= w.Base {
		return usageWeek{}, false
	}
	out := usageWeek{From: cmp.Or(w.From, s.weekStart(w, now)), To: min(now.Unix(), w.ResetsAt), ResetsAt: w.ResetsAt, Rate: (w.Last - w.Base) / w.Total}
	return out, out.From < out.To
}

func (s *shareState) closeWeek(now time.Time) {
	w, ok := s.week(now)
	if !ok {
		return
	}
	s.Weeks = append(s.Weeks, w)
	s.Weeks = slices.Clone(s.Weeks[max(len(s.Weeks)-closedWeeksKept, 0):])
}

// costLocked is what the session spent since its last report.
func (u *Tracker) costLocked(agentSession string, amount float64, now time.Time) float64 {
	if u.costs == nil {
		u.costs = map[string]costMark{}
	}
	delta := amount
	if prev, ok := u.costs[agentSession]; ok && amount >= prev.Amount {
		delta = amount - prev.Amount
	}
	u.costs[agentSession] = costMark{Amount: amount, At: now.Unix()}
	maps.DeleteFunc(u.costs, func(_ string, m costMark) bool { return now.Sub(time.Unix(m.At, 0)) > costMarkTTL })
	return delta
}

func (s *shareState) spend(session string, delta float64, now time.Time) {
	if delta <= 0 {
		return
	}
	for _, w := range s.Windows {
		if now.Unix() < w.ResetsAt {
			w.Total += delta
			w.Sessions[session] += delta
		}
	}
}

func (s *shareState) of(ids []string, now time.Time) map[string]float64 {
	out := map[string]float64{}
	for name, w := range s.Windows {
		spent := 0.0
		for _, id := range ids {
			spent += w.Sessions[id]
		}
		if spent > 0 && w.Total > 0 && w.Last > w.Base && now.Unix() < w.ResetsAt {
			if v := math.Round((w.Last-w.Base)*1000*spent/w.Total) / 10; v > 0 {
				out[name] = v
			}
		}
	}
	return out
}

func (s *shareState) keys(now time.Time, tree Tree) map[string]string {
	out := map[string]string{}
	for id, share := range s.all(now, tree) {
		key := ""
		for _, name := range Windows {
			key += name + "=" + Amount(share[name]) + ";"
		}
		out[id] = key
	}
	return out
}

func (s *shareState) all(now time.Time, tree Tree) map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	seen := map[string]bool{}
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		if share := s.of(tree.Of(id), now); len(share) > 0 {
			out[id] = share
		}
	}
	for _, w := range s.Windows {
		for session := range w.Sessions {
			add(session)
		}
	}
	for id := range tree {
		add(id)
	}
	return out
}

func (u *Tracker) Report(tree Tree) Report {
	event := u.event()
	u.mu.Lock()
	defer u.mu.Unlock()
	return Report{Event: event, Sessions: u.shareLocked().all(time.Now(), tree)}
}

// Weeks are the weeks of each Claude account that was signed in here.
func (u *Tracker) Weeks(now time.Time) []agentsapi.SpendWeek {
	u.mu.Lock()
	defer u.mu.Unlock()
	var closed []usageWeek
	for _, s := range u.shares {
		closed = append(closed, s.Weeks...)
	}
	slices.SortFunc(closed, func(x, y usageWeek) int { return cmp.Or(cmp.Compare(x.From, y.From), cmp.Compare(x.To, y.To)) })
	closed = closed[max(len(closed)-closedWeeksKept, 0):]
	out := make([]agentsapi.SpendWeek, 0, len(closed)+1)
	for _, w := range closed {
		out = append(out, agentsapi.SpendWeek{From: w.From, To: w.To, ResetsAt: w.ResetsAt, Rate: w.Rate})
	}
	share := u.shareLocked()
	if w, ok := share.week(now); ok {
		out = append(out, agentsapi.SpendWeek{From: w.From, To: w.ResetsAt, ResetsAt: w.ResetsAt, Rate: w.Rate, Used: share.Windows[SevenDay].Last, Open: now.Unix() < w.ResetsAt})
	}
	return out
}

func Amount(v float64) string {
	switch {
	case v <= 0:
		return ""
	case v < 0.5:
		return "<1%"
	}
	return "≈" + strconv.Itoa(int(math.Round(v))) + "%"
}
