package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/texts"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentsapi"
)

const (
	needsTimeout   = 5 * time.Second
	factorySection = "factory"
	onTheMac       = "Answer on the Mac · "

	sentNeeds = "needs"
	sentNews  = "news"
	sentStops = "stops"
)

type sentKey struct {
	what      string
	workspace string
}

func (a *app) sendAgents(ctx context.Context, ws string) {
	a.sendNeeds(ctx, ws)
	a.sendNews(ctx, ws)
	a.sendStops(ctx, ws)
}

func (a *app) forgetSent() {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	clear(a.pl.sent)
}

func (a *app) sendChanged(ctx context.Context, key sentKey, value any, send func(context.Context) error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return
	}
	pl := a.pl
	pl.mu.Lock()
	sent, ok := pl.sent[key]
	pl.mu.Unlock()
	if ok && sent == string(raw) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, needsTimeout)
	defer cancel()
	if err := send(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "factory: send %s of %s: %v\n", key.what, key.workspace, err)
		return
	}
	pl.mu.Lock()
	pl.sent[key] = string(raw)
	pl.mu.Unlock()
}

func (a *app) sendNeeds(ctx context.Context, ws string) {
	needs := a.needsWhere(ws, func(Card) bool { return true })
	a.sendChanged(ctx, sentKey{what: sentNeeds, workspace: ws}, needs, func(ctx context.Context) error { return a.exec.SetNeeds(ctx, ws, needs) })
	pl := a.pl
	pl.mu.Lock()
	dot, dotOK := pl.dots[ws]
	pl.mu.Unlock()
	shown := len(slices.DeleteFunc(shownNeeds(needs), func(n Need) bool { return n.To != "" }))
	if dotOK && dot == shown {
		return
	}
	dotCtx, cancel := context.WithTimeout(ctx, needsTimeout)
	defer cancel()
	if err := a.host.SetNeedsYou(dotCtx, ws, factorySection, shown); err != nil {
		fmt.Fprintf(os.Stderr, "factory: set the dock dot of %s: %v\n", ws, err)
		return
	}
	pl.mu.Lock()
	pl.dots[ws] = shown
	pl.mu.Unlock()
}

func (a *app) sendStops(ctx context.Context, ws string) {
	if !a.store.loaded(ws) {
		return
	}
	boards := a.store.boards(ws)
	var logs []cardLog
	for _, c := range a.store.cardsAll(ws, "") {
		if slices.ContainsFunc(boards, func(b Board) bool { return onBoard(b, c) }) {
			logs = append(logs, cardLog{Card: c, Log: a.store.log(ws, c.ID)})
		}
	}
	stops := limitStops(logs, a.now())
	a.sendChanged(ctx, sentKey{what: sentStops, workspace: ws}, stops, func(ctx context.Context) error { return a.exec.SetStops(ctx, ws, stops) })
}

func (a *app) needList(ws string) []Need {
	return shownNeeds(a.needsWhere(ws, func(c Card) bool { return a.waitsForMe(ws, c) }))
}

func shownNeeds(needs []Need) []Need {
	return slices.DeleteFunc(slices.Clone(needs), func(n Need) bool { return n.Held })
}

// needsWhere lists what waits for an answer on the cards that keep takes. Each entry names its person and speaks to them.
func (a *app) needsWhere(ws string, keep func(Card) bool) []Need {
	needs := []Need{}
	for _, b := range a.store.boards(ws) {
		for _, c := range a.store.cardsAll(ws, b.ID) {
			if n, ok := a.needFor(ws, b, c); ok && keep(c) {
				needs = append(needs, n)
			}
		}
	}
	slices.SortStableFunc(needs, needOrder)
	return needs
}

func (a *app) needFor(ws string, b Board, c Card) (Need, bool) {
	who := a.turnOf(ws, c)
	id, isPerson := strings.CutPrefix(string(who), addrPerson+":")
	if !isPerson {
		return a.at(ws, c).needOf(ws, b, c)
	}
	if who != a.myAddress() {
		a = a.readBy(ws, id)
	}
	n, ok := a.at(ws, c).needOf(ws, b, c)
	n.To = id
	return n, ok
}

