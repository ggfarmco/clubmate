package limits

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

const (
	// formerLife is how long the quota of an account stays after the sign-in to another one.
	formerLife = 9 * 24 * time.Hour
	// resetDrift is how far two reports of one reset can be apart.
	resetDrift = 2 * time.Minute
)

// accountHash names an account where its own id may not be seen.
func accountHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// AccountID is empty for an unknown account.
func AccountID(provider, account string) string {
	if account == "" {
		return ""
	}
	return accountHash(provider, account)
}

// QuotaID takes the AccountID and the provider's id of the limit. The limit that holds each model is the empty one.
func QuotaID(provider, accountID, limit string) string {
	if limit == provider {
		limit = ""
	}
	return accountHash(provider, accountID, limit)
}

func mainQuota(q agentsapi.Quota) bool {
	return q.ID == QuotaID(q.Provider, q.AccountID, "")
}

// quotaOf turns the words of an agent into a quota. known is the AccountID of now, for a report that names no account.
func quotaOf(provider, known string, q harness.Quota, now time.Time) agentsapi.Quota {
	account := cmp.Or(AccountID(provider, q.Account), known)
	out := agentsapi.Quota{ID: QuotaID(provider, account, q.Limit), Provider: provider, AccountID: account, Name: q.Name, Plan: q.Plan, Email: q.Email, SeenAt: now.UTC(), State: agentsapi.QuotaOK}
	for _, w := range q.Windows {
		out.Windows = append(out.Windows, agentsapi.Window{Minutes: w.Minutes, Label: agentsapi.WindowLabel(w.Minutes), Used: w.Used, ResetsAt: w.ResetsAt, Status: w.Status})
	}
	if out.Name == "" && !mainQuota(out) {
		out.Name = q.Limit
	}
	return out
}

// merge puts a report over what was known. A report can be a part: an empty field and a missing window take nothing away.
func merge(old, next agentsapi.Quota) agentsapi.Quota {
	out := next
	out.Name, out.Plan, out.Email = cmp.Or(next.Name, old.Name), cmp.Or(next.Plan, old.Plan), cmp.Or(next.Email, old.Email)
	out.Windows = slices.Clone(old.Windows)
	for i, w := range next.Windows {
		at := slices.IndexFunc(old.Windows, func(o agentsapi.Window) bool { return o.Minutes == w.Minutes })
		if w.Minutes == 0 {
			if at = i; len(next.Windows) != len(old.Windows) {
				continue
			}
		}
		if at < 0 {
			out.Windows = append(out.Windows, w)
			continue
		}
		out.Windows[at] = mergeWindow(old.Windows[at], w)
	}
	slices.SortFunc(out.Windows, func(x, y agentsapi.Window) int { return cmp.Compare(x.Minutes, y.Minutes) })
	return out
}

func mergeWindow(old, next agentsapi.Window) agentsapi.Window {
	out := next
	out.Minutes, out.Label = old.Minutes, old.Label
	if next.ResetsAt.IsZero() {
		out.ResetsAt = old.ResetsAt
	}
	// A later reset is another window, and the old use says nothing about it.
	if next.Used == nil && out.ResetsAt.Sub(old.ResetsAt) <= resetDrift {
		out.Used, out.Status = old.Used, cmp.Or(next.Status, old.Status)
	}
	return out
}

// fresh takes away the use of each window that has ended: nobody knows what the next one holds, and that is not 0.
func fresh(q agentsapi.Quota, now time.Time) agentsapi.Quota {
	q.Windows = slices.Clone(q.Windows)
	for i, w := range q.Windows {
		end := w.ResetsAt
		if end.IsZero() {
			end = q.SeenAt.Add(time.Duration(w.Minutes) * time.Minute)
		}
		if !end.After(now) {
			// The time stays: it tells that the window ended, and not that its use was never known.
			q.Windows[i].Used, q.Windows[i].Status, q.Windows[i].ResetsAt = nil, "", end
		}
		q.Windows[i].Level = q.Windows[i].Near()
	}
	return q
}

// nearer puts the window to look at first: exhausted, then a warning, then the most used, then the shorter one.
func nearer(x, y agentsapi.Window) int {
	level := func(w agentsapi.Window) int {
		return slices.Index([]string{"", agentsapi.LevelWarning, agentsapi.LevelExhausted}, w.Near())
	}
	used := func(w agentsapi.Window) int {
		if w.Used == nil {
			return -1
		}
		return *w.Used
	}
	return cmp.Or(cmp.Compare(level(y), level(x)), cmp.Compare(used(y), used(x)), cmp.Compare(x.Minutes, y.Minutes))
}

// nearest is the window of the quota to look at first.
func nearest(q agentsapi.Quota) (agentsapi.Window, bool) {
	known := slices.DeleteFunc(slices.Clone(q.Windows), func(w agentsapi.Window) bool { return w.Used == nil && w.Status == "" })
	if len(known) == 0 {
		return agentsapi.Window{}, false
	}
	return slices.MinFunc(known, nearer), true
}

