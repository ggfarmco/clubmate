package main

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

const (
	mostViewBytes   = 32 << 20
	weightOfPart    = 400
	mostViewCards   = 5000
	mostViewEntries = 20_000
	mostViewParts   = 500

	viewTemplate  = "team"
	namelessOwner = "The owner"
)

var (
	errBoardTooLarge = errors.New("this board is too large for this Clubmate")
	errBoardBroken   = errors.New("this Clubmate cannot show this board")
	errBoardNewer    = errors.New("update Clubmate to see this board")
	errWatchOnly     = errors.New("you can only read this board")
)

type watching struct {
	main   *app
	ws     string
	board  string
	server string
	me     string
	owner  boardwire.Person
	people []boardwire.Person
	docs   map[string][]sharedPaper

	dossiers map[string]dossier.Dossier
}

type lens struct {
	me    string
	board string
	now   time.Time
}

type noStorage struct{}

func (noStorage) StorageList(context.Context, string) ([]string, error) { return nil, nil }
func (noStorage) StorageGet(context.Context, string, any) (bool, error) { return false, nil }
func (noStorage) StorageSet(context.Context, string, any) error         { return errWatchOnly }
func (noStorage) StorageDelete(context.Context, string) error           { return errWatchOnly }
func (noStorage) StorageDeletePrefix(context.Context, string) error     { return errWatchOnly }

type noExecutor struct{}

func (noExecutor) StartStep(context.Context, StepStart) (Run, error)   { return Run{}, errWatchOnly }
func (noExecutor) Deliver(context.Context, Delivery) error             { return errWatchOnly }
func (noExecutor) Reopen(context.Context, string) error                { return errWatchOnly }
func (noExecutor) Answer(context.Context, string, string, Reply) error { return errWatchOnly }
func (noExecutor) AskDoc(context.Context, string, string, string) (AskDocPage, error) {
	return AskDocPage{}, errWatchOnly
}
func (noExecutor) AskPress(context.Context, pluginsdk.UIEvent, string, AskPress) error {
	return errWatchOnly
}
func (noExecutor) AskEvent(context.Context, pluginsdk.UIEvent, string, string, string, string) (AskReply, error) {
	return AskReply{}, errWatchOnly
}
func (noExecutor) AskWait(string) *agentsapi.AskWait { return nil }
func (noExecutor) AnswerOf(context.Context, string, string) (agentsapi.Asked, error) {
	return agentsapi.Asked{}, errWatchOnly
}
func (noExecutor) Look(string)                        {}
func (noExecutor) TranscriptLink(string) (Link, bool) { return Link{}, false }
func (noExecutor) Agents(context.Context, string) (agentpick.Catalog, error) {
	return agentpick.Catalog{}, errWatchOnly
}
func (noExecutor) OpenSession(context.Context, string, bool) (any, error) { return nil, errWatchOnly }
func (noExecutor) OpenTimes(context.Context, string, string, bool) (any, error) {
	return nil, errWatchOnly
}
func (noExecutor) Branches(context.Context, string, string) (BranchList, error) {
	return BranchList{}, errWatchOnly
}

func (noExecutor) OpenBase(context.Context, string, string, string) (Place, error) {
	return Place{}, errWatchOnly
}

func (noExecutor) Measure(context.Context, string, string) (Measure, error) {
	return Measure{}, errWatchOnly
}

