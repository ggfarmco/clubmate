package main

import (
	"context"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	councils "clubmate/plugins/factory/internal/council"
)

type councilView struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Step     string     `json:"step"`
	Rule     string     `json:"rule,omitempty"`
	State    string     `json:"state"`
	In       int        `json:"in"`
	Of       int        `json:"of"`
	Outcome  string     `json:"outcome,omitempty"`
	Deadline *time.Time `json:"deadline,omitempty"`
	Seats    []seatView `json:"seats,omitempty"`
}

type seatView struct {
	Role  string  `json:"role"`
	Title string  `json:"title"`
	Agent Address `json:"agent,omitempty"`
	State string  `json:"state"`
	Word  string  `json:"word,omitempty"`
	Why   string  `json:"why,omitempty"`
	Text  string  `json:"text,omitempty"`
}

func seatQuestion(c Card, reqs []Request) (Request, bool) {
	k := c.atWork()
	if k == nil {
		return Request{}, false
	}
	for _, r := range reqs {
		if r.Kind != requestQuestion || r.Verdict != nil {
			continue
		}
		if s := k.seatOf(r.Run); s != nil && s.State == seatWorking {
			return r, true
		}
	}
	return Request{}, false
}

func (a *app) expertAsks(ws string, c Card) (Request, bool) {
	if c.atWork() == nil {
		return Request{}, false
	}
	return seatQuestion(c, slices.DeleteFunc(a.store.requestsOf(ws, c.ID), func(r Request) bool { return !r.asksNow() }))
}

func (a *app) asksNow(ws string, c Card) bool {
	_, expert := a.expertAsks(ws, c)
	return expert || c.State == stateAsksYou
}

func seatsState(c Card, k *council, reqs []Request, now time.Time) string {
	asks, limited := false, false
	for _, s := range k.Seats {
		if !s.Open() {
			continue
		}
		asking := seatAsks(s, reqs)
		if s.State == seatWorking && !asking && !s.LimitedAt(now) {
			return stateWorking
		}
		asks, limited = asks || asking, limited || s.LimitedAt(now)
	}
	switch {
	case asks:
		return stateAsksYou
	case limited:
		return stateWaitsForLimit
	case k.count(seatWaiting) > 0:
		return stateQueued
	}
	return stateWorking
}

func (a *app) councilLine(ws string, c Card) string { return a.councilLineIn(ws, c, waitsWords) }

func (a *app) councilLineIn(ws string, c Card, words func([]busyAgent) string) string {
	k := c.atWork()
	if k == nil {
		return ""
	}
	if q, ok := a.expertAsks(ws, c); ok {
		return k.seatOf(q.Run).Name() + " asks"
	}
	return k.line(k.busySeats(words), a.now())
}

func (a *app) councilTeam(ws string, cards []Card) []string {
	var parts []string
	working := 0
	for _, c := range cards {
		k := c.atWork()
		if k == nil {
			continue
		}
		reqs := a.store.requestsOf(ws, c.ID)
		for _, s := range k.Seats {
			switch {
			case seatAsks(s, reqs):
				parts = append(parts, s.Name()+a.voice(" asks you", " asks %s"))
			case s.State == seatWorking && !s.LimitedAt(a.now()):
				working++
			}
		}
	}
	if working > 0 {
		parts = append(parts, countNoun(working, "expert")+" working")
	}
	return parts
}

func (a *app) heldState(ws string, c Card, who Address) (string, *time.Time) {
	k := c.atWork()
	if k == nil {
		return c.State, c.LimitBack
	}
	mine := &council{Council: councils.Council{Seats: slices.DeleteFunc(slices.Clone(k.Seats), func(s seat) bool { return s.State != seatWorking || s.Agent != who })}}
	state := seatsState(c, mine, a.store.requestsOf(ws, c.ID), a.now())
	if state != stateWaitsForLimit {
		return state, nil
	}
	return state, mine.Seats[0].LimitBack
}

func (c Card) waitsForAll() []busyAgent {
	if c.State == stateQueued {
		return c.WaitsFor
	}
	k := c.atWork()
	if k == nil {
		return nil
	}
	var out []busyAgent
	for _, s := range k.Seats {
		if s.State == seatWaiting {
			out = append(out, s.WaitsFor...)
		}
	}
	return out
}

func (a *app) worksOn(ws string, c Card, who Address) bool {
	if cl, ok := a.store.claim(ws, c.ID); ok && cl.Agent == who {
		return true
	}
	k := c.atWork()
	return k != nil && slices.ContainsFunc(k.Seats, func(s seat) bool { return s.State == seatWorking && s.Agent == who })
}

func (k *council) line(busy map[string]string, now time.Time) string {
	if waits, why := k.waitsFor(busy, now); waits != nil {
		if waits.LimitedAt(now) {
			why = "usage limit"
		}
		return joinRow("Waits for "+waits.Name(), why)
	}
	count, missing := k.progress()
	if k.Kind == councilVotes {
		return joinRow(count+" experts voted", missing)
	}
	return joinRow(count+" experts done", missing)
}

func (a *app) councilReply(ws string, c Card, k *council, whole bool, run string) *councilView {
	if k == nil {
		return nil
	}
	v := &councilView{ID: k.ID, Kind: k.Kind, Step: k.Step, Rule: k.Rule, State: "open", In: k.count(seatIn), Of: len(k.Seats) - k.leftOut(), Outcome: k.Outcome, Deadline: k.Deadline}
	switch {
	case k.Closed:
		v.State = "closed"
	case k.Over:
		v.State = "stopped"
	}
	said := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	for _, s := range k.inOrder() {
		if v.State == "open" && !whole && (run == "" || s.Run != run) {
			continue
		}
		v.Seats = append(v.Seats, seatView{Role: s.Role, Title: s.Name(), Agent: s.Agent, State: s.State, Word: s.Word, Why: s.Why, Text: a.saidBy(ws, c.ID, k, s, said).text()})
	}
	return v
}

func (a *app) councilsFor(ctx context.Context, cmd pluginsdk.CommandRun, c Card, reply *cardReply) {
	ws, whole := cmd.WorkspaceID, isUser(cmd)
	run := ""
	if !whole {
		run, _ = a.runOfCaller(ctx, cmd)
	}
	reply.Council, reply.Ballot = a.councilReply(ws, c, c.council, whole, run), a.councilReply(ws, c, c.ballot, whole, run)
	if whole {
		return
	}
	reply.Requests = slices.DeleteFunc(reply.Requests, func(r Request) bool {
		_, s := c.liveSeat(r.Run)
		return s != nil && r.Kind == requestQuestion && r.Run != run
	})
}