// worst picks the window to call out from the accounts of now.
func worst(quotas []agentsapi.Quota, accounts map[string]string) *agentsapi.WorstWindow {
	var out *agentsapi.WorstWindow
	for _, q := range quotas {
		w, ok := nearest(q)
		if !ok || q.AccountID != accounts[q.Provider] || out != nil && nearer(w, out.Window) >= 0 {
			continue
		}
		out = &agentsapi.WorstWindow{Quota: q.ID, Provider: q.Provider, Name: q.Name, Window: w}
	}
	return out
}

// Provider is an agent whose limits are shown.
type Provider struct {
	ID        string
	SignedOut bool
	// ByTurn is a provider that nobody can ask for the numbers.
	ByTurn bool
}

// listed is what the owner sees: the accounts of now with the nearest limit first, then the former accounts, and a line with a state for a provider that has none of its account of now.
func listed(quotas map[string]agentsapi.Quota, accounts, trouble map[string]string, providers []Provider, now time.Time) []agentsapi.Quota {
	out := make([]agentsapi.Quota, 0, len(quotas)+len(providers))
	state := maps.Clone(trouble)
	if state == nil {
		state = map[string]string{}
	}
	byTurn := map[string]bool{}
	for _, p := range providers {
		byTurn[p.ID] = p.ByTurn
		if p.SignedOut {
			state[p.ID] = agentsapi.QuotaSignedOut
		}
	}
	has := map[string]bool{}
	for _, q := range quotas {
		q = fresh(q, now)
		if q.AccountID == accounts[q.Provider] {
			has[q.Provider] = true
			q.State = cmp.Or(state[q.Provider], q.State)
		}
		q.ByTurn = byTurn[q.Provider]
		out = append(out, q)
	}
	for _, p := range providers {
		s := state[p.ID]
		if has[p.ID] || s == "" && accounts[p.ID] == "" {
			continue
		}
		out = append(out, agentsapi.Quota{ID: QuotaID(p.ID, accounts[p.ID], ""), Provider: p.ID, AccountID: accounts[p.ID], State: cmp.Or(s, agentsapi.QuotaNone), ByTurn: p.ByTurn})
	}
	slices.SortFunc(out, func(x, y agentsapi.Quota) int { return inOrder(x, y, accounts) })
	return out
}

func inOrder(x, y agentsapi.Quota, accounts map[string]string) int {
	former := func(q agentsapi.Quota) int { return truth(q.AccountID != accounts[q.Provider]) }
	near := 0
	if former(x)+former(y) == 0 {
		xNear, xKnown := nearest(x)
		yNear, yKnown := nearest(y)
		if near = truth(yKnown) - truth(xKnown); xKnown && yKnown {
			near = nearer(xNear, yNear)
		}
	}
	return cmp.Or(cmp.Compare(former(x), former(y)), near, y.SeenAt.Compare(x.SeenAt)*former(x), cmp.Compare(x.Provider, y.Provider),
		cmp.Compare(truth(!mainQuota(x)), truth(!mainQuota(y))), cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
}

func truth(is bool) int {
	if is {
		return 1
	}
	return 0
}

// prune drops what a former account used, after a while.
func prune(quotas map[string]agentsapi.Quota, accounts map[string]string, now time.Time) {
	maps.DeleteFunc(quotas, func(_ string, q agentsapi.Quota) bool {
		return q.AccountID != accounts[q.Provider] && now.Sub(q.SeenAt) > formerLife
	})
}

// Refused picks the quota that refused a turn of the model and tells if it holds each model. The refusal does not name it, so a quota of one model is taken only when it is used up and has the name of the model, or when the main one is surely far from its end.
func Refused(quotas []agentsapi.Quota, provider, accountID string, models []string) (agentsapi.Quota, bool) {
	main := agentsapi.Quota{ID: QuotaID(provider, accountID, ""), Provider: provider, AccountID: accountID}
	var spent []agentsapi.Quota
	for _, q := range quotas {
		switch {
		case q.Provider != provider || q.AccountID != accountID:
		case q.ID == main.ID:
			main = q
		case Spent(q):
			spent = append(spent, q)
		}
	}
	if Spent(main) || len(spent) == 0 {
		return main, true
	}
	if i := slices.IndexFunc(spent, func(q agentsapi.Quota) bool {
		return slices.ContainsFunc(models, func(m string) bool { return plain(m) != "" && strings.Contains(plain(q.Name), plain(m)) })
	}); i >= 0 {
		return spent[i], false
	}
	far := len(main.Windows) > 0 && !slices.ContainsFunc(main.Windows, func(w agentsapi.Window) bool { return w.Used == nil || w.Near() != "" })
	if far && len(spent) == 1 {
		return spent[0], false
	}
	return main, true
}

func plain(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// Spent reports whether a window of the quota is used up.
func Spent(q agentsapi.Quota) bool {
	return slices.ContainsFunc(q.Windows, func(w agentsapi.Window) bool { return w.Near() == agentsapi.LevelExhausted })
}

// ResetOf is when the last used-up window of the quota starts again. It is zero when no window is used up.
func ResetOf(q agentsapi.Quota, now time.Time) time.Time {
	var out time.Time
	for _, w := range q.Windows {
		if w.Near() == agentsapi.LevelExhausted && w.ResetsAt.After(now) && w.ResetsAt.After(out) {
			out = w.ResetsAt
		}
	}
	return out
}