func (noExecutor) RemoveWorktree(context.Context, string) error { return errWatchOnly }
func (noExecutor) Diff(context.Context, string, string) (DiffStat, error) {
	return DiffStat{}, errWatchOnly
}
func (noExecutor) ReadDiff(context.Context, string, string) (DiffStat, error) {
	return DiffStat{}, errWatchOnly
}
func (noExecutor) Capacity(string) CapacityState                          { return CapacityState{} }
func (noExecutor) Runtimes(context.Context, string, string) []RuntimeInfo { return nil }
func (noExecutor) RuntimesNow(string, string) ([]RuntimeInfo, bool)       { return nil, false }
func (noExecutor) PutResult(context.Context, string, ResultWords) error   { return errWatchOnly }
func (noExecutor) Result(context.Context, string) (sdui.Node, error) {
	return sdui.Node{}, errWatchOnly
}
func (noExecutor) Findings(context.Context, string, []string) ([]dayretro.Finding, error) {
	return nil, errWatchOnly
}
func (noExecutor) Land(context.Context, string, string, string) error { return errWatchOnly }
func (noExecutor) Stop(context.Context, string) error                 { return errWatchOnly }
func (noExecutor) Tell(context.Context, string)                       {}
func (noExecutor) CloseDone(context.Context, string) (bool, error)    { return false, errWatchOnly }
func (noExecutor) RunsOf(string) []string                             { return nil }
func (noExecutor) CardSession(string) (CardSession, bool)             { return CardSession{}, false }
func (noExecutor) Turn(string) int                                    { return 0 }
func (noExecutor) TurnOver(context.Context, string) (bool, error)     { return false, errWatchOnly }
func (noExecutor) Events() <-chan ExecEvent                           { return nil }
func (noExecutor) Changed(context.Context, string, string) (string, []string, error) {
	return "", nil, errWatchOnly
}
func (noExecutor) ReviewBases(context.Context, string, string, []string) (ReviewBases, error) {
	return ReviewBases{}, errWatchOnly
}
func (noExecutor) Asked(string) bool                                 { return true }
func (noExecutor) AskPR(context.Context, string, string) error       { return errWatchOnly }
func (noExecutor) Access(context.Context, PRPlace) (PRAccess, error) { return PRAccess{}, errWatchOnly }
func (noExecutor) OpenPR(context.Context, PROpen) (PROpened, error)  { return PROpened{}, errWatchOnly }
func (noExecutor) ReadPR(context.Context, PRPlace, PullRequest) (forgePR, error) {
	return forgePR{}, errWatchOnly
}
func (noExecutor) Unpushed(context.Context, PRPlace, string) (int, error) { return 0, errWatchOnly }
func (noExecutor) Undo(context.Context, PRPlace, PullRequest) (Undo, error) {
	return Undo{}, errWatchOnly
}
func (noExecutor) DropBranch(context.Context, PRPlace, PullRequest) (*LeftWork, error) {
	return nil, errWatchOnly
}
func (noExecutor) SetNews(context.Context, string, News) ([]agentsapi.NewsRead, error) {
	return nil, errWatchOnly
}
func (noExecutor) LiveLine(string) string      { return "" }
func (noExecutor) RunOf(string) (string, bool) { return "", false }
func (noExecutor) RunFor(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}
func (noExecutor) Works(string, string) bool   { return false }
func (noExecutor) Talk(string) (TalkNow, bool) { return TalkNow{}, false }
func (noExecutor) SetTalk(context.Context, string, agentsapi.CardDiscussion) error {
	return errWatchOnly
}
func (noExecutor) Adopt(context.Context, string, string, string) (string, error) {
	return "", errWatchOnly
}

func (noExecutor) AskUser(context.Context, string, agentsapi.PluginAskArgs) (agentsapi.PluginAskReply, error) {
	return agentsapi.PluginAskReply{}, errWatchOnly
}
func (noExecutor) ForgetAsk(context.Context, string, string, string) error { return errWatchOnly }
func (noExecutor) Prompt(context.Context, string, string, string) error    { return errWatchOnly }

func (noExecutor) SetNeeds(context.Context, string, []Need, []string) error { return errWatchOnly }
func (noExecutor) SetStops(context.Context, string, []agentsapi.CardStop) error {
	return errWatchOnly
}

