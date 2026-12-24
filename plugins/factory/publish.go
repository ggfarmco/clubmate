package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"clubmate/pkg/boardwire"
)

const (
	addrPerson = "person"

	commitChars = 9

	markHiddenWait = "a wait between this card and a card on another board changed"
	whyHiddenWait  = "A card on another board that this card waited for did not land. The approval" + yesLost
)

type outgoing struct {
	ws    string
	board string
	who   scrubber
	share boardShare
}

type sendable struct {
	records []boardwire.Record
	files   map[string]sharedFile
}

type drafts struct {
	bodies []boardwire.Body
	files  map[string]sharedFile
}

func (d *drafts) add(body boardwire.Body) { d.bodies = append(d.bodies, body) }

func (d *drafts) seal(who scrubber) (sendable, error) {
	bodies, err := who.clean(d.bodies)
	if err != nil {
		return sendable{}, err
	}
	out := sendable{records: make([]boardwire.Record, 0, len(bodies)), files: d.files}
	for _, body := range bodies {
		rec, err := boardwire.Seal(body)
		if err != nil {
			return sendable{}, err
		}
		out.records = append(out.records, rec)
	}
	return out, nil
}

func (a *app) boardRecords(ctx context.Context, out outgoing) (sendable, error) {
	cards := a.store.cards(out.ws, out.board)
	ids := make([]string, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.ID)
	}
	return a.changedRecords(ctx, out, ids)
}

func (a *app) changedRecords(ctx context.Context, out outgoing, cards []string) (sendable, error) {
	b, ok := a.store.board(out.ws, out.board)
	if !ok {
		return sendable{}, errBoardNotFound
	}
	all := drafts{files: map[string]sharedFile{}}
	all.add(out.wireBoard(b))
	for _, p := range out.share.People {
		if p.State == boardwire.MemberWaiting {
			continue
		}
		all.add(boardwire.Person{ID: p.ID, Board: out.board, Name: p.Name, Colour: p.Colour, Level: p.Level, Removed: p.State == boardwire.MemberRemoved})
	}
	for _, card := range cards {
		one, err := a.cardDrafts(ctx, out, card)
		if errors.Is(err, errCardNotFound) {
			continue
		}
		if err != nil {
			return sendable{}, err
		}
		all.bodies = append(all.bodies, one.bodies...)
		maps.Copy(all.files, one.files)
	}
	agents, err := a.agentDrafts(out)
	if err != nil {
		return sendable{}, err
	}
	all.bodies = append(all.bodies, agents...)
	return all.seal(out.who)
}

func (a *app) cardDrafts(ctx context.Context, out outgoing, card string) (drafts, error) {
	c, ok := a.store.card(out.ws, card)
	if !ok || c.Board != out.board {
		return drafts{}, errCardNotFound
	}
	if err := a.tl.load(ctx, out.ws, card); err != nil {
		return drafts{}, err
	}
	b, ok := a.store.board(out.ws, out.board)
	if !ok {
		return drafts{}, errBoardNotFound
	}
	all := drafts{files: map[string]sharedFile{}}
	wire := out.wireCard(c, a.store.log(out.ws, card))
	if c.State == stateCouncil {
		wire.Waits = a.councilLineIn(out.ws, c, busyOutside)
	}
	a.wireWaits(out, b, c, &wire)
	if cl, ok := a.store.claim(out.ws, card); ok {
		wire.Agent = out.address(cl.Agent)
	}
	if onFinal(b, c) && !closed(c.State) && a.hasOpenRequest(out.ws, card) {
		wire.Hold = wireHold(holdOf(b, c))
	}
	all.add(wire)
	for i, e := range a.tl.list(out.ws, card, 0, a.tl.count(out.ws, card)) {
		all.add(out.wireEntry(card, i, a.maskEntry(out, e)))
	}
	for _, r := range a.store.requestsOf(out.ws, card) {
		all.add(out.wireRequest(r))
	}
	for _, s := range b.Steps {
		docs, err := a.sharedDocs(ctx, out, c, s.ID)
		if err != nil {
			return drafts{}, err
		}
		if len(docs) == 0 {
			continue
		}
		body := boardwire.StepDocs{Board: out.board, Card: card, Step: s.ID}
		for _, d := range docs {
			body.Docs = append(body.Docs, d.Wire)
			for _, f := range d.Files {
				all.files[f.SHA256] = f
			}
		}
		all.add(body)
	}
	kept, err := a.dossierDrafts(ctx, out, c)
	if err != nil {
		return drafts{}, err
	}
	all.bodies = append(all.bodies, kept.bodies...)
	maps.Copy(all.files, kept.files)
	return all, nil
}

