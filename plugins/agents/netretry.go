package main

import (
	"fmt"
	"os"
	"time"

	"clubmate/pkg/texts"
)

const (
	netRetryAfter    = time.Minute
	netRetryAfterEnv = "CLUBMATE_AGENTS_NET_RETRY_AFTER"
	netRetryMax      = 8
	netRetryText     = "[Clubmate] Your turn ended with an error (%s). Continue the task from where you stopped."
	netRetryNotice   = "%s; retrying in %s"
	netRetryHint     = "attempt %d of %d: %s"
	netGiveUpNotice  = "%s; stopped retrying"
	netGiveUpHint    = "send a message to continue"
)

func (a *app) retryNetwork(s *session, err error) bool {
	f, ok := classifyFailure(err)
	rec := s.snapshot()
	w := &a.watchdog
	if !a.netRetryable(rec, f, ok) {
		a.watchdog.resetNetRetry(rec.ID)
		if ok {
			s.notice(f.title, f.description())
		}
		return false
	}
	w.mu.Lock()
	attempt := w.retries[rec.ID] + 1
	if attempt > netRetryMax {
		delete(w.retries, rec.ID)
		w.mu.Unlock()
		s.notice(fmt.Sprintf(netGiveUpNotice, f.label()), netGiveUpHint)
		return false
	}
	w.retries[rec.ID] = attempt
	delay := netRetryDelay(attempt)
	if t := w.retryTimers[rec.ID]; t != nil {
		t.Stop()
	}
	w.retryTimers[rec.ID] = time.AfterFunc(delay, func() { a.fireNetRetry(s, f.detail) })
	w.mu.Unlock()
	s.notice(fmt.Sprintf(netRetryNotice, f.label(), texts.Span(int(delay.Round(time.Second)/time.Second))), fmt.Sprintf(netRetryHint, attempt, netRetryMax, f.detail))
	return true
}

func (a *app) netRetryable(rec record, f turnFailure, ok bool) bool {
	return ok && f.retry == retryBackoff && rec.Night == "" && (a.effectiveAFK(rec) || a.orchestrated(rec))
}

func (a *app) continuesAfter(s *session, err error, stopped bool, limit limitPlan) bool {
	if err == nil || stopped {
		return false
	}
	rec := s.snapshot()
	if limit.wait != nil || needsSignIn(err) && rec.Night == "" {
		return true
	}
	f, ok := classifyFailure(err)
	if !a.netRetryable(rec, f, ok) {
		return false
	}
	w := &a.watchdog
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.retries[rec.ID]+1 <= netRetryMax
}

func (a *app) fireNetRetry(s *session, reason string) {
	w := &a.watchdog
	id := s.snapshot().ID
	w.mu.Lock()
	delete(w.retryTimers, id)
	w.retryAfter[id] = reason
	w.mu.Unlock()
	s.mu.Lock()
	cycling := s.cycle
	s.mu.Unlock()
	if !cycling {
		a.retryAfterCycle(s)
	}
}

func (a *app) retryAfterCycle(s *session) {
	w := &a.watchdog
	id := s.snapshot().ID
	w.mu.Lock()
	reason, ok := w.retryAfter[id]
	delete(w.retryAfter, id)
	w.mu.Unlock()
	if !ok {
		return
	}
	select {
	case <-a.quit:
		return
	default:
	}
	a.submitIdle(s, promptArgs{Text: fmt.Sprintf(netRetryText, reason), Auto: true})
}

func (w *watchdog) resetNetRetry(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.retries, id)
	delete(w.retryAfter, id)
	if t := w.retryTimers[id]; t != nil {
		t.Stop()
		delete(w.retryTimers, id)
	}
}

func netRetryDelay(attempt int) time.Duration {
	base := netRetryAfter
	if v := os.Getenv(netRetryAfterEnv); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents:", netRetryAfterEnv+":", err)
		} else {
			base = d
		}
	}
	return min(base<<(attempt-1), 10*base)
}