func newViewer(main *app, lk link, bodies []boardwire.Body) (*app, error) {
	g := &watching{main: main, ws: lk.Workspace, board: lk.Board, server: lk.Server, me: lk.Person, docs: map[string][]sharedPaper{}, dossiers: map[string]dossier.Dossier{}}
	l := lens{me: lk.Person, board: lk.Board, now: main.now()}
	st := emptyState()
	entries := map[string]map[int]Entry{}
	var requests []boardwire.Request
	var docs []boardwire.StepDocs
	owner := ""
	for _, body := range bodies {
		switch r := body.(type) {
		case boardwire.Board:
			b, err := l.toBoard(r)
			if err != nil {
				return nil, err
			}
			st.boards[b.ID], owner = b, r.Owner
		case boardwire.Card:
			if c, ok := l.toCard(r); ok {
				st.cards[c.ID] = c
				st.logs[c.ID] = l.toLog(r.Log)
				if at := l.address(r.Agent); at != "" {
					st.claims[c.ID] = claim{Card: c.ID, Step: c.Step, Agent: at, At: c.Updated}
				}
			}
		case boardwire.Entry:
			if e, ok := l.toEntry(r); ok {
				if entries[r.Card] == nil {
					entries[r.Card] = map[int]Entry{}
				}
				entries[r.Card][r.Position] = e
				if len(entries[r.Card]) > mostViewEntries {
					return nil, errBoardTooLarge
				}
			}
		case boardwire.Request:
			requests = append(requests, r)
		case boardwire.Agent:
			if idPattern.MatchString(r.ID) {
				st.agents[r.ID] = Agent{ID: r.ID, Name: cmp.Or(boardwire.CleanName(r.Name), "An agent"), Roles: r.Roles, NotesMoved: true}
			}
		case boardwire.Person:
			r.Name = boardwire.CleanName(r.Name)
			if !slices.Contains(personColours, r.Colour) {
				r.Colour = ""
			}
			g.people = append(g.people, r)
		case boardwire.StepDocs:
			docs = append(docs, r)
		case boardwire.Dossier:
			g.dossiers[r.Card], g.docs[boardwire.KindDossier+"/"+r.Card] = l.toDossier(r)
		}
	}
	b, ok := st.boards[lk.Board]
	switch {
	case !ok:
		return nil, errBoardBroken
	case len(st.cards) > mostViewCards:
		return nil, errBoardTooLarge
	}
	g.owner = g.person(owner)
	g.owner.ID, g.owner.Name = owner, cmp.Or(g.owner.Name, namelessOwner)
	for _, r := range requests {
		if _, known := st.cards[r.Card]; known && idPattern.MatchString(r.ID) {
			st.requests[r.ID] = l.toRequest(r)
		}
	}
	for _, d := range docs {
		g.docs[d.Card+"/"+d.Step] = papersOf(d.Docs)
	}

	v := &app{appState: &appState{now: main.now, exec: noExecutor{}, ui: main.ui, prs: newPRs(), uiHost: main.uiHost, people: newRosters(), notes: newNoteCache(), engines: main.engines, editors: main.editors, guest: g}}
	refuse := func(context.Context, string, string) error { return errWatchOnly }
	v.store = newStore(noStorage{}, main.now)
	v.store.guard = refuse
	v.store.state[lk.Workspace] = st
	v.tl = newTimeline(noStorage{}, main.now, v.boardOf)
	v.tl.guard = refuse
	v.fillTimeline(b.ID, st.cards, entries)
	return v, nil
}

func (a *app) fillTimeline(board string, cards map[string]Card, entries map[string]map[int]Entry) {
	type placed struct {
		ref JournalRef
		at  time.Time
	}
	var all []placed
	for card := range cards {
		line := &cardLine{loaded: true}
		for _, pos := range slices.Sorted(maps.Keys(entries[card])) {
			e := entries[card][pos]
			line.entries = append(line.entries, e)
			all = append(all, placed{ref: JournalRef{Card: card, Entry: e.ID}, at: e.At})
		}
		a.tl.cards.Store(a.guest.ws+"/"+card, line)
	}
	slices.SortStableFunc(all, func(x, y placed) int {
		return cmp.Or(x.at.Compare(y.at), strings.Compare(x.ref.Card, y.ref.Card))
	})
	idx := &journalIndex{loaded: true, checked: true, have: map[string]bool{}}
	for _, p := range all {
		idx.refs = append(idx.refs, p.ref)
		idx.have[p.ref.Entry] = true
	}
	a.tl.boards.Store(a.guest.ws+"/"+board, idx)
}