func (a *app) agentDrafts(out outgoing) ([]boardwire.Body, error) {
	b, ok := a.store.board(out.ws, out.board)
	if !ok {
		return nil, errBoardNotFound
	}
	named, busy := map[string]bool{}, map[string]bool{}
	note := func(addr Address) {
		if kind, ref, err := ParseAddress(string(addr)); err == nil && kind == addrAgent {
			named[ref] = true
		}
	}
	for _, r := range b.Roles {
		note(r.Filler)
		if r.Agents != nil {
			for _, id := range *r.Agents {
				named[id] = true
			}
		}
	}
	for _, s := range b.Steps {
		if s.Gate != nil {
			note(s.Gate.Decider)
			if s.Gate.Fallback != nil {
				note(s.Gate.Fallback.To)
			}
		}
	}
	for _, c := range a.store.cards(out.ws, out.board) {
		note(c.Requester)
		note(c.BroughtBy)
		for _, e := range a.tl.list(out.ws, c.ID, 0, a.tl.count(out.ws, c.ID)) {
			note(a.maskEntry(out, e).By)
		}
		for _, r := range a.store.requestsOf(out.ws, c.ID) {
			note(r.From)
			note(r.To)
			note(r.Decider)
			if r.Past != nil {
				note(r.Past.By)
			}
		}
		if cl, ok := a.store.claim(out.ws, c.ID); ok {
			note(cl.Agent)
			busy[strings.TrimPrefix(string(cl.Agent), addrAgent+":")] = true
		}
	}
	var all drafts
	for _, ag := range a.store.agents(out.ws) {
		if !named[ag.ID] && !slices.ContainsFunc(b.Roles, func(r Role) bool { return fills(ag, r) }) {
			continue
		}
		all.add(boardwire.Agent{ID: ag.ID, Board: out.board, Name: ag.Name, Roles: slices.Clone(ag.Roles), Busy: busy[ag.ID]})
	}
	return all.bodies, nil
}

func (o outgoing) address(a Address) string {
	if isUserAddress(a) {
		return addrPerson + ":" + o.share.Owner
	}
	if kind, _, _ := ParseAddress(string(a)); kind == addrSession {
		return addrSession + ":" + sessionAgent
	}
	return string(a)
}

func (o outgoing) wireBoard(b Board) boardwire.Board {
	out := boardwire.Board{ID: b.ID, Title: b.Title, Live: b.Live, Version: b.Version, Owner: o.share.Owner, Mac: o.share.Mac, MinReader: boardwire.MinProtocol, OnlyOwner: riskLabels(b.Risk), Ends: b.Ends}
	for _, c := range b.Columns {
		out.Columns = append(out.Columns, boardwire.Column{ID: c.ID, Title: c.Title, Kind: c.Kind})
	}
	for _, s := range b.Steps {
		step := boardwire.Step{ID: s.ID, Title: s.Title, Role: s.Role, Column: s.Column, Kind: s.Kind, Code: s.Code, SameAgentAs: s.SameAgentAs, Experts: slices.Clone(s.Experts)}
		if s.Gate != nil {
			step.Gate = &boardwire.Gate{Decider: o.address(s.Gate.Decider), When: slices.Clone(s.Gate.When), Fallback: o.wireFallback(s.Gate.Fallback), Final: s.Gate.Final}
			if m := s.Gate.Committee; m != nil {
				step.Gate.Committee = &boardwire.Committee{Roles: slices.Clone(m.Roles), Rule: m.Rule}
			}
		}
		out.Steps = append(out.Steps, step)
	}
	for _, m := range b.Moves {
		out.Moves = append(out.Moves, boardwire.Move{From: m.From, To: m.To, Back: m.Back, Cap: m.Cap})
	}
	for _, r := range b.Roles {
		role := boardwire.Role{ID: r.ID, Title: r.Title, Filler: o.address(r.Filler)}
		if r.Agents != nil {
			ids := slices.Clone(*r.Agents)
			role.Agents = &ids
		}
		out.Roles = append(out.Roles, role)
	}
	return out
}

