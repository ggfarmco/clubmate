package limits

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/coalesce"
)

const (
	refreshEvery = 30 * time.Second
	readTimeout  = 20 * time.Second
	refreshKey   = "quotas"
)

// ErrNoSource says that the provider cannot be asked here, for example because it is not installed.
var ErrNoSource = errors.New("nobody to ask for the limits")

// Source reads the quotas of one provider and runs no turn.
type Source struct {
	Provider string
	Read     func(ctx context.Context) ([]harness.Quota, error)
}

type refresher struct {
	runs coalesce.Keyed
	mu   sync.Mutex
	// done has the time at which the last good read of a provider began.
	done map[string]time.Time
	// wanted has the providers that Follow waits for, and how new their numbers must be.
	wanted map[string]time.Time
}

func (u *Tracker) putLocked(q agentsapi.Quota, now time.Time) {
	if u.quotas == nil {
		u.quotas = map[string]agentsapi.Quota{}
	}
	u.quotas[q.ID] = merge(u.quotas[q.ID], q)
	delete(u.trouble, q.Provider)
	prune(u.quotas, u.accounts, now)
}

// Observe takes what an agent tells by itself. It can be a part of the truth.
func (u *Tracker) Observe(provider string, quotas []harness.Quota) {
	if len(quotas) > 0 {
		u.take(provider, quotas, false)
	}
}

// take stores a report. A whole one also ends the quotas of the account that it does not name.
func (u *Tracker) take(provider string, quotas []harness.Quota, whole bool) {
	now := time.Now()
	u.mu.Lock()
	if u.accounts == nil {
		u.accounts = map[string]string{}
	}
	named := map[string]agentsapi.Quota{}
	for _, raw := range quotas {
		q := quotaOf(provider, u.accounts[provider], raw, now)
		named[q.ID] = q
		if q.AccountID == "" || q.AccountID == u.accounts[provider] {
			continue
		}
		u.accounts[provider] = q.AccountID
		// What was seen with no account would show the same quota twice.
		maps.DeleteFunc(u.quotas, func(_ string, q agentsapi.Quota) bool { return q.Provider == provider && q.AccountID == "" })
	}
	if whole {
		maps.DeleteFunc(u.quotas, func(id string, q agentsapi.Quota) bool {
			_, ok := named[id]
			return !ok && q.Provider == provider && q.AccountID == u.accounts[provider]
		})
	}
	for id, q := range named {
		if old, ok := u.quotas[id]; ok && whole {
			old.Windows = slices.DeleteFunc(slices.Clone(old.Windows), func(o agentsapi.Window) bool {
				return !slices.ContainsFunc(q.Windows, func(w agentsapi.Window) bool { return w.Minutes == 0 || w.Minutes == o.Minutes })
			})
			u.quotas[id] = old
		}
		u.putLocked(q, now)
	}
	delete(u.trouble, provider)
	host := u.host
	u.mu.Unlock()
	if host != nil {
		go u.publish(host, true)
	}
}

func (u *Tracker) failed(provider string, err error) {
	state := agentsapi.QuotaUnavailable
	if refused, ok := errors.AsType[*harness.Error](err); ok && refused.Code == harness.CodeAuthRequired {
		state = agentsapi.QuotaSignedOut
	}
	u.mu.Lock()
	if u.trouble == nil {
		u.trouble = map[string]string{}
	}
	changed := u.trouble[provider] != state
	u.trouble[provider] = state
	if state == agentsapi.QuotaSignedOut && u.accounts[provider] != "" {
		delete(u.accounts, provider)
		changed = true
	}
	host := u.host
	u.mu.Unlock()
	if changed && host != nil {
		go u.publish(host, true)
	}
}