func (g *watching) person(id string) boardwire.Person {
	i := slices.IndexFunc(g.people, func(p boardwire.Person) bool { return p.ID == id })
	if i < 0 {
		return boardwire.Person{}
	}
	return g.people[i]
}

func (g *watching) nameOf(id string) string {
	if id == g.owner.ID {
		return g.owner.Name
	}
	return g.person(id).Name
}

func (g *watching) mine() bool { return g.owner.ID == g.me }

func (l lens) address(raw string) Address {
	kind, ref, err := ParseAddress(raw)
	switch {
	case err != nil || kind == addrUser:
		return ""
	case kind == addrPerson && ref == l.me:
		return userLocal
	}
	return Address(raw)
}

func (l lens) at(t time.Time) time.Time {
	if t.After(l.now) {
		return l.now
	}
	return t
}

func (l lens) title(s string) string {
	r := []rune(strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)), " "))
	if len(r) <= maxTitle {
		return string(r)
	}
	return string(r[:maxTitle-1]) + "…"
}

func (l lens) fallback(f *boardwire.Fallback) *Fallback {
	if f == nil {
		return nil
	}
	after, err := time.ParseDuration(f.After)
	to := l.address(f.To)
	if err != nil || after < 0 || to == "" {
		return nil
	}
	return &Fallback{After: after, To: to}
}

func (l lens) toBoard(in boardwire.Board) (Board, error) {
	if in.MinReader > boardwire.Protocol {
		return Board{}, errBoardNewer
	}
	if len(in.Columns) > mostViewParts || len(in.Steps) > mostViewParts || len(in.Moves) > mostViewParts || len(in.Roles) > mostViewParts {
		return Board{}, errBoardTooLarge
	}
	if in.ID != l.board {
		return Board{}, errBoardBroken
	}
	out := Board{ID: in.ID, Title: cmp.Or(l.title(in.Title), nameBoard), Template: viewTemplate, Live: in.Live, Version: in.Version, Ends: in.Ends}
	for _, c := range in.Columns {
		if !idPattern.MatchString(c.ID) {
			return Board{}, errBoardBroken
		}
		out.Columns = append(out.Columns, Column{ID: c.ID, Title: l.title(c.Title), Kind: c.Kind})
	}
	for _, r := range in.Roles {
		if !idPattern.MatchString(r.ID) {
			return Board{}, errBoardBroken
		}
		role := Role{ID: r.ID, Title: cmp.Or(l.title(r.Title), r.ID), Filler: l.address(r.Filler)}
		if r.Agents != nil {
			role.Agents = agentSet(*r.Agents)
		}
		out.Roles = append(out.Roles, role)
	}
	for _, s := range in.Steps {
		if !idPattern.MatchString(s.ID) || !slices.ContainsFunc(out.Columns, func(c Column) bool { return c.ID == s.Column }) {
			return Board{}, errBoardBroken
		}
		step := Step{ID: s.ID, Title: l.title(s.Title), Role: s.Role, Column: s.Column, Kind: s.Kind, Code: s.Code, SameAgentAs: s.SameAgentAs, Experts: l.seatRoles(s.Experts)}
		if s.Gate != nil {
			step.Gate = &Gate{Decider: l.address(s.Gate.Decider), When: s.Gate.When, Fallback: l.fallback(s.Gate.Fallback), Final: s.Gate.Final, Committee: l.committee(s.Gate.Committee)}
		}
		out.Steps = append(out.Steps, step)
	}
	for _, m := range in.Moves {
		out.Moves = append(out.Moves, Move{From: m.From, To: m.To, Back: m.Back, Cap: m.Cap})
	}
	for _, label := range in.OnlyOwner[:min(len(in.OnlyOwner), maxRiskRules)] {
		out.Risk = append(out.Risk, RiskRule{Label: l.title(label)})
	}
	return out, nil
}

