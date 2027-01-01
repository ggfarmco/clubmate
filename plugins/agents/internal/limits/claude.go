package limits

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

const (
	claude           = agentsapi.LegacyAgent
	rateLimitMetaKey = "_claude/rateLimit"
)

// windowMinutes gives the length of the windows that Claude names and does not measure.
var windowMinutes = map[string]int{FiveHour: agentsapi.FiveHours, SevenDay: agentsapi.SevenDays}

type claudeConfig struct {
	OAuthAccount struct {
		AccountUUID      string `json:"accountUuid"`
		OrganizationUUID string `json:"organizationUuid"`
		EmailAddress     string `json:"emailAddress"`
	} `json:"oauthAccount"`
}

// claudeAccount is what the fields from before the quotas say. Its id has no provider in it.
type claudeAccount struct {
	id    string
	email string
}

// accountFile has its own lock, so nobody who draws waits for the disk.
type accountFile struct {
	mu      sync.Mutex
	path    string
	mod     time.Time
	size    int64
	account claudeAccount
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
	Cost *harness.Cost              `json:"cost"`
}

func (f *accountFile) read() claudeAccount {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return claudeAccount{}
		}
		dir = home
	}
	path := filepath.Join(dir, ".claude.json")
	f.mu.Lock()
	defer f.mu.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		return claudeAccount{}
	}
	if f.path == path && f.mod.Equal(info.ModTime()) && f.size == info.Size() {
		return f.account
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return claudeAccount{}
	}
	f.path, f.mod, f.size, f.account = path, info.ModTime(), info.Size(), claudeAccount{}
	var cfg claudeConfig
	if json.Unmarshal(raw, &cfg) != nil || cfg.OAuthAccount.AccountUUID == "" {
		return claudeAccount{}
	}
	f.account = claudeAccount{id: accountHash(cfg.OAuthAccount.AccountUUID + ":" + cfg.OAuthAccount.OrganizationUUID), email: cfg.OAuthAccount.EmailAddress}
	return f.account
}

func (u *Tracker) claudeQuotaLocked() string {
	return QuotaID(claude, u.accounts[claude], "")
}

// loadClaudeLocked takes the record from before the quotas when it is the newer one: an older build wrote it last.
func (u *Tracker) loadClaudeLocked(old State) {
	u.claude = claudeAccount{id: old.Account, email: old.Email}
	account := AccountID(claude, old.Account)
	id := QuotaID(claude, account, "")
	if old.UpdatedAt == 0 || old.UpdatedAt <= u.quotas[id].SeenAt.Unix() {
		return
	}
	if account != "" {
		u.accounts[claude] = account
	}
	seen := time.Unix(old.UpdatedAt, 0).UTC()
	next := agentsapi.Quota{ID: id, Provider: claude, AccountID: account, SeenAt: seen, State: agentsapi.QuotaOK}
	for _, name := range Windows {
		if w, ok := old.Windows[name]; ok {
			next.Windows = append(next.Windows, claudeWindow(name, w.Used, w.ResetsAt, w.Status))
		}
	}
	u.quotas[id] = merge(u.quotas[id], next)
}

func claudeWindow(name string, used int, resetsAt int64, status string) agentsapi.Window {
	minutes := windowMinutes[name]
	return agentsapi.Window{Minutes: minutes, Label: agentsapi.WindowLabel(minutes), Used: &used, ResetsAt: time.Unix(resetsAt, 0).UTC(), Status: status}
}

// takeAccountLocked follows a sign-in to another account. A file that names nobody changes nothing.
func (u *Tracker) takeAccountLocked(now claudeAccount, at time.Time) bool {
	if now.id == "" || now.id == u.claude.id && now.email == u.claude.email {
		return false
	}
	before, id := u.claudeQuotaLocked(), AccountID(claude, now.id)
	if q, ok := u.quotas[before]; ok && u.claude.email != "" {
		q.Email = u.claude.email
		u.quotas[before] = q
	}
	switch known := u.accounts[claude]; {
	case known == "":
		// What was seen before the account had a name is of this account.
		next := QuotaID(claude, id, "")
		if q, ok := u.quotas[before]; ok {
			delete(u.quotas, before)
			q.ID, q.AccountID = next, id
			u.quotas[next] = q
		}
		if s, ok := u.shares[before]; ok {
			delete(u.shares, before)
			u.shares[next] = s
		}
	case known != id:
		share := u.shareLocked()
		share.closeWeek(at)
		share.Windows = nil
	}
	if u.accounts == nil {
		u.accounts = map[string]string{}
	}
	u.claude, u.accounts[claude] = now, id
	return true
}

