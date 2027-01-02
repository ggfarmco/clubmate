package main

import (
	"context"
	"slices"
	"strings"

	"clubmate/plugins/factory/internal/dayretro"
)

// belowChanged was written in the thread of a part when a part below it landed.
const belowChanged = "#%s landed and changed what this part builds on: %s. Merge %s into your branch before you end the step."

var dayWaits = map[string]string{
	partWaited:  "it waited for an answer or a decision",
	partQueued:  "it waited for a free agent",
	partLimit:   "it waited for a usage limit",
	partBlocked: "it was blocked",
	partCard:    "it waited for another card",
}

func (a *app) dayBoards(ctx context.Context, ws string) []Board {
	return slices.DeleteFunc(a.store.boards(ws), func(b Board) bool {
		return !b.Live || derivedBoard(b.ID)
	})
}

func (a *app) dayTeam(ctx context.Context, ws string) dayretro.Team {
	team := dayretro.Team{}
	agents := a.store.agents(ws)
	for _, b := range a.dayBoards(ctx, ws) {
		for _, r := range b.Roles {
			for _, ag := range agents {
				if fills(ag, r) && !slices.Contains(team[r.ID], ag.ID) {
					team[r.ID] = append(team[r.ID], ag.ID)
				}
			}
		}
	}
	return team
}

func (a *app) doneCards(ws string, boards []Board) []dayretro.DoneCard {
	retro := map[string]bool{}
	for _, r := range a.store.retroList(ws) {
		if r.Auto {
			retro[r.Card] = true
		}
	}
	var out []dayretro.DoneCard
	for _, c := range a.store.withPartsOf(ws, a.store.cards(ws, "")) {
		out = append(out, dayretro.DoneCard{
			ID: c.ID, At: c.Updated, Done: c.State == stateDone, WontDo: c.State == stateWontDo, Part: c.Part != nil, Retro: retro[c.ID],
			Here: slices.ContainsFunc(boards, func(b Board) bool { return b.ID == liveBoard(c.Board) }),
		})
		for _, s := range slices.Backward(a.store.log(ws, c.ID)) {
			if s.State == stateDone {
				out[len(out)-1].At = s.At
				break
			}
		}
	}
	return out
}

func (a *app) dayFacts(ctx context.Context, ws string, d dayretro.Day) (dayretro.Facts, error) {
	points, err := a.days.Points(ctx, ws, d)
	if err != nil {
		return dayretro.Facts{}, err
	}
	cards, err := a.cardDays(ctx, ws, d.Cards)
	return dayretro.FactsOf(cards, points), err
}

func (a *app) cardDays(ctx context.Context, ws string, ids []string) ([]dayretro.CardDay, error) {
	out := make([]dayretro.CardDay, 0, len(ids))
	for _, id := range ids {
		c, ok := a.store.card(ws, id)
		if !ok {
			continue
		}
		b, _ := a.store.board(ws, c.Board)
		day := dayretro.CardDay{ID: c.ID, Number: cardNo(c), Title: c.Title}
		for _, one := range append([]Card{c}, a.store.partsOf(ws, c.ID)...) {
			if err := a.addThread(ctx, ws, one, &day); err != nil {
				return nil, err
			}
		}
		times := a.timesOf(ws, b, c)
		for _, v := range times.Visits {
			for _, p := range v.Parts {
				if words, ok := dayWaits[p.Kind]; ok {
					day.Waits = append(day.Waits, dayretro.Wait{For: words, Step: placeName(b, v.Step), From: p.From, To: p.To})
				}
			}
		}
		day.USD = a.spendOf(ws, b, c, times).USD
		day.Work = a.dayWork(ws, b, c)
		out = append(out, day)
	}
	return out, nil
}

