package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/texts"
)

const retroPartPosts = 3

type partRow struct {
	ID     string   `json:"id"`
	Number string   `json:"number"`
	Title  string   `json:"title"`
	State  string   `json:"state"`
	Step   string   `json:"step"`
	Word   string   `json:"word"`
	Lines  int      `json:"lines"`
	Size   int      `json:"size,omitempty"`
	Landed int      `json:"landed,omitempty"`
	Over   string   `json:"over,omitempty"`
	Why    string   `json:"why,omitempty"`
	After  []string `json:"after,omitempty"`
	Commit string   `json:"commit,omitempty"`
}

func (a *app) partRows(ws string, parent Card) []partRow {
	var out []partRow
	for _, p := range a.store.partsOf(ws, parent.ID) {
		row := partRow{
			ID: p.ID, Number: cardNo(p), Title: p.Title, State: p.State, Step: p.Step, Word: a.wordOf(ws, parent, p, a.now()).Text,
			Lines: p.Part.Lines, Why: cmp.Or(p.Why, p.Part.Why), After: p.Part.After,
		}
		if size := p.Part.Size; size != nil {
			row.Size, row.Over = size.Lines, size.Over
			if size.Landed != nil {
				row.Landed = *size.Landed
			}
		}
		if p.Landing != nil {
			row.Commit = p.Landing.Commit
		}
		out = append(out, row)
	}
	return out
}

func (a *app) withParts(ws string, cards []Card, keep func(Card) bool) []Card {
	out := slices.Clone(cards)
	for _, c := range cards {
		if c.State != stateParts {
			continue
		}
		for _, p := range a.store.partsOf(ws, c.ID) {
			if !partClosed(p) && (keep == nil || keep(p)) {
				out = append(out, p)
			}
		}
	}
	return out
}

func (a *app) cardNeedsYou(ws string, c Card) bool {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return false
	}
	_, _, needs := a.tileNeed(ws, b, c)
	return needs
}

func (a *app) askingPart(ws string, c Card) (Card, bool) {
	if c.State != stateParts {
		return Card{}, false
	}
	parts := a.store.partsOf(ws, c.ID)
	if i := slices.IndexFunc(parts, func(p Card) bool { return p.State == stateAsksYou }); i >= 0 {
		return parts[i], true
	}
	return Card{}, false
}

func (a *app) boardNeeds(ws string, cards []Card, board string) int {
	n := 0
	for _, c := range cards {
		if c.Board == board && a.cardNeedsYou(ws, c) {
			n++
		}
	}
	return n
}

func (a *app) partsTime(ws string, b Board, c Card) []cardTime {
	if c.Split == nil {
		return nil
	}
	var out []cardTime
	derived := partBoard(b, c)
	for _, p := range a.store.partsOf(ws, c.ID) {
		out = append(out, cardTimes(derived, p, a.store.log(ws, p.ID), nil, a.store.requestsOf(ws, p.ID), a.now()))
	}
	return out
}

func (t cardTime) withParts(parts []cardTime) cardTime {
	if len(parts) == 0 {
		return t
	}
	for i := range t.Visits {
		var out []timePart
		for _, p := range t.Visits[i].Parts {
			if p.Kind != partParts {
				out = append(out, p)
				continue
			}
			t.Took += p.To.Sub(p.From)
			for _, span := range partsSpan(p.From, p.To, parts) {
				span.Step = p.Step
				out = append(out, span)
			}
		}
		t.Visits[i].Parts = joinParts(out)
	}
	return t
}

func (a *app) inParts(ws string, b Board, c Card) (note, step string) {
	code, ok := developerStep(b)
	if c.Split == nil || !ok {
		return "", ""
	}
	n := wholeParts(a.store.partsOf(ws, c.ID))
	if n == 0 {
		return "", ""
	}
	return "in " + countNoun(n, "part"), code.ID
}

