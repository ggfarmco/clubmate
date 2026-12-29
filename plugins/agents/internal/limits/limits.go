package limits

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/agentsapi"
)

const (
	usageKey         = "usage"
	usageShareKey    = "usage-share"
	rateLimitMetaKey = "_claude/rateLimit"
	FiveHour         = "five_hour"
	SevenDay         = "seven_day"

	limitWarning  = "allowed_warning"
	limitRejected = "rejected"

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

type claudeConfig struct {
	OAuthAccount struct {
		AccountUUID      string `json:"accountUuid"`
		OrganizationUUID string `json:"organizationUuid"`
		EmailAddress     string `json:"emailAddress"`
	} `json:"oauthAccount"`
}

type accountCache struct {
	path  string
	mod   time.Time
	size  int64
	id    string
	email string
}

type rateLimitWindow struct {
	Utilization float64 `json:"utilization"`
	ResetsAt    int64   `json:"resetsAt"`
	Status      string  `json:"status"`
}

type rateLimitInfo struct {
	Status         string                     `json:"status"`
	ResetsAt       int64                      `json:"resetsAt"`
	RateLimitType  string                     `json:"rateLimitType"`
	Utilization    *float64                   `json:"utilization"`
	UnifiedWindows map[string]rateLimitWindow `json:"unifiedWindows"`
}

type rateLimitUpdate struct {
	Meta map[string]json.RawMessage `json:"_meta"`
	Cost *acp.Cost                  `json:"cost"`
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
	Costs   map[string]costMark     `json:"costs"`
	Weeks   []usageWeek             `json:"weeks,omitempty"`
}

type Report struct {
	State
	Sessions map[string]map[string]float64 `json:"sessions"`
}

type Tracker struct {
	host    Host
	mu      sync.Mutex
	pubMu   sync.Mutex
	state   State
	share   shareState
	shown   map[string]string
	account accountCache
	OnShare func(sessions []string)
	Tree    func() Tree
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
	var saved State
	found, err := h.StorageGet(ctx, usageKey, &saved)
	if err != nil {
		return err
	}
	var share shareState
	shareFound, err := h.StorageGet(ctx, usageShareKey, &share)
	if err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.host = h
	if found {
		u.state = saved
	}
	if shareFound {
		u.share = share
	}
	u.shown = u.share.keys(time.Now(), nil)
	return nil
}

func (u *Tracker) Snapshot() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.state
	now := time.Now().Unix()
	out.Windows = map[string]Window{}
	for name, w := range u.state.Windows {
		if w.ResetsAt > now {
			out.Windows[name] = w
		}
	}
	out.Alert = alertOf(out.Windows)
	return out
}

func alertOf(windows map[string]Window) *Alert {
	for _, status := range []string{limitRejected, limitWarning} {
		for _, name := range Windows {
			if w, ok := windows[name]; ok && w.Status == status {
				return &Alert{Window: name, Status: status, Used: w.Used, ResetsAt: w.ResetsAt}
			}
		}
	}
	return nil
}

func (u *Tracker) accountLocked() (string, string) {
	path := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), ".claude.json")
	if os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", ""
		}
		path = filepath.Join(home, ".claude.json")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", ""
	}
	if c := u.account; c.path == path && c.mod.Equal(info.ModTime()) && c.size == info.Size() {
		return c.id, c.email
	}
	u.account = accountCache{path: path, mod: info.ModTime(), size: info.Size()}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	var cfg claudeConfig
	if json.Unmarshal(raw, &cfg) != nil || cfg.OAuthAccount.AccountUUID == "" {
		return "", ""
	}
	sum := sha256.Sum256([]byte(cfg.OAuthAccount.AccountUUID + ":" + cfg.OAuthAccount.OrganizationUUID))
	u.account.id, u.account.email = hex.EncodeToString(sum[:8]), cfg.OAuthAccount.EmailAddress
	return u.account.id, u.account.email
}

