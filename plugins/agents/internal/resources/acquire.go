package resources

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/internal/proc"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/hostload"
)

func (b *Board) Acquire(ctx context.Context, w Waiter, kinds []string) Answer {
	b.refreshSims(w)
	deadline := time.Now().Add(b.poll)
	b.mu.Lock()
	if !b.cfg.Enabled {
		b.mu.Unlock()
		if w.ID == "" {
			return Answer{State: StateNone}
		}
		return Answer{State: StateGranted, Request: w.ID}
	}
	now := time.Now()
	joined := false
	if b.waiterIndex(w.ID) < 0 {
		if w.ID != "" && slices.ContainsFunc(b.st.Holders, func(h Holder) bool { return h.Request == w.ID }) {
			b.mu.Unlock()
			return Answer{State: StateGranted, Request: w.ID}
		}
		if b.stale[w.ID] {
			delete(b.stale, w.ID)
			b.mu.Unlock()
			return Answer{State: StateDenied, Request: w.ID, Text: staleText}
		}
		if kinds == nil {
			kinds = b.match(w.Command)
		}
		if len(kinds) == 0 {
			b.mu.Unlock()
			return Answer{State: StateNone}
		}
		w.ID = cmp.Or(w.ID, id.New(requestKind))
		w.Kind, w.Rest, w.Since, w.LastPoll, w.Agent = kinds[0], kinds[1:], now, now, b.sessions.Attached(w.Session)
		b.st.Waiters = append(b.st.Waiters, w)
		b.touchLocked()
		joined = true
	}
	request := w.ID
	for {
		now = time.Now()
		if !b.cfg.Enabled {
			b.dropRequestLocked(request, now)
			b.touchLocked()
			b.mu.Unlock()
			b.save(ctx)
			return Answer{State: StateGranted, Request: request}
		}
		i := b.waiterIndex(request)
		if i >= 0 {
			if old := b.st.Waiters[i]; !old.Agent.IsZero() && !old.Agent.Equal(b.sessions.Attached(old.Session)) {
				b.dropRequestLocked(request, old.LastPoll)
				b.touchLocked()
				b.mu.Unlock()
				b.save(ctx)
				b.changed()
				return Answer{State: StateDenied, Request: request, Text: staleText}
			}
			b.st.Waiters[i].LastPoll = now
		}
		changed := b.grantLocked(now)
		if changed {
			b.touchLocked()
		}
		changed, joined = changed || joined, false
		i = b.waiterIndex(request)
		if i < 0 {
			b.gen++
			b.mu.Unlock()
			b.save(ctx)
			b.changed()
			return Answer{State: StateGranted, Request: request}
		}
		cur := b.st.Waiters[i]
		limit := b.maxWaitLocked()
		if !cur.Step && now.Sub(cur.Since) >= limit {
			text := b.deniedTextLocked(cur)
			b.dropRequestLocked(request, now)
			b.touchLocked()
			b.mu.Unlock()
			b.save(ctx)
			b.changed()
			return Answer{State: StateDenied, Request: request, Kind: cur.Kind, Why: cur.Why, Text: text}
		}
		if !now.Before(deadline) || ctx.Err() != nil {
			place, of := b.placeLocked(request)
			b.gen++
			b.mu.Unlock()
			b.save(ctx)
			if changed {
				b.changed()
			}
			return Answer{State: stateWait, Request: request, Kind: cur.Kind, Place: place, Of: of, Why: cur.Why}
		}
		wake := b.wake
		b.mu.Unlock()
		if changed {
			b.save(ctx)
			b.changed()
		}
		until := deadline
		if !cur.Step {
			until = minTime(until, cur.Since.Add(limit))
		}
		timer := time.NewTimer(min(time.Until(until), b.tick))
		select {
		case <-wake:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
		b.mu.Lock()
	}
}

func minTime(x, y time.Time) time.Time {
	if y.Before(x) {
		return y
	}
	return x
}

func (b *Board) title(h Holder) string {
	if h.Step {
		return cmp.Or(h.Label, h.Command)
	}
	if title, _, known := b.sessions.Title(h.Session); known {
		return cmp.Or(title, h.Session)
	}
	return h.Session
}

func (b *Board) deniedTextLocked(w Waiter) string {
	k, _ := b.cfg.Kind(w.Kind)
	if p := b.pausedLocked(); p != nil {
		return fmt.Sprintf(pausedFormat, k.ID, waitText(b.maxWaitLocked()), fmt.Sprintf(WhyPause, p.Label))
	}
	var titles []string
	for _, h := range b.st.Holders {
		if h.Kind == k.ID {
			titles = append(titles, `"`+b.title(h)+`"`)
		}
	}
	by := strings.Join(titles, ", ")
	if by == "" {
		by = nobody
	}
	why := fmt.Sprintf(byFormat, b.inUseLocked(k), k.Max, by)
	if w.Why != "" && !strings.HasSuffix(w.Why, fmt.Sprintf(" of %d in use", k.Max)) {
		why += "; " + w.Why
	}
	sims := ""
	if k.Count == CountSimulators {
		if names := hostload.AgentSims(b.host.BootedSims()); len(names) > 0 {
			sims = fmt.Sprintf(simFormat, strings.Join(names, ", "))
		}
	}
	return fmt.Sprintf(deniedFormat, k.ID, waitText(b.maxWaitLocked()), why, sims)
}

func waitText(d time.Duration) string {
	if d%time.Minute == 0 {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	return d.String()
}

func Denied(text string) (kind, waited string, ok bool) {
	m := deniedPattern.FindStringSubmatch(text)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

func (b *Board) AcquireStep(ctx context.Context, kind, by, label string, note func(string)) (func(int), func(), error) {
	return b.AcquireStepUnless(ctx, kind, by, label, note, func(time.Duration) error { return nil })
}

func (b *Board) AcquireStepUnless(ctx context.Context, kind, by, label string, note func(string), stop func(waited time.Duration) error) (func(int), func(), error) {
	request := id.New(stepKind)
	w := Waiter{ID: request, Step: true, By: by, Label: label, Command: label}
	shown := ""
	since := time.Now()
	for {
		ans := b.Acquire(ctx, w, []string{kind})
		switch ans.State {
		case StateNone, StateGranted:
			return b.stepStarted(request), b.stepReleased(request), nil
		}
		if err := cmp.Or(ctx.Err(), stop(time.Since(since))); err != nil {
			b.stepReleased(request)()
			return nil, nil, err
		}
		if text := cmp.Or(ans.Why, fmt.Sprintf("place %d of %d", ans.Place, ans.Of)); text != shown {
			shown = text
			note(text)
		}
	}
}

func (b *Board) stepStarted(request string) func(int) {
	return func(pid int) {
		start, err := proc.StartTime(pid)
		if err != nil {
			return
		}
		b.mu.Lock()
		for i := range b.st.Holders {
			if b.st.Holders[i].Request == request {
				b.st.Holders[i].PID, b.st.Holders[i].PIDStart = pid, start
			}
		}
		b.gen++
		b.mu.Unlock()
		b.save(pluginsdk.Own("keep the slots"))
	}
}

func (b *Board) stepReleased(request string) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			b.dropRequestLocked(request, time.Now())
			b.grantLocked(time.Now())
			b.touchLocked()
			b.mu.Unlock()
			b.save(pluginsdk.Own("keep the slots"))
			b.changed()
		})
	}
}