func (a *app) addThread(ctx context.Context, ws string, c Card, day *dayretro.CardDay) error {
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return err
	}
	found, err := a.days.Findings(ctx, ws, c.ID)
	if err != nil {
		return err
	}
	day.Findings = append(day.Findings, found...)
	b, _ := a.store.board(ws, c.Board)
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	worker, told := a.stepWorker(ws, c, b, entries), map[string]bool{}
	for i, e := range entries {
		into := e.To
		switch {
		case e.Kind == entryVerdict:
			into = e.Step
		case e.Kind != entryMove:
			continue
		case !e.Back:
			continue
		}
		back, ok := returnOf(entries[:i+1], into)
		if !ok || back.Entry.ID != e.ID {
			continue
		}
		note := back.Note
		if i > 0 && e.Kind == entryMove && entries[i-1].By == e.By {
			before := entries[i-1]
			told[before.ID] = true
			if before.Kind == entryPost {
				note = before.Text
			}
		}
		told[e.ID] = true
		day.Backs = append(day.Backs, dayretro.Back{
			ID: e.ID, At: e.At, By: a.dayWho(ws, e.By), To: a.dayWho(ws, worker(into, i)),
			From: placeName(b, back.From), Into: placeName(b, into), Note: note,
		})
	}
	for _, e := range entries {
		text := e.Text
		if e.Kind == entryVerdict {
			text = e.Why
		}
		if isHuman(e.By) && (e.Kind == entryPost || e.Kind == entryVerdict) && !told[e.ID] && strings.TrimSpace(text) != "" && !ownPost(text) {
			day.Words = append(day.Words, dayretro.Words{ID: e.ID, At: e.At, Text: text})
		}
	}
	return nil
}

func (a *app) stepWorker(ws string, c Card, b Board, entries []Entry) func(step string, before int) Address {
	runs := a.store.stepRuns(ws, c.ID)
	return func(step string, before int) Address {
		s, _ := stepOf(b, step)
		role, _ := roleOf(b, s.Role)
		does := func(by Address) bool {
			ag, ok := a.store.agent(ws, agentID(by))
			return ok && fills(ag, role)
		}
		var mover Address
		for _, e := range slices.Backward(entries[:before]) {
			if i := slices.IndexFunc(runs, func(p pastRun) bool { return e.Run != "" && p.Run == e.Run && p.Step == step }); i >= 0 {
				return runs[i].Agent
			}
			switch {
			case e.Kind == entryPost && e.Step == step && does(e.By):
				return e.By
			case mover == "" && e.Kind == entryMove && !e.Back && e.From == step && agentID(e.By) != "":
				mover = e.By
			}
		}
		own := slices.DeleteFunc(slices.Clone(runs), func(p pastRun) bool { return p.Step != step })
		if len(own) > 0 && !slices.ContainsFunc(own, func(p pastRun) bool { return p.Agent != own[0].Agent }) {
			return own[0].Agent
		}
		return mover
	}
}

func ownPost(text string) bool {
	return slices.ContainsFunc([]string{boardChangedText, belowChanged}, func(layout string) bool {
		words := strings.Split(layout, "%s")
		return strings.HasPrefix(text, words[0]) && strings.Contains(text, words[1])
	})
}

func (a *app) dayWho(ws string, by Address) dayretro.Who {
	switch {
	case by == "":
		return dayretro.Who{}
	case isHuman(by):
		return dayretro.Who{Name: "The user"}
	}
	return dayretro.Who{Agent: agentID(by), Name: a.whoName(ws, by)}
}

func (a *app) dayWork(ws string, b Board, c Card) []dayretro.Work {
	var out []dayretro.Work
	add := func(by Address, step string, usd float64) {
		agent := agentID(by)
		if agent == "" {
			return
		}
		i := slices.IndexFunc(out, func(w dayretro.Work) bool { return w.Agent == agent && w.Step == step })
		if i < 0 {
			i, out = len(out), append(out, dayretro.Work{Agent: agent, Step: step})
		}
		out[i].USD += usd
	}
	for _, one := range append([]Card{c}, a.store.partsOf(ws, c.ID)...) {
		for _, p := range a.store.pastRuns(ws, one.ID) {
			add(p.Agent, placeName(b, p.Step), 0)
		}
	}
	sessions := a.spendSessions(ws, b, c)
	placer := spendPlacer{byID: make(map[string]spendSession, len(sessions))}
	for _, s := range sessions {
		placer.byID[s.Session] = s
	}
	for _, s := range sessions {
		add(placer.ranBy(s), placeName(b, s.Step), spent(s.Pieces))
	}
	for _, ag := range a.workedOn(ws, c) {
		if !slices.ContainsFunc(out, func(w dayretro.Work) bool { return w.Agent == ag.ID }) {
			add(agentAddress(ag.ID), "a post in the thread", 0)
		}
	}
	return out
}

func agentID(by Address) string {
	id, ok := strings.CutPrefix(string(by), addrAgent+":")
	if !ok {
		return ""
	}
	return id
}