func (o outgoing) wireFallback(f *Fallback) *boardwire.Fallback {
	if f == nil {
		return nil
	}
	return &boardwire.Fallback{After: f.After.String(), To: o.address(f.To)}
}

func wireState(state string) string {
	switch state {
	case stateParts:
		return stateWorking
	case stateWaitsForCard:
		return stateQueued
	}
	return state
}

func (o outgoing) wireCard(c Card, log []spell) boardwire.Card {
	out := boardwire.Card{
		ID: c.ID, Board: c.Board, Number: c.Number, Title: c.Title, Text: c.Text, AcceptWhen: c.AcceptWhen,
		Conditions: slices.Clone(c.Conditions), Step: c.Step, State: wireState(c.State), Column: c.Column, Draft: c.Draft, Priority: c.Priority,
		Requester: o.address(c.Requester), BroughtBy: o.address(c.BroughtBy), Loops: maps.Clone(c.Loops),
		Since: c.Since, Updated: c.Updated, Opened: c.Opened, BoardVersion: c.BoardVersion,
		Ask: c.Ask, Why: c.Why, Waits: waitsOutside(c), LimitBack: c.LimitBack,
		Marks: boardwire.Marks{DecidedForOwner: c.Marks.DecidedForYou},
	}
	if s := c.Marks.SkippedByHand; s != nil {
		out.Marks.SkippedByHand = &boardwire.Skip{By: o.address(s.By), At: s.At, Gate: s.Gate}
	}
	if e := c.Ended; e != nil {
		out.Ended = &boardwire.Ended{Why: e.Why, Reason: e.Reason, By: o.address(e.By), At: e.At, Stopped: e.Stopped}
	}
	if l := c.Landing; l != nil {
		out.Landed = &boardwire.Landed{Go: l.Go, Waits: l.Waits, Gateless: l.Gateless, Commit: l.Commit[:min(len(l.Commit), commitChars)], At: l.At, Reverted: l.Reverted, ByOwner: l.ByUser, Ends: l.Ends}
	}
	out.PR, out.RevertPR = wirePR(c.PR), wirePR(c.RevertPR)
	for _, at := range c.Attachments {
		out.Attachments = append(out.Attachments, boardwire.Attachment{Kind: at.Kind, Title: at.Title})
	}
	for _, s := range log {
		sp := boardwire.Spell{At: s.At, Step: s.Step, State: wireState(s.State), Held: s.State == stateWaitsForCard}
		if s.Limit != nil {
			sp.Limit = &boardwire.SpellLimit{Runtime: s.Limit.Runtime, Name: s.Limit.Name, Reset: s.Limit.Reset}
		}
		out.Log = append(out.Log, sp)
	}
	return out
}

func (a *app) offBoard(out outgoing, card string) bool {
	on, ok := a.store.card(out.ws, card)
	return !ok || !onBoard(Board{ID: out.board}, on)
}

func (a *app) wireWaits(out outgoing, b Board, c Card, wire *boardwire.Card) {
	if closed(c.State) {
		return
	}
	for _, w := range c.openWaits() {
		if !a.offBoard(out, w.Card) {
			wire.After = append(wire.After, boardwire.Wait{Card: w.Card, Number: w.No, Step: w.Step, At: w.At})
		} else if holds(b, w, c.Step) {
			wire.WaitsOutside++
		}
	}
	for _, w := range a.awaitedBy(out.ws, c) {
		if a.offBoard(out, w.Card.ID) {
			wire.AwaitedOutside++
		}
	}
	wire.Held = a.waitsForCard(out.ws, b, c)
	held := c.holding(b)
	switch {
	case !wire.Held:
	case len(held) == 0:
		wire.Waits = goesOnSoon
	case wire.WaitsOutside > 0:
		wire.Waits = leadWaitsFor + hiddenCards(len(held))
	default:
		wire.Waits = leadWaitsFor + waitNames(held)
	}
}