func partsSpan(from, to time.Time, parts []cardTime) []timePart {
	order := []string{partWork, partWaited, partLimit, partBlocked, partCard, partQueued}
	cuts := []time.Time{from, to}
	var spans []timePart
	for _, t := range parts {
		for _, v := range t.Visits {
			for _, p := range v.Parts {
				p.From, p.To = later(p.From.Truncate(time.Minute), from), earlier(p.To.Truncate(time.Minute), to)
				if p.To.After(p.From) {
					spans = append(spans, p)
					cuts = append(cuts, p.From, p.To)
				}
			}
		}
	}
	slices.SortFunc(cuts, time.Time.Compare)
	var out []timePart
	for i := 1; i < len(cuts); i++ {
		at, end := cuts[i-1], cuts[i]
		if !end.After(at) {
			continue
		}
		rank := len(order) - 1
		for _, p := range spans {
			if k := slices.Index(order, p.Kind); k >= 0 && k < rank && !p.From.After(at) && !p.To.Before(end) {
				rank = k
			}
		}
		out = append(out, timePart{Kind: order[rank], From: at, To: end})
	}
	return joinParts(out)
}

func partsWork(parts []cardTime) time.Duration {
	var d time.Duration
	for _, t := range parts {
		d += t.sums()[partWork]
	}
	return d
}

func (a *app) spendSessions(ws string, b Board, c Card) []spendSession {
	out := a.store.spending(ws, c.ID).Sessions
	code, ok := developerStep(b)
	if c.Split == nil || !ok {
		return out
	}
	seen := map[string]bool{}
	for _, s := range out {
		seen[s.Session] = true
	}
	for _, p := range a.store.partsOf(ws, c.ID) {
		for _, s := range a.store.spending(ws, p.ID).Sessions {
			if seen[s.Session] {
				continue
			}
			seen[s.Session] = true
			s.Step, s.Group = code.ID, groupCode
			out = append(out, s)
		}
	}
	return out
}

func (a *app) partImpact(ws string, old, next Board, cards []Card) []Impact {
	var out []Impact
	for _, c := range cards {
		if c.State != stateParts {
			continue
		}
		was, will := partBoard(old, c), partBoard(next, c)
		for _, i := range impact(was, will, a.store.partsOf(ws, c.ID)) {
			if i.Kind == impactStepRemoved {
				i.After = will.Steps[0].ID
			}
			out = append(out, i)
		}
	}
	return out
}

func (i Impact) no() string {
	if i.Part == 0 {
		return strconv.Itoa(i.Number)
	}
	return strconv.Itoa(i.Number) + "." + strconv.Itoa(i.Part)
}

func (a *app) retroParts(ws string, c Card) string {
	if c.Split == nil {
		return ""
	}
	var p strings.Builder
	p.WriteString("## Its parts\nThe card was built in parts at the same time; each landed in the card's branch.\n")
	var grew []string
	for _, part := range a.store.partsOf(ws, c.ID) {
		returns := 0
		for _, n := range part.Loops {
			returns += n
		}
		fmt.Fprintf(&p, "- %s · planned %s lines · sent back %s", partLine(part), thousands(part.Part.Lines), countNoun(returns, "time"))
		if size := part.Part.Size; size != nil && size.Landed != nil {
			fmt.Fprintf(&p, " · landed with %s lines", thousands(*size.Landed))
			if size.Lines <= maxPartLines && *size.Landed > maxPartLines {
				grew = append(grew, cardNo(part))
			}
		}
		p.WriteByte('\n')
		var posts []Entry
		for _, e := range a.tl.list(ws, part.ID, 0, a.tl.count(ws, part.ID)) {
			if e.Kind == entryPost {
				posts = append(posts, e)
			}
		}
		for _, e := range posts[max(0, len(posts)-retroPartPosts):] {
			fmt.Fprintf(&p, "  - %s\n", clip(entryLine(e), partNotes/6))
		}
	}
	if len(grew) > 0 {
		fmt.Fprintf(&p, "%s passed the limit of %s lines only while landing. Find out why, and say if the plan or the review could have seen it.\n", texts.And(grew), thousands(maxPartLines))
	}
	p.WriteString("Look at the cut too: was the longest chain short, did a part wait for no reason, did two parts touch one file, were the estimates right.\n")
	return p.String()
}