// FollowClaude looks at the account in Claude's own file.
func (u *Tracker) FollowClaude() {
	account := u.files.read()
	now := time.Now()
	u.mu.Lock()
	moved := u.takeAccountLocked(account, now)
	u.mu.Unlock()
	if moved {
		u.changedShares(now, u.lineage(), true)
	}
}

// ObserveClaude reads the use and the cost from an update of a Claude session.
func (u *Tracker) ObserveClaude(agentSession, session string, update json.RawMessage) {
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
	var account claudeAccount
	if rated {
		var info rateLimitInfo
		if json.Unmarshal(up.Meta[rateLimitMetaKey], &info) == nil {
			windows = info.windows()
		}
		account = u.files.read()
	}
	spent := costed && up.Cost != nil
	if len(windows) == 0 && !spent {
		return
	}
	now := time.Now()
	tree := u.lineage()
	u.mu.Lock()
	if len(windows) > 0 {
		u.takeAccountLocked(account, now)
		next := agentsapi.Quota{ID: u.claudeQuotaLocked(), Provider: claude, AccountID: u.accounts[claude], SeenAt: now.UTC(), State: agentsapi.QuotaOK}
		for _, name := range Windows {
			if w, ok := windows[name]; ok {
				next.Windows = append(next.Windows, claudeWindow(name, percent(w.Utilization), w.ResetsAt, w.Status))
			}
		}
		u.putLocked(next, now)
		u.shareLocked().see(windows, now)
	}
	if spent {
		u.shareLocked().spend(session, u.costLocked(agentSession, up.Cost.Amount, now), now)
	}
	u.mu.Unlock()
	u.changedShares(now, tree, len(windows) > 0)
}

// Spend adds to the share of a session what work in its name spent outside its own process.
func (u *Tracker) Spend(session string, usd float64) {
	now := time.Now()
	tree := u.lineage()
	u.mu.Lock()
	u.shareLocked().spend(session, usd, now)
	u.mu.Unlock()
	u.changedShares(now, tree, false)
}

// stateLocked is the answer from before the quotas. The store builds of the Companion read it.
func (u *Tracker) stateLocked(now time.Time) State {
	out := State{Account: u.claude.id, Email: u.claude.email, Windows: map[string]Window{}}
	q, ok := u.quotas[u.claudeQuotaLocked()]
	if !ok {
		return out
	}
	out.UpdatedAt = q.SeenAt.Unix()
	for _, w := range q.Windows {
		for _, name := range Windows {
			if windowMinutes[name] == w.Minutes && w.Used != nil && w.ResetsAt.After(now) {
				out.Windows[name] = Window{Used: *w.Used, ResetsAt: w.ResetsAt.Unix(), Status: w.Status}
			}
		}
	}
	out.Alert = alertOf(out.Windows)
	return out
}

// Snapshot is what Claude said last, in the fields from before the quotas.
func (u *Tracker) Snapshot() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.stateLocked(time.Now())
}

func alertOf(windows map[string]Window) *Alert {
	for _, status := range []string{agentsapi.WindowRejected, agentsapi.WindowWarning} {
		for _, name := range Windows {
			if w, ok := windows[name]; ok && w.Status == status {
				return &Alert{Window: name, Status: status, Used: w.Used, ResetsAt: w.ResetsAt}
			}
		}
	}
	return nil
}

func (r rateLimitInfo) windows() map[string]rateLimitWindow {
	out := map[string]rateLimitWindow{}
	for _, name := range Windows {
		if w, ok := r.UnifiedWindows[name]; ok && w.ResetsAt > 0 {
			out[name] = w
		}
	}
	if _, ok := out[r.RateLimitType]; !ok && r.Utilization != nil && r.ResetsAt > 0 && windowMinutes[r.RateLimitType] > 0 {
		out[r.RateLimitType] = rateLimitWindow{Utilization: *r.Utilization, ResetsAt: r.ResetsAt, Status: r.Status}
	}
	return out
}

func percent(fraction float64) int {
	return int(math.Round(max(fraction, 0) * 100))
}
