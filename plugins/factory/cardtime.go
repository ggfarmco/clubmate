package main

import (
	"slices"
	"strings"
	"time"

	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/agentsapi"
)

const (
	partUnknown = "unknown"
	partWork    = "work"
	partWaited  = "waited"
	partQueued  = "queued"
	partLimit   = "limit"
	partBlocked = "blocked"
	partParts   = "parts"
	partPull    = "pullRequest"
	partCard    = "card"
)

type cardTime struct {
	Visits   []timeVisit
	Recorded time.Time
	Took     time.Duration
	Note     string
	entries  []Entry
}

type timeVisit struct {
	Step  string
	From  time.Time
	To    time.Time
	Open  bool
	Back  bool
	Parts []timePart
}

type timePart struct {
	Kind    string
	Step    string
	From    time.Time
	To      time.Time
	Landing bool
	Limit   *agentsapi.Limit
}

type timeSums map[string]time.Duration

func cardTimes(b Board, c Card, log []spell, entries []Entry, reqs []Request, now time.Time) cardTime {
	var recorded time.Time
	parts := recordedParts(log, now)
	if spelled := len(log) > 0; !spelled && !c.Draft || spelled && log[0].State != stateDraft {
		old := oldParts(b, c, log, entries, reqs, now)
		if len(old) > 0 && len(parts) > 0 {
			recorded = parts[0].From
		}
		parts = append(old, parts...)
	}
	visits := visitsOf(parts)
	order := routeOrder(b)
	for i := range visits {
		v := &visits[i]
		v.Open = !closed(c.State) && !c.Draft && i == len(visits)-1 && v.To.Equal(now)
		if i > 0 {
			v.Back = slices.Contains(order, v.Step) && slices.Index(order, v.Step) < slices.Index(order, visits[i-1].Step)
		}
		v.Parts = joinParts(withLanding(b, *v, reqs))
	}
	return cardTime{Visits: visits, Recorded: recorded}
}

func (t cardTime) sums() timeSums {
	out := timeSums{}
	for _, v := range t.Visits {
		out.add(v.sums())
	}
	return out
}

func (t cardTime) of(step string) []timeVisit {
	var out []timeVisit
	for _, v := range t.Visits {
		if v.Step == step {
			out = append(out, v)
		}
	}
	return out
}

func (t cardTime) removed(b Board) []timeVisit {
	var out []timeVisit
	for _, v := range t.Visits {
		if !hasStep(b, v.Step) {
			out = append(out, v)
		}
	}
	return out
}

func (v timeVisit) total() time.Duration {
	return minutesBetween(v.From, v.To)
}

func (v timeVisit) sums() timeSums {
	out := timeSums{}
	for _, p := range v.Parts {
		out[p.Kind] += p.total()
	}
	return out
}

func (p timePart) total() time.Duration {
	return minutesBetween(p.From, p.To)
}

func (s timeSums) add(o timeSums) {
	for kind, d := range o {
		s[kind] += d
	}
}

func (s timeSums) total() time.Duration {
	var d time.Duration
	for _, part := range s {
		d += part
	}
	return d
}

func totalOf(visits []timeVisit) time.Duration {
	var d time.Duration
	for _, v := range visits {
		d += v.total()
	}
	return d
}

func minutesBetween(from, to time.Time) time.Duration {
	return to.Truncate(time.Minute).Sub(from.Truncate(time.Minute))
}

// offClock says that time in this state is not the card's own. An epic waits for its cards, and they count their time themselves.
func offClock(state string) bool {
	return state == stateDraft || state == stateEpic || closed(state)
}

func recordedParts(log []spell, now time.Time) []timePart {
	var out []timePart
	for i, s := range log {
		to := now
		if i+1 < len(log) {
			to = log[i+1].At
		}
		if offClock(s.State) || to.Before(s.At) {
			continue
		}
		kind, limit := partOf(s.State), s.Limit
		if kind == partLimit && to.Sub(s.At) < agentsapi.LimitLeast {
			kind = partQueued
			if i+1 < len(log) && !offClock(log[i+1].State) {
				kind = partOf(log[i+1].State)
			}
		}
		if kind != partLimit {
			limit = nil
		}
		out = append(out, timePart{Kind: kind, Step: s.Step, From: s.At, To: to, Limit: limit})
	}
	return out
}

func partOf(state string) string {
	switch state {
	case stateQueued:
		return partQueued
	case stateWorking:
		return partWork
	case stateAsksYou, stateWaitsForApproval, stateCapReached, statePRClosed:
		return partWaited
	case statePullRequest:
		return partPull
	case stateWaitsForLimit:
		return partLimit
	case stateBlocked:
		return partBlocked
	case stateParts:
		return partParts
	case stateWaitsForCard:
		return partCard
	}
	return partUnknown
}

