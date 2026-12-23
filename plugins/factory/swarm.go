package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	partMark     = "~"
	partLandStep = "part-landing"
	partLandWord = "Landing in the branch of #"
)

func partBoardID(live, parent string) string {
	return live + partMark + parent
}

func liveBoard(id string) string {
	live, _, _ := strings.Cut(id, partMark)
	return live
}

func onBoard(b Board, c Card) bool { return liveBoard(c.Board) == liveBoard(b.ID) }

func derivedBoard(id string) bool {
	return strings.Contains(id, partMark)
}

func partBoard(b Board, parent Card) Board {
	b = b.clone()
	out := b
	out.ID, out.Base, out.Pending, out.Risk, out.Ends = partBoardID(b.ID, parent.ID), parent.Branch, nil, nil, ""
	out.EndsProposed, out.PendingBy, out.OnAsk = nil, nil, ""
	out.Steps, out.Moves = nil, nil
	if code, ok := developerStep(b); ok {
		code.SameAgentAs = ""
		out.Steps = append(out.Steps, code)
		if next, ok := mainNext(b, code.ID); ok {
			if review, ok := stepOf(b, next); ok && review.Gate == nil && columnKind(b, review.Column) != columnDone {
				out.Steps = append(out.Steps, review)
			}
		}
	}
	land := Step{ID: partLandStep, Column: columnOf(b, columnMerge)}
	if i := slices.IndexFunc(b.Steps, func(s Step) bool { return s.Gate != nil && s.Gate.Final }); i >= 0 {
		land.ID, land.Column = b.Steps[i].ID, b.Steps[i].Column
	}
	land.Title, land.Gate = partLandWord+cardNo(parent), &Gate{Final: true}
	done := Step{ID: stateDone, Title: "Done", Column: columnOf(b, columnDone)}
	if id, ok := doneStep(b); ok {
		done, _ = stepOf(b, id)
	}
	out.Steps = append(out.Steps, land, done)
	for i := range out.Steps {
		out.Steps[i].Experts = nil
		if out.Steps[i].Gate != nil {
			out.Steps[i].Gate.Committee = nil
		}
	}
	for _, m := range b.Moves {
		if hasStep(out, m.From) && hasStep(out, m.To) {
			out.Moves = append(out.Moves, m)
		}
	}
	for i, s := range out.Steps[1:] {
		if _, ok := mainNext(out, out.Steps[i].ID); !ok {
			out.Moves = append(out.Moves, Move{From: out.Steps[i].ID, To: s.ID})
		}
	}
	return out
}

func cardNo(c Card) string {
	if c.Part == nil {
		return strconv.Itoa(c.Number)
	}
	return strconv.Itoa(c.Number) + "." + strconv.Itoa(c.Part.N)
}

func (c Card) part() int {
	if c.Part == nil {
		return 0
	}
	return c.Part.N
}

func (p Part) over() bool {
	return p.Left != nil
}

func partClosed(c Card) bool {
	return c.State == stateDone || c.Part.over()
}

func (s *store) cardsAll(ws string) []Card {
	return s.cardsWhere(ws, func(Card) bool { return true })
}

func (s *store) cardsOn(ws, board string) []Card {
	return s.cardsWhere(ws, func(c Card) bool { return liveBoard(c.Board) == board })
}

func (s *store) partsOf(ws, parent string) []Card {
	return s.cardsWhere(ws, func(c Card) bool { return c.Part != nil && c.Part.Parent == parent })
}

func (s *store) cardsWhere(ws string, keep func(Card) bool) []Card {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]Card, 0, len(st.cards))
	for _, c := range st.cards {
		if keep(c) {
			out = append(out, c.clone())
		}
	}
	sortCards(out)
	return out
}

type swarm struct {
	Parts                   []Card
	Total, Done, Left, Work int
	Column, Text, Tone      string
	Asks, Bad, Waiting      *Card
	Calm                    bool
	Held, GoOn              int
	Waits                   []CardWait
}