func (l lens) toCard(in boardwire.Card) (Card, bool) {
	if !id.Valid("fc", in.ID) || in.Board != l.board {
		return Card{}, false
	}
	out := Card{
		ID: in.ID, Board: in.Board, Number: in.Number, Title: l.title(in.Title), Text: in.Text, AcceptWhen: in.AcceptWhen,
		Conditions: in.Conditions, Step: in.Step, State: in.State, Column: in.Column, Draft: in.Draft, Priority: in.Priority,
		Requester: l.address(in.Requester), BroughtBy: l.address(in.BroughtBy), Loops: in.Loops,
		Since: l.at(in.Since), Updated: l.at(in.Updated), Opened: l.at(in.Opened), BoardVersion: in.BoardVersion,
		Ask: in.Ask, Why: in.Why, Waits: in.Waits, LimitBack: in.LimitBack,
		Marks: Marks{DecidedForYou: in.Marks.DecidedForOwner},
	}
	if s := in.Marks.SkippedByHand; s != nil {
		out.Marks.SkippedByHand = &Skip{By: l.address(s.By), At: l.at(s.At), Gate: s.Gate}
	}
	if e := in.Ended; e != nil {
		out.Ended = &Ended{Why: e.Why, Reason: e.Reason, By: l.address(e.By), At: l.at(e.At), Stopped: e.Stopped}
	}
	if d := in.Landed; d != nil {
		out.Landing = &Landing{Go: d.Go, Waits: d.Waits, Gateless: d.Gateless, Commit: d.Commit, At: l.at(d.At), Reverted: d.Reverted, ByUser: d.ByOwner, Ends: d.Ends}
	}
	out.PR, out.RevertPR = l.toPR(in.PR), l.toPR(in.RevertPR)
	out.held = l.hold(in.Hold)
	l.waits(in, &out)
	for _, at := range in.Attachments {
		out.Attachments = append(out.Attachments, Attachment{Kind: at.Kind, Title: l.title(at.Title)})
	}
	return out, true
}

func (l lens) waits(in boardwire.Card, out *Card) {
	if in.Held {
		out.State = stateWaitsForCard
	}
	for _, w := range in.After[:min(len(in.After), maxCardWaits)] {
		if id.Valid("fc", w.Card) {
			out.After = append(out.After, CardWait{Card: w.Card, No: w.Number, Step: w.Step, At: l.at(w.At)})
		}
	}
	out.waitsOut, out.awaitedOut = min(max(in.WaitsOutside, 0), maxCardWaits), min(max(in.AwaitedOutside, 0), mostViewCards)
}

func (l lens) toPR(in *boardwire.PullRequest) *PullRequest {
	if in == nil {
		return nil
	}
	out := &PullRequest{
		forgePR: forgePR{
			Number: in.Number, URL: safeURL(in.URL), State: in.State, Title: l.title(in.Title), Base: l.title(in.Base), Draft: in.Draft,
			Ready: in.Ready, Conflict: in.Conflict, Checks: in.Checks, Review: in.Review,
		},
		Kind: in.Kind, Host: l.title(in.Host), OpenedAt: l.at(in.OpenedAt), EndedAt: l.at(in.EndedAt), ReadAt: l.at(in.ReadAt),
	}
	if n := min(max(in.Failed, 0), maxForgeChecks); n > 0 {
		out.Failed = make([]forgeCheck, n)
	}
	if !in.UnreadSince.IsZero() {
		out.Unread = &PRUnread{Since: l.at(in.UnreadSince)}
	}
	return out
}