func (u *Tracker) Observe(agentSession, session string, update json.RawMessage) {
	rated := bytes.Contains(update, []byte(rateLimitMetaKey))
	costed := session != "" && bytes.Contains(update, []byte(`"cost"`))
	if !rated && !costed {
		return
	}
	var up rateLimitUpdate
	if json.Unmarshal(update, &up) != nil {
		return
	}
	var windows map[string]rateLimitWindow
	if rated {
		var info rateLimitInfo
		if json.Unmarshal(up.Meta[rateLimitMetaKey], &info) == nil {
			windows = info.windows()
		}
	}
	spent := costed && up.Cost != nil
	if len(windows) == 0 && !spent {
		return
	}
	now := time.Now()
	tree := u.lineage()
	u.mu.Lock()
	if len(windows) > 0 {
		if account, email := u.accountLocked(); account != "" {
			if account != u.state.Account && u.state.Account != "" {
				u.state.Windows = nil
				u.share.closeWeek(now)
				u.share.Windows = nil
			}
			u.state.Account, u.state.Email = account, email
		}
		if u.state.Windows == nil {
			u.state.Windows = map[string]Window{}
		}
		for name, w := range windows {
			u.state.Windows[name] = Window{Used: percent(w.Utilization), ResetsAt: w.ResetsAt, Status: w.Status}
		}
		u.state.UpdatedAt = now.Unix()
		u.share.see(windows, now)
	}
	if spent {
		u.share.spend(agentSession, session, up.Cost.Amount, now)
	}
	changed := u.shareChangesLocked(now, tree)
	host, onShare := u.host, u.OnShare
	u.mu.Unlock()
	if host != nil {
		go u.publish(host, len(windows) > 0)
	}
	if onShare != nil && len(changed) > 0 {
		onShare(changed)
	}
}

func (u *Tracker) shareChangesLocked(now time.Time, tree Tree) []string {
	cur := u.share.keys(now, tree)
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
	state := u.Snapshot()
	u.mu.Lock()
	share, err := json.Marshal(u.share)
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
	if err := h.StorageSet(ctx, usageKey, state); err != nil {
		fmt.Fprintln(os.Stderr, "agents: save usage:", err)
	}
	if _, err := h.Publish(ctx, agentsapi.TopicUsage, state); err != nil {
		fmt.Fprintln(os.Stderr, "agents: publish:", err)
	}
}

func (u *Tracker) SessionShare(ids []string) map[string]float64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.share.of(ids, time.Now())
}

func (u *Tracker) Fold(child, parent string) {
	if parent == "" {
		return
	}
	u.mu.Lock()
	moved := u.share.fold(child, parent)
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

func (s *shareState) spend(agentSession, session string, amount float64, now time.Time) {
	if s.Costs == nil {
		s.Costs = map[string]costMark{}
	}
	delta := amount
	if prev, ok := s.Costs[agentSession]; ok && amount >= prev.Amount {
		delta = amount - prev.Amount
	}
	s.Costs[agentSession] = costMark{Amount: amount, At: now.Unix()}
	maps.DeleteFunc(s.Costs, func(_ string, m costMark) bool { return now.Sub(time.Unix(m.At, 0)) > costMarkTTL })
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

func (r rateLimitInfo) windows() map[string]rateLimitWindow {
	out := map[string]rateLimitWindow{}
	for _, name := range Windows {
		if w, ok := r.UnifiedWindows[name]; ok && w.ResetsAt > 0 {
			out[name] = w
		}
	}
	if _, ok := out[r.RateLimitType]; !ok && r.Utilization != nil && r.ResetsAt > 0 && (r.RateLimitType == FiveHour || r.RateLimitType == SevenDay) {
		out[r.RateLimitType] = rateLimitWindow{Utilization: *r.Utilization, ResetsAt: r.ResetsAt, Status: r.Status}
	}
	return out
}

func percent(fraction float64) int {
	return int(math.Round(max(fraction, 0) * 100))
}

func (u *Tracker) Report(tree Tree) Report {
	state := u.Snapshot()
	u.mu.Lock()
	sessions := u.share.all(time.Now(), tree)
	u.mu.Unlock()
	return Report{State: state, Sessions: sessions}
}

func (u *Tracker) Weeks(now time.Time) []agentsapi.SpendWeek {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make([]agentsapi.SpendWeek, 0, len(u.share.Weeks)+1)
	for _, w := range u.share.Weeks {
		out = append(out, agentsapi.SpendWeek{From: w.From, To: w.To, ResetsAt: w.ResetsAt, Rate: w.Rate})
	}
	if w, ok := u.share.week(now); ok {
		out = append(out, agentsapi.SpendWeek{From: w.From, To: w.ResetsAt, ResetsAt: w.ResetsAt, Rate: w.Rate, Used: u.share.Windows[SevenDay].Last, Open: now.Unix() < w.ResetsAt})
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