func oldParts(b Board, c Card, log []spell, entries []Entry, reqs []Request, now time.Time) []timePart {
	end := now
	switch {
	case len(log) > 0:
		end = log[0].At
	case closed(c.State):
		end = c.Updated
		if len(entries) > 0 {
			end = later(end, entries[len(entries)-1].At)
		}
	}
	step, at, on := c.Step, c.Since, true
	if i := slices.IndexFunc(entries, func(e Entry) bool { return e.Kind == entryMove }); i >= 0 {
		step = entries[i].From
	} else if len(log) > 0 {
		step = log[0].Step
	}
	var out []timePart
	stay := func(to time.Time) {
		if on && to.After(at) {
			out = append(out, splitWaits(timePart{Kind: partUnknown, Step: step, From: at, To: to}, entries, reqs)...)
		}
	}
	for _, e := range entries {
		if e.At.After(end) {
			break
		}
		switch {
		case e.Kind == entryMove:
			stay(e.At)
			s, known := stepOf(b, e.To)
			step, at, on = e.To, e.At, !known || columnKind(b, s.Column) != columnDone
		case e.Kind == entryMark && e.Text == markWontDo:
			stay(e.At)
			on = false
		}
	}
	stay(end)
	return out
}

func splitWaits(p timePart, entries []Entry, reqs []Request) []timePart {
	out := []timePart{p}
	for _, r := range reqs {
		if r.Kind != requestGate || r.Step != p.Step || r.GivenBack || !isHuman(r.To) {
			continue
		}
		from, to := r.Created, p.To
		if r.Verdict != nil {
			to = r.Verdict.At
		}
		for _, e := range entries {
			if e.Kind == entryMark && e.Step == r.Step && handedBack(e.Text) && e.At.After(from) && e.At.Before(to) {
				from = e.At
			}
		}
		out = cutWait(out, from, to)
	}
	return out
}

func cutWait(parts []timePart, from, to time.Time) []timePart {
	var out []timePart
	for _, p := range parts {
		start, stop := later(p.From, from), earlier(p.To, to)
		if p.Kind != partUnknown || !stop.After(start) {
			out = append(out, p)
			continue
		}
		if start.After(p.From) {
			out = append(out, timePart{Kind: partUnknown, Step: p.Step, From: p.From, To: start})
		}
		out = append(out, timePart{Kind: partWaited, Step: p.Step, From: start, To: stop})
		if p.To.After(stop) {
			out = append(out, timePart{Kind: partUnknown, Step: p.Step, From: stop, To: p.To})
		}
	}
	return out
}

func handedBack(text string) bool {
	return strings.HasPrefix(text, markNoFallback) || strings.HasPrefix(text, markNoAnswer)
}

func visitsOf(parts []timePart) []timeVisit {
	var out []timeVisit
	for _, p := range parts {
		if n := len(out); n > 0 && out[n-1].Step == p.Step && !p.From.After(out[n-1].To) {
			out[n-1].To = p.To
			out[n-1].Parts = append(out[n-1].Parts, p)
			continue
		}
		out = append(out, timeVisit{Step: p.Step, From: p.From, To: p.To, Parts: []timePart{p}})
	}
	return out
}

func withLanding(b Board, v timeVisit, reqs []Request) []timePart {
	s, ok := stepOf(b, v.Step)
	if !ok || s.Gate == nil || !s.Gate.Final {
		return v.Parts
	}
	from, asked := v.From, false
	approved := false
	for _, r := range reqs {
		if r.Kind != requestGate || r.Step != v.Step || r.Created.After(v.To) || r.Verdict != nil && r.Verdict.At.Before(v.From) {
			continue
		}
		asked = true
		if r.Verdict != nil && r.Verdict.Kind == verdictApprove {
			from, approved = later(from, r.Verdict.At), true
		}
	}
	if asked && !approved {
		return v.Parts
	}
	var out []timePart
	for _, p := range v.Parts {
		if p.Kind != partWork && p.Kind != partUnknown || !p.To.After(from) {
			out = append(out, p)
			continue
		}
		if p.From.Before(from) {
			before := p
			before.To = from
			out = append(out, before)
			p.From = from
		}
		p.Landing = true
		out = append(out, p)
	}
	return out
}

func joinParts(parts []timePart) []timePart {
	var out []timePart
	for _, p := range parts {
		if n := len(out); n > 0 && out[n-1].Kind == p.Kind && out[n-1].Landing == p.Landing && councils.SameLimit(out[n-1].Limit, p.Limit) {
			out[n-1].To = p.To
			continue
		}
		out = append(out, p)
	}
	return out
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