// Refresh asks each source once for all callers, and not again within refreshEvery. A read that failed for no known reason is tried again by the next call.
func (u *Tracker) Refresh(ctx context.Context, sources []Source) error {
	done := u.reads.runs.Go(refreshKey, func() {
		// The read is for all callers, so it outlives the one that began it.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readTimeout)
		defer cancel()
		var wg sync.WaitGroup
		for _, s := range sources {
			if !u.reads.due(s.Provider, time.Now()) {
				continue
			}
			wg.Go(func() { u.refresh(ctx, s) })
		}
		wg.Wait()
	})
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Follow reads the sources again when the use of a provider grew. It waits for refreshEvery to pass, so the last use is never missed, and one wait serves all calls.
func (u *Tracker) Follow(ctx context.Context, provider string, sources []Source) {
	if !u.reads.want(provider, time.Now()) {
		return
	}
	for again := true; again; {
		before := u.reads.last(provider)
		pluginsdk.Sleep(ctx, time.Until(before.Add(refreshEvery)))
		if err := u.Refresh(ctx, sources); err != nil {
			fmt.Fprintf(os.Stderr, "agents: follow the limits of %s: %v\n", provider, err)
		}
		again = u.reads.behind(provider, before)
	}
}

func (u *Tracker) refresh(ctx context.Context, s Source) {
	began := time.Now()
	quotas, err := s.Read(ctx)
	switch {
	case errors.Is(err, ErrNoSource):
		return
	case err != nil:
		fmt.Fprintf(os.Stderr, "agents: read the limits of %s: %v\n", s.Provider, err)
		u.failed(s.Provider, err)
		if refused, ok := errors.AsType[*harness.Error](err); !ok || refused.Code != harness.CodeAuthRequired {
			return
		}
	default:
		u.take(s.Provider, quotas, true)
	}
	u.reads.mark(s.Provider, began)
}

func (r *refresher) due(provider string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return now.Sub(r.done[provider]) >= refreshEvery
}

func (r *refresher) last(provider string) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.done[provider]
}

// want is false when another call waits already. That one then reads for both.
func (r *refresher) want(provider string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, waits := r.wanted[provider]
	if r.wanted == nil {
		r.wanted = map[string]time.Time{}
	}
	r.wanted[provider] = now
	return !waits
}

// behind says that the read since before began too early for what is wanted. A read that failed ends the wait.
func (r *refresher) behind(provider string, before time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if done := r.done[provider]; done.After(before) && done.Before(r.wanted[provider]) {
		return true
	}
	delete(r.wanted, provider)
	return false
}

func (r *refresher) forget(provider string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.done, provider)
}

func (r *refresher) mark(provider string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done == nil {
		r.done = map[string]time.Time{}
	}
	r.done[provider] = now
}

// Account is the AccountID that the provider is signed in to now, empty when it is not known.
func (u *Tracker) Account(provider string) string {
	var file claudeAccount
	if provider == claude {
		file = u.files.read()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return cmp.Or(AccountID(claude, file.id), u.accounts[provider])
}

// AccountName is the address of the account for its owner. It is empty until the provider told it.
func (u *Tracker) AccountName(provider string) string {
	var file claudeAccount
	if provider == claude {
		file = u.files.read()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if file.email != "" {
		return file.email
	}
	for _, q := range u.quotas {
		if q.Provider == provider && q.AccountID == u.accounts[provider] && q.Email != "" {
			return q.Email
		}
	}
	return ""
}

// Quotas are the quotas of a provider with the use that is known now.
func (u *Tracker) Quotas(provider string) []agentsapi.Quota {
	now := time.Now()
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []agentsapi.Quota
	for _, q := range u.quotas {
		if q.Provider == provider {
			out = append(out, fresh(q, now))
		}
	}
	return out
}

// SignedOut says that the provider told so when it was last asked.
func (u *Tracker) SignedOut(provider string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.trouble[provider] == agentsapi.QuotaSignedOut
}

// FoundSignedOut takes what somebody else learned from the provider.
func (u *Tracker) FoundSignedOut(provider string) {
	u.failed(provider, &harness.Error{Code: harness.CodeAuthRequired})
}

// SignedIn ends the state of SignedOut, and the next Refresh reads the new account at once.
func (u *Tracker) SignedIn(provider string) {
	u.mu.Lock()
	was := u.trouble[provider] == agentsapi.QuotaSignedOut
	if was {
		delete(u.trouble, provider)
	}
	host := u.host
	u.mu.Unlock()
	if !was {
		return
	}
	u.reads.forget(provider)
	if host != nil {
		go u.publish(host, true)
	}
}