func (a *app) needOf(ws string, b Board, c Card) (Need, bool) {
	if c.State == stateDone || c.State == stateWontDo {
		return Need{}, false
	}
	step, _ := stepOf(b, c.Step)
	stepTitle := cmp.Or(step.Title, c.Step)
	reqs := a.store.requestsOf(ws, c.ID)
	since := c.Updated
	var what, run, request, waits, wait, reply string
	var answered time.Time
	var doc *AskedDoc
	var talk *agentsapi.NeedTalk
	kind := agentsapi.DecideYours
	seated, expert := a.expertAsks(ws, c)
	if !expert {
		seated, expert = seatQuestion(c, reqs)
	}
	closing, suggested := closeAsked(c, reqs)
	switch {
	case expert:
		_, s := c.liveSeat(seated.Run)
		what, run, since = s.Name()+" asks: "+cmp.Or(seated.Ask, "a question"), seated.Run, seated.Created
		kind, waits, doc, request = agentsapi.DecideQuestion, seated.ID, seated.Doc, seated.toOpen()
	case suggested:
		what, since = closing.Ask, closing.Created
	case c.State == stateAsksYou:
		what = cmp.Or(a.cardAsk(ws, c), "the "+stepTitle+a.voice(" step asks you", " step asks %s"))
		if q, ok := a.cardQuestion(ws, c.ID); ok {
			what = cmp.Or(q.Ask, what)
			run, since, kind, waits, doc, request = q.Run, q.Created, agentsapi.DecideQuestion, q.ID, q.Doc, q.toOpen()
		}
	case c.State == stateWaitsForApproval:
		r, ok := a.store.waitingGate(ws, c)
		if what = gateAsks(stepTitle, r); ok {
			since, kind, waits, wait = r.Created, agentsapi.DecideGate, r.ID, a.waitWords(ws, b, c, r).onPage()
			if answered, reply = a.answeredAt(ws, r); reply != "" {
				what = reply + keySeparator + what
			}
			if r.discussed() {
				now, words := a.needTalk(r)
				talk, what, reply = &now, words, ""
			}
		}
	case c.State == statePRClosed && c.PR != nil:
		what, since = prName(*c.PR)+" was closed without a merge: send the card back or close it", c.PR.EndedAt
	case c.State == statePRClosed:
		what = "the pull request was closed without a merge: send the card back or close it"
	case c.State == stateCapReached:
		kind, waits = agentsapi.DecideCap, c.CapID
		what = "the round cap of " + stepTitle + " is reached: pick the next step"
	default:
		if r, ok := givenBack(b, reqs); ok {
			gate, _ := stepOf(b, r.Step)
			what, since = "the "+cmp.Or(gate.Title, r.Step)+" gate is given back to "+a.whom(), r.Created
			kind, waits, wait = agentsapi.DecideGivenBack, r.ID, a.waitWords(ws, b, c, r).onPage()
			break
		}
		q, ok := a.cardQuestion(ws, c.ID)
		if !ok {
			return Need{}, false
		}
		what, since, run = cmp.Or(q.Ask, "a session of this card asks you"), q.Created, q.Run
		kind, waits, doc = agentsapi.DecideQuestion, q.ID, q.Doc
		if q.docOpen() {
			request = q.ExecRequest
		}
	}
	if _, local := a.exec.TranscriptLink(run); a.me == nil && talk == nil && !suggested && (run == "" || !local) {
		what = onTheMac + what
	}
	n := Need{
		ID:    c.ID,
		Title: cardTitle(c),
		Label: b.Title,
		Text:  what,
		Since: since,
		Run:   run,
		Card:  cardRef(c, b, step),

		Request: request,
		Kind:    kind,
		Waits:   waits,
		Wait:    wait,

		Answered: answered,
		Reply:    titleCase(reply),

		Page:     a.cardTarget(ws, c.ID),
		Question: a.needQuestion(ws, b, c, reqs, kind, what),
	}
	switch {
	case talk != nil:
		n.Talk, n.Question = talk, what
	case suggested && !expert:
		n.Question, n.Closing = askClose, true
	}
	if doc != nil {
		n.Doc, n.Held = doc.State, doc.held()
	}
	if r, ok := a.store.request(ws, waits); ok && isHuman(r.To) && a.waitWords(ws, b, c, r).Timed {
		if at, _ := r.decidesAt(); at != nil {
			n.Deadline, n.DeadlineBy = at, a.shortName(ws, r.Fallback.To)
		}
	}
	return n, true
}