func (a *app) maskEntry(out outgoing, e Entry) Entry {
	if !slices.ContainsFunc(e.Cards, func(card string) bool { return a.offBoard(out, card) }) {
		return e
	}
	if e.Kind == entryMove {
		e.Why = whyHiddenWait
		return e
	}
	e.Text, e.Why = markHiddenWait, ""
	if !isUserAddress(e.By) {
		e.By = ""
	}
	return e
}

func wirePR(p *PullRequest) *boardwire.PullRequest {
	if p == nil {
		return nil
	}
	out := &boardwire.PullRequest{
		Kind: p.Kind, Host: p.Host, Number: p.Number, URL: p.URL, State: p.State, Title: p.Title, Base: p.Base, Draft: p.Draft,
		Ready: p.Ready, Conflict: p.Conflict, Checks: p.Checks, Failed: len(p.Failed), Review: p.Review,
		OpenedAt: p.OpenedAt, EndedAt: p.EndedAt, ReadAt: p.ReadAt,
	}
	if p.Review == reviewChanges && !slices.Contains(p.stuck(), stuckChanges) {
		out.Review = reviewNone
	}
	if p.Unread != nil {
		out.UnreadSince = p.Unread.Since
	}
	return out
}

func (o outgoing) wireEntry(card string, position int, e Entry) boardwire.Entry {
	out := boardwire.Entry{
		ID: e.ID, Board: o.board, Card: card, Position: position, At: e.At, By: o.address(e.By), Kind: e.Kind,
		From: e.From, To: e.To, Step: e.Step, Why: e.Why, Text: e.Text, Back: e.Back, ByFallback: e.ByFallback,
		Council: e.Council, Role: e.Role, Word: e.Word,
	}
	if e.Kind == entryRetro {
		out.Why, out.Text = "", ""
	}
	return out
}

func (o outgoing) wireRequest(r Request) boardwire.Request {
	out := boardwire.Request{
		ID: r.ID, Board: o.board, Card: r.Card, Step: r.Step, Kind: r.Kind, From: o.address(r.From), To: o.address(r.To), Decider: o.address(r.Decider),
		Created: r.Created, Deadline: r.Deadline, Fallback: o.wireFallback(r.Fallback), Paused: r.Paused, PausedLeft: r.PausedLeft,
		WaitsForLimit: r.WaitsForLimit, LimitBack: r.LimitBack, GivenBack: r.GivenBack, NoFallback: r.NoFallback, Ask: r.Ask, Question: wireQuestion(r.Form),
		Answered: o.wireAnswer(r), Docs: r.Docs.wire(), DocsAtOpen: r.DocsAtOpen.wire(),
	}
	if v := r.Verdict; v != nil {
		out.Verdict = &boardwire.Verdict{Kind: v.Kind, To: v.To, Notes: v.Notes, By: o.address(v.By), At: v.At, ByFallback: v.ByFallback}
	}
	if p := r.Past; p != nil {
		out.Past = &boardwire.Past{By: o.address(p.By), At: p.At, Kind: p.Kind}
	}
	return out
}

func wireHold(h hold) *boardwire.Hold {
	if h.Kind == holdNone {
		return nil
	}
	out := &boardwire.Hold{Kind: h.Kind, Err: h.Err}
	for _, m := range h.Marks {
		out.Marks = append(out.Marks, boardwire.HoldMark{Label: m.Label, Path: m.Path})
	}
	return out
}

func wireQuestion(q *Question) *boardwire.Question {
	if q == nil {
		return nil
	}
	out := &boardwire.Question{Text: q.Text, Elsewhere: q.Elsewhere}
	for _, f := range q.Fields {
		field := boardwire.QuestionField{Key: f.Key, Kind: f.Kind, Title: f.Title, Text: f.Text, Other: f.Other}
		for _, opt := range f.Options {
			field.Options = append(field.Options, boardwire.QuestionOption{Value: opt.Value, Label: opt.Label, Description: opt.Description})
		}
		out.Fields = append(out.Fields, field)
	}
	return out
}
