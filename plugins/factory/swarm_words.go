package main

import (
	"cmp"
	"time"

	"clubmate/pkg/texts"
)

const (
	wordDone = "done"
	wordWork = "work"
	wordWait = "wait"
	wordAsk  = "ask"
	wordBad  = "bad"
	wordStop = "stop"
	wordLeft = "drop"

	inLine         = "in line"
	partNotStarted = "Not started"
)

type partWord struct{ Kind, Text string }

func (a *app) wordOf(ws string, parent, part Card, now time.Time) partWord {
	p := part.Part
	since := part.Since
	if log := a.store.log(ws, part.ID); len(log) > 0 {
		since = log[len(log)-1].At
	}
	b, _ := a.store.board(ws, part.Board)
	step, _ := stepOf(b, part.Step)
	title := cmp.Or(step.Title, part.Step)
	cl, held := a.store.claim(ws, part.ID)
	switch {
	case p.over() && p.Left.By == "":
		return partWord{wordLeft, "Built with the rest of #" + cardNo(parent)}
	case p.over():
		return partWord{wordLeft, "Left out" + keySeparator + a.whoName(ws, p.Left.By) + ", " + clockOrDate(p.Left.At, now)}
	case part.State == stateDone:
		return partWord{wordDone, "Done, in the branch of #" + cardNo(parent)}
	case parent.State != stateParts && (parent.Split == nil || !parent.Split.Done):
		if p.Started.IsZero() {
			return partWord{wordWait, partNotStarted}
		}
		return partWord{wordStop, "Stopped"}
	case part.State == stateAsksYou:
		return partWord{wordAsk, "Asks you"}
	case part.State == stateBlocked || part.State == stateCapReached:
		return partWord{wordBad, "Stuck at " + clockOrDate(since, now)}
	case part.State == stateWaitsForLimit:
		text := "Waits for the limit"
		if part.LimitBack != nil {
			text += keySeparator + "back " + clockOrDate(*part.LimitBack, now)
		}
		return partWord{wordWait, text}
	case step.Gate != nil && part.Landing != nil && part.Landing.Asked:
		return partWord{wordWork, title + keySeparator + awayDuration(minutesBetween(since, now))}
	case step.Gate != nil:
		return partWord{wordWait, title + keySeparator + inLine}
	case held:
		return partWord{wordWork, title + keySeparator + a.whoName(ws, cl.Agent) + keySeparator + awayDuration(minutesBetween(cl.At, now))}
	}
	if waits := a.waitsFor(ws, part); len(waits) > 0 {
		return partWord{wordWait, "Waits for " + texts.And(waits)}
	}
	if !p.Started.IsZero() {
		return partWord{wordWait, title + keySeparator + inLine}
	}
	return partWord{wordWait, "Ready, waits for a free place"}
}

func (a *app) waitsFor(ws string, part Card) []string {
	var out []string
	for _, id := range part.Part.After {
		if dep, ok := a.store.card(ws, id); ok && !partClosed(dep) {
			out = append(out, cardNo(dep))
		}
	}
	return out
}