func (l lens) hold(in *boardwire.Hold) *hold {
	if in == nil {
		return &hold{}
	}
	out := &hold{Kind: in.Kind, Err: in.Err}
	for _, m := range in.Marks[:min(len(in.Marks), maxRiskRules)] {
		out.Marks = append(out.Marks, RiskMark{Label: l.title(m.Label), Path: l.title(m.Path)})
	}
	return out
}

func (l lens) toLog(in []boardwire.Spell) []spell {
	out := make([]spell, 0, len(in))
	for _, s := range in {
		sp := spell{At: l.at(s.At), Step: s.Step, State: s.State}
		if s.Held {
			sp.State = stateWaitsForCard
		}
		if s.Limit != nil {
			sp.Limit = &agentsapi.Limit{Runtime: l.title(s.Limit.Runtime), Name: l.title(s.Limit.Name), Reset: s.Limit.Reset}
		}
		out = append(out, sp)
	}
	return out
}

func (l lens) toEntry(in boardwire.Entry) (Entry, bool) {
	if !idPattern.MatchString(in.ID) || in.Position < 0 {
		return Entry{}, false
	}
	return Entry{
		ID: in.ID, At: l.at(in.At), By: l.address(in.By), Kind: in.Kind, From: in.From, To: in.To, Step: in.Step,
		Why: in.Why, Text: in.Text, Back: in.Back, ByFallback: in.ByFallback,
		Council: l.id(in.Council), Role: l.id(in.Role), Word: l.word(in.Word),
	}, true
}

func (l lens) id(s string) string {
	if !idPattern.MatchString(s) {
		return ""
	}
	return s
}

func (l lens) word(s string) string {
	if !slices.Contains(councilWords, s) {
		return ""
	}
	return s
}

func (l lens) seatRoles(in []string) []string {
	return slices.DeleteFunc(slices.Clone(in[:min(len(in), mostSeats)]), func(s string) bool { return l.id(s) == "" })
}

func (l lens) committee(in *boardwire.Committee) *Committee {
	if in == nil || !slices.Contains(councilRules, in.Rule) {
		return nil
	}
	return &Committee{Roles: l.seatRoles(in.Roles), Rule: in.Rule}
}

func (l lens) toRequest(in boardwire.Request) Request {
	out := Request{
		ID: in.ID, Card: in.Card, Step: in.Step, Kind: in.Kind, From: l.address(in.From), To: l.address(in.To), Decider: l.address(in.Decider),
		Fallback: l.fallback(in.Fallback), Created: l.at(in.Created), Deadline: in.Deadline, Paused: in.Paused, PausedLeft: in.PausedLeft,
		WaitsForLimit: in.WaitsForLimit, LimitBack: in.LimitBack, GivenBack: in.GivenBack, NoFallback: in.NoFallback, Ask: in.Ask, Form: questionOf(in.Question), Read: true,
		Docs: l.gateDocs(in.Docs), DocsAtOpen: l.gateDocs(in.DocsAtOpen),
	}
	if v := in.Verdict; v != nil {
		out.Verdict = &Verdict{Kind: v.Kind, To: v.To, Notes: v.Notes, By: l.address(v.By), At: l.at(v.At), ByFallback: v.ByFallback}
	}
	if a := in.Answered; a != nil {
		out.Answer = &RequestAnswer{State: a.State, By: string(l.address(a.By)), At: l.at(a.At)}
	}
	if p := in.Past; p != nil {
		out.Past = &PastDecision{By: l.address(p.By), At: l.at(p.At), Kind: p.Kind}
	}
	return out
}

func questionOf(q *boardwire.Question) *Question {
	if q == nil {
		return nil
	}
	out := &Question{Text: q.Text, Elsewhere: q.Elsewhere}
	for _, f := range q.Fields {
		field := QuestionField{Key: f.Key, Kind: f.Kind, Title: f.Title, Text: f.Text, Other: f.Other}
		for _, o := range f.Options {
			field.Options = append(field.Options, QuestionOption{Value: o.Value, Label: o.Label, Description: o.Description})
		}
		out.Fields = append(out.Fields, field)
	}
	return out
}