func (a *app) needQuestion(ws string, b Board, c Card, reqs []Request, kind, what string) string {
	switch kind {
	case agentsapi.DecideGate:
		if r, ok := a.store.waitingGate(ws, c); ok {
			return a.gateQuestion(ws, b, c, r)
		}
	case agentsapi.DecideGivenBack:
		r, _ := givenBack(b, reqs)
		return a.givenBackQuestion(b, r)
	case agentsapi.DecideCap:
		return "Out of rounds at " + titleOfStep(b, c.Step) + ". Pick the next step"
	}
	if q, ok := a.cardQuestion(ws, c.ID); ok && kind == agentsapi.DecideQuestion && q.Form != nil {
		if fields := q.Form.Fields; len(fields) > 0 && cmp.Or(fields[0].Text, q.Form.Text, fields[0].Title) != "" {
			return texts.Headline(cmp.Or(fields[0].Text, q.Form.Text), fields[0].Title, len(fields)-1)
		}
	}
	return cmp.Or(texts.Headline(strings.TrimPrefix(what, onTheMac), "", 0), cardTitle(c))
}

// gateAsks is what a gate of this step waits for. A list of cards can wait on a step that has no gate.
func gateAsks(step string, r Request) string {
	switch {
	case r.Cut == nil:
		return "the " + step + " gate waits for your verdict"
	case r.Cut.End && len(r.Cut.Cards) == 0:
		return "the cards of the epic are closed: close it or add a card"
	case r.Cut.End:
		return "the " + step + " step checked the epic and asks how it ends"
	}
	return "the " + step + " step asks to make an epic with " + countNoun(len(r.Cut.Cards), "card")
}

// subject is what the gate of r asks about. The page of the card, its tile and the list Needs you all take the words from it.
func (a *app) subject(ws string, b Board, c Card, r Request, docs []subjectDoc) gateSubject {
	s, _ := stepOf(b, r.Step)
	f := subjectFacts{Step: cmp.Or(s.Title, s.ID), Docs: docs, Code: r.Cut == nil && isFinal(s)}
	if f.Code {
		f.End = cmp.Or(a.endHeading(ws, b, c), a.intoSeen("Merge", landsIn(c, b))+"?")
	}
	out := subjectOf(f)
	switch {
	case r.Cut != nil:
		out.Question = cutQuestion(c, *r.Cut)
	case r.GivenBack:
		out.Question = a.givenBackQuestion(b, r)
	}
	return out
}

// namedDocs are the documents that the agents named for a step, from memory: a list of cards has no time for the disk.
func (a *app) namedDocs(ws string, c Card, entries []Entry, step string) []dossier.NamedVersion {
	have := a.dossiers.Of(ws, c.ID)
	named := have.NamedSince(step, arrivedAt(entries, step))
	if from, _ := docsFrom(entries, step); from != step {
		named = append(named, have.NamedSince(from, arrivedAt(entries, from))...)
	}
	return named
}

func (a *app) gateQuestion(ws string, b Board, c Card, r Request) string {
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	var docs []subjectDoc
	for _, v := range a.namedDocs(ws, c, entries, r.Step) {
		docs = append(docs, subjectDoc{Kind: v.Kind, At: v.At})
	}
	return a.subject(ws, b, c, r, docs).Question
}

func (a *app) givenBackQuestion(b Board, r Request) string {
	return "The " + titleOfStep(b, r.Step) + " gate is given back to " + a.whom()
}

func (a *app) holdsAsk(ws string, c Card) bool {
	return a.asksNow(ws, c) || slices.Contains([]string{stateWaitsForApproval, statePRClosed, stateCapReached}, c.State)
}

func (a *app) givenBackGate(ws string, c Card) (Request, bool) {
	if closed(c.State) || a.holdsAsk(ws, c) {
		return Request{}, false
	}
	b, _ := a.store.board(ws, c.Board)
	return givenBack(b, a.store.requestsOf(ws, c.ID))
}

func hasGate(b Board, step string) bool {
	s, _ := stepOf(b, step)
	return s.Gate != nil
}

func givenBack(b Board, reqs []Request) (Request, bool) {
	for _, r := range slices.Backward(reqs) {
		if r.Kind != requestGate || r.Verdict != nil || !r.GivenBack || !isHuman(r.To) {
			continue
		}
		if hasGate(b, r.Step) {
			return r, true
		}
	}
	return Request{}, false
}
