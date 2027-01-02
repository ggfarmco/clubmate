package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	reopenWhy  = "reopen its session"
	notSentWhy = "the message was not sent"

	wordNobody        = "No agent notified"
	wordNextStep      = " · the next step gets it"
	wordRestarted     = "Clubmate restarted."
	wordNoSession     = "The session didn’t open."
	wordSessionClosed = "The session closed before the answer."
	wordRunGone       = "The session is gone."
	wordNotSent       = "The message didn’t arrive."

	wordWorksNow = "Works on this card now"
)

var replyWords = map[string]string{gotReplied: "replied", gotFailed: "no reply"}

type deliverySight struct {
	Now    time.Time
	Loaded time.Time
	Next   bool
	CanAsk bool
	Name   func(Address) string
	Step   func(string) string
	Wake   func(run string) (heldWake, bool)
	Wait   func(heldWake) string
	Known  func(run string) bool
}

type deliveryText struct {
	Text  string
	Tone  string
	Ask   bool
	Again string
}

func deliveryLine(d delivery, see deliverySight) deliveryText {
	if len(d.To) == 0 || !d.got() && d.Included != "" {
		switch {
		case d.Included != "":
			return deliveryText{Text: "Included in the instructions for " + see.Step(d.Included)}
		case d.Pointed == "" && see.Next:
			return deliveryText{Text: wordNobody + wordNextStep, Ask: see.CanAsk}
		}
		return deliveryText{Text: wordNobody, Ask: see.CanAsk}
	}
	var out deliveryText
	var parts []string
	for _, r := range d.To {
		text, failed := recipientLine(r, see)
		parts = append(parts, text)
		if failed {
			out.Tone = toneDanger
			if out.Ask = see.CanAsk; out.Ask && out.Again == "" && see.Known(r.Run) {
				out.Again = r.Run
			}
		}
	}
	out.Text = strings.Join(parts, " · ")
	return out
}

func recipientLine(r recipient, see deliverySight) (string, bool) {
	name := see.Name(r.Agent)
	switch r.Outcome {
	case gotReplied:
		return name + " replied at " + whenText(r.At, see.Now), false
	case gotHanded:
		return "Sent to " + name, false
	case gotFailed:
		return name + " couldn’t reply. " + failWords(r.Why), true
	}
	w, held := see.Wake(r.Run)
	switch {
	case held && w.Sent == nil:
		return strings.TrimSuffix("Waiting for "+name+" · "+see.Wait(w), " · "), false
	case !held && r.At.Before(see.Loaded):
		return name + " couldn’t reply. " + wordRestarted, true
	}
	return "Sent to " + name, false
}

func failWords(why string) string {
	switch {
	case why == whyNoPost:
		return wordSessionClosed
	case why == whyRunGone:
		return wordRunGone
	case why == whySilent:
		return fmt.Sprintf("No answer in %d minutes.", int(answerTime.Minutes()))
	case strings.HasPrefix(why, reopenWhy):
		return wordNoSession
	case strings.HasPrefix(why, notSentWhy):
		return wordNotSent
	}
	return titleCase(strings.TrimRight(why, ".")) + "."
}

func (a *app) sightOf(ws string, b Board, c Card) deliverySight {
	runs, open := a.askable(ws, c), !closed(c.State)
	see := deliverySight{
		Now:    a.now(),
		Loaded: a.loaded,
		CanAsk: open && len(runs) > 0,
		Name:   func(by Address) string { return a.whoName(ws, by) },
		Step:   func(id string) string { return placeName(b, id) },
		Wait:   func(w heldWake) string { return a.whyWaits(ws, w) },
		Known:  func(run string) bool { return slices.ContainsFunc(runs, func(p pastRun) bool { return p.Run == run }) },
	}
	_, more := mainNext(b, c.Step)
	see.Next = open && more
	return see
}

func (a *app) deliveryText(ws string, see deliverySight, d delivery) deliveryText {
	wakes := a.store.wakeList(ws)
	see.Wake = func(run string) (heldWake, bool) {
		i := slices.IndexFunc(wakes, func(w heldWake) bool { return w.Post == d.Post && w.Run == run })
		if i < 0 {
			return heldWake{}, false
		}
		return wakes[i], true
	}
	return deliveryLine(d, see)
}