func (a *app) partsNow(ws string, b Board, parent Card) swarm {
	s := swarm{Parts: a.store.partsOf(ws, parent.ID)}
	var open []Card
	stuck, calm := map[string]bool{}, map[string]bool{}
	held := parent.holding(b)
	s.Waits = held
	for _, p := range s.Parts {
		if p.Part.over() {
			s.Left++
			continue
		}
		s.Total++
		switch a.wordOf(ws, parent, p, a.now()).Kind {
		case wordDone:
			s.Done++
			continue
		case wordWork:
			s.Work++
		case wordAsk:
			if s.Asks == nil {
				s.Asks = &p
			}
		case wordBad:
			if s.Bad == nil {
				s.Bad = &p
			}
			stuck[p.ID] = true
		}
		if p.State == stateWaitsForCard && s.Waiting == nil {
			s.Waiting = &p
		}
		if p.State == stateWaitsForCard || p.Part.Started.IsZero() && len(held) > 0 {
			calm[p.ID] = true
			s.Waits = append(s.Waits, p.holding(partBoard(b, parent))...)
		}
		open = append(open, p)
	}
	for range open {
		for _, p := range open {
			stuck[p.ID] = stuck[p.ID] || slices.ContainsFunc(p.Part.After, func(id string) bool { return stuck[id] })
			calm[p.ID] = calm[p.ID] || slices.ContainsFunc(p.Part.After, func(id string) bool { return calm[id] })
		}
	}
	for _, p := range open {
		if calm[p.ID] {
			s.Held++
		}
		if !calm[p.ID] && !stuck[p.ID] {
			s.GoOn++
		}
	}
	s.Calm = parent.State == stateParts && s.Asks == nil && s.Bad == nil && s.Held > 0 && s.GoOn == 0
	return s
}

func (a *app) swarmOf(ws string, b Board, parent Card) swarm {
	s := a.partsNow(ws, b, parent)
	count := strconv.Itoa(s.Done) + " of " + strconv.Itoa(s.Total) + " parts"
	if s.Total == 0 {
		count = "all parts left out"
	}
	s.Column, s.Text = cardColumn(parent, b), count
	switch {
	case parent.State != stateParts:
		s.Text += keySeparator + a.assemblyWord(ws, parent)
	case s.Asks != nil:
		s.Column, s.Text, s.Tone = columnOf(b, columnNeedsYou), cardNo(*s.Asks)+" asks you"+keySeparator+count, toneWarning
	case s.Bad != nil:
		s.Text, s.Tone = cardNo(*s.Bad)+" stuck"+keySeparator+count, "danger"
		if s.GoOn == 0 {
			s.Column = columnOf(b, columnBlocked)
		}
	case s.Held > 0:
		if text := waitTile(a.waitSpots(ws, b, s.Waits), false, s.GoOn, false); text != "" {
			s.Text = text
		} else if s.Waiting != nil {
			s.Text = a.turnWords(ws, *s.Waiting)
		}
		if s.Calm {
			s.Column = columnOf(b, columnBlocked)
		}
	case s.Work > 0:
		s.Text += keySeparator + strconv.Itoa(s.Work) + " at work"
	}
	return s
}

func (s swarm) badText() string {
	why := cmp.Or(s.Bad.Why, "no reason given")
	if s.Bad.State == stateCapReached {
		why = markCapReached
	}
	return fmt.Sprintf("%s stuck · %d of %d parts: %s", cardNo(*s.Bad), s.Done, s.Total, why)
}

func (a *app) stuckCard(ws string, b Board, c Card) bool {
	if c.State != stateParts {
		return stopped(c.State)
	}
	s := a.swarmOf(ws, b, c)
	return !s.Calm && s.Column == columnOf(b, columnBlocked)
}

func (a *app) waitsForCard(ws string, b Board, c Card) bool {
	return c.State == stateWaitsForCard || c.State == stateParts && a.swarmOf(ws, b, c).Calm
}

func (a *app) assemblyWord(ws string, parent Card) string {
	if cl, ok := a.store.claim(ws, parent.ID); ok {
		return a.whoName(ws, cl.Agent) + " at work"
	}
	return inLine
}

func (c Card) assembled(b Board) bool {
	if c.Split == nil || !c.Split.Done || c.State != stateWorking && c.State != stateQueued {
		return false
	}
	code, ok := developerStep(b)
	return ok && code.ID == c.Step
}

func (a *app) columnFor(ws string, c Card, b Board) string {
	if c.State == stateParts {
		return a.swarmOf(ws, b, c).Column
	}
	if _, asks := a.expertAsks(ws, c); asks {
		c.State = stateAsksYou
	}
	return a.cardColumn(c, b)
}