func (a *app) whyWaits(ws string, w heldWake) string {
	if state := a.exec.Capacity(a.wakeRoute(ws, w)); !state.Free {
		if state.LimitUntil == nil {
			return "usage limit"
		}
		return "usage limit until " + whenText(*state.LimitUntil, a.now())
	}
	_, ref, _ := ParseAddress(string(w.Agent))
	ag, _ := a.store.agent(ws, ref)
	here, _ := a.store.card(ws, w.Card)
	b, _ := a.store.board(ws, here.Board)
	load, answers := a.store.answerLoads(ws, w)
	busy := a.busyWith(ws, b, ag, load[w.Agent])
	busy.Cards = slices.DeleteFunc(busy.Cards, func(c busyCard) bool { return c.Card == w.Card })
	for i, c := range busy.Cards {
		if slices.Contains(answers[w.Agent].Cards, c.Card) {
			busy.Cards[i].State = stateWorking
		}
	}
	if len(busy.Cards) == 0 {
		return ""
	}
	return agentDoes(busy, true)
}

func talkOf(entries []Entry, have map[string]delivery, r Request) []Entry {
	asked := -1
	for i, e := range entries {
		if _, known := have[e.ID]; known && e.Kind == entryPost && isHuman(e.By) && !e.At.Before(r.Created) {
			asked = i
		}
	}
	if asked < 0 {
		return returnTalk(entries, r)
	}
	d := have[entries[asked].ID]
	answers := map[string]Entry{}
	var order []string
	for _, e := range entries[asked+1:] {
		if e.Kind != entryPost || d.to(e.Run) == nil {
			continue
		}
		if _, ok := answers[e.Run]; !ok {
			order = append(order, e.Run)
		}
		answers[e.Run] = e
	}
	out := []Entry{entries[asked]}
	for _, run := range order {
		out = append(out, answers[run])
	}
	return out
}

func returnTalk(entries []Entry, r Request) []Entry {
	for i, e := range slices.Backward(entries) {
		if e.Kind != entryVerdict || e.Step != r.Step || !e.At.Before(r.Created) {
			continue
		}
		if !isHuman(e.By) || e.Text == verdictApprove || strings.TrimSpace(e.Why) == "" {
			return nil
		}
		out := []Entry{e}
		if e.To == "" || e.To == r.Step {
			return out
		}
		for _, answer := range slices.Backward(entries[i+1:]) {
			if answer.teamResult() && answer.Step == e.To {
				return append(out, answer)
			}
		}
		return out
	}
	return nil
}

func (a *app) decisionTalk(ws string, b Board, c Card, r Request) []agentsapi.DecisionTalk {
	entries, have := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), a.store.deliveriesOf(ws, c.ID)
	see := a.sightOf(ws, b, c)
	var out []agentsapi.DecisionTalk
	for _, e := range talkOf(entries, have, r) {
		t := agentsapi.DecisionTalk{At: e.At, By: a.entryWho(ws, e), Text: strings.TrimSpace(e.Text)}
		if e.Kind == entryVerdict {
			t.By, t.Text, t.Back = returnWords(a.whoDid(ws, e.By), see.Step, e, r.Step), strings.TrimSpace(e.Why), true
		}
		if e.NoWake != "" {
			t.Line = e.NoWake
		} else if d, ok := have[e.ID]; ok && e.Kind == entryPost && isHuman(e.By) {
			line := a.deliveryText(ws, see, d)
			if line.Tone != "" || !d.replied() || d.open(func(string) bool { return true }) {
				t.Line = line.Text
			}
			t.Post, t.Tone, t.Ask, t.Again = e.ID, line.Tone, line.Ask, line.Again
		}
		out = append(out, t)
	}
	return out
}

func returnWords(who string, title func(string) string, e Entry, step string) string {
	if e.To == "" || e.To == step {
		return who + " asked for another pass"
	}
	return who + " sent it back to " + title(e.To)
}

func (a *app) askRuns(ws string, b Board, c Card) []agentsapi.DecisionRun {
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	cl, _ := a.store.claim(ws, c.ID)
	var out []agentsapi.DecisionRun
	runs := a.askable(ws, c)
	slices.SortStableFunc(runs, func(x, y pastRun) int {
		here := a.store.stillHere(ws, x.Agent)
		switch {
		case here == a.store.stillHere(ws, y.Agent):
			return 0
		case here:
			return -1
		}
		return 1
	})
	for _, p := range runs {
		s, _ := stepOf(b, p.Step)
		run := agentsapi.DecisionRun{Run: p.Run, Name: a.whoName(ws, p.Agent), Note: "Worked at " + cmp.Or(s.Title, p.Step)}
		for _, e := range slices.Backward(entries) {
			if e.Run == p.Run && !e.Aside {
				run.Note = "Finished at " + whenText(e.At, a.now())
				break
			}
		}
		if cl.Run == p.Run {
			run.Note = wordWorksNow
		}
		out = append(out, run)
	}
	return out
}

func (a *app) answeredAt(ws string, r Request) (time.Time, string) {
	var asked []delivery
	for _, d := range a.store.deliveriesOf(ws, r.Card) {
		if d.Request == r.ID {
			asked = append(asked, d)
		}
	}
	return replyWord(asked)
}
