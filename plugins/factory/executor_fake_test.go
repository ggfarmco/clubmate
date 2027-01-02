package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

type fakeExecutor struct {
	mu          sync.Mutex
	Starts      []StepStart
	Delivers    []Delivery
	Reopens     []string
	OnReopen    func()
	OnDeliver   func()
	DeliverErr  error
	OpenErr     error
	Made        []EpicBase
	MakeBaseErr error
	Unmerged    map[string]bool
	MergedErr   error
	Answers     []fakeAnswer
	Lands       []string
	LandMore    []string
	Needs       map[string][]Need
	Said        *StepResult
	NeedSets    int
	StartErr    error
	Stops       []string
	StopErr     error
	Caps        map[string]CapacityState
	Rts         []RuntimeInfo
	RtsCold     bool
	Opens       []string
	Links       map[string]Link
	Diffs       map[string]DiffStat
	Lists       map[dossier.Span]dossier.FileList
	Callers     map[string]string
	Tells       []string
	Questions   map[string]agentsapi.Question
	PersonErr   error
	Resting     map[string]bool

	Turns     map[string]int
	TurnsOver map[string]bool
	StaysOpen bool

	Tips         map[string]string
	Files        map[string][]string
	ChangedErr   error
	ChangedHang  map[string]bool
	ChangedCalls int

	Local, Origin []string
	BranchesErr   error
	Bases         []string
	OpenBaseErr   error

	PRAsks    []string
	PROpens   []PROpen
	PRReads   []int
	Reads     map[int]forgePR
	Who       PRAccess
	AccessErr error
	OpenPRErr error
	ReadPRErr error
	UndoErr   error
	Undone    Undo
	Dropped   []string

	Waits     map[string]*agentsapi.AskWait
	Closes    []string
	AskPages  map[string]AskDocPage
	AskEvents []string
	AskMoved  string
	Presses   []AskPress
	Asks      map[string]agentsapi.Asked
	AskErr    error

	Talks    map[string]TalkNow
	TalkSets []agentsapi.CardDiscussion

	On map[string]runsOn

	events chan ExecEvent
}

type fakeAnswer struct {
	Run, Request, Text string
	Fields             []FieldAnswer
}

var _ Executor = (*fakeExecutor)(nil)

func newFakeExecutor() *fakeExecutor {
	return &fakeExecutor{
		Needs:     map[string][]Need{},
		Questions: map[string]agentsapi.Question{},
		Resting:   map[string]bool{},
		Caps:      map[string]CapacityState{},
		Links:     map[string]Link{},
		Diffs:     map[string]DiffStat{},
		Callers:   map[string]string{},
		Talks:     map[string]TalkNow{},
		Who:       PRAccess{Kind: forgeGitHub, Host: hostGitHub, Path: "acme/shop", Account: "sam"},
		events:    make(chan ExecEvent, 256),
	}
}

func (f *fakeExecutor) Push(ev ExecEvent) {
	f.events <- ev
}

func (f *fakeExecutor) Tell(_ context.Context, run string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Tells = append(f.Tells, run)
}

func (f *fakeExecutor) CloseDone(_ context.Context, run string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Closes = append(f.Closes, run)
	return !f.StaysOpen, nil
}

func (f *fakeExecutor) Closed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.Closes)
}

func (f *fakeExecutor) SetWait(run, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Waits = map[string]*agentsapi.AskWait{}
	if state != "" {
		f.Waits[run] = &agentsapi.AskWait{State: state, Request: "ask-1", Title: "Shop", Questions: 3, HoldUntil: time.Now().Add(4 * time.Second), HoldMs: 5000, Words: agentsapi.AskWaitWords{Line: "Asked for a doc"}}
	}
}

func (f *fakeExecutor) CardSession(string) (CardSession, bool) { return CardSession{}, false }

func (f *fakeExecutor) RunsOf(card string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, s := range f.Starts {
		if s.Card == card && !slices.Contains(out, s.Run) {
			out = append(out, s.Run)
		}
	}
	return out
}

func (f *fakeExecutor) Turn(run string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Turns[run]
}

func (f *fakeExecutor) TurnOver(_ context.Context, run string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.TurnsOver[run], nil
}

func (f *fakeExecutor) Talk(run string) (TalkNow, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.Talks[run]
	return t, ok
}

func (f *fakeExecutor) SetTalk(_ context.Context, _ string, d agentsapi.CardDiscussion) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.TalkSets = append(f.TalkSets, d)
	return nil
}

func (f *fakeExecutor) Opened() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Opens...)
}

func (f *fakeExecutor) Started() []StepStart {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]StepStart(nil), f.Starts...)
}

func (f *fakeExecutor) Delivered() []Delivery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Delivery(nil), f.Delivers...)
}

func (f *fakeExecutor) NeedsOf(ws string) ([]Need, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Need(nil), f.Needs[ws]...), f.NeedSets
}

func (f *fakeExecutor) Set(fn func(f *fakeExecutor)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeExecutor) StartStep(_ context.Context, s StepStart) (Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Starts = append(f.Starts, s)
	if f.StartErr != nil {
		return Run{}, f.StartErr
	}
	f.Callers["agt_"+s.Run] = s.Run
	if s.Talk != nil {
		f.Talks[s.Run] = TalkNow{Session: "agt_" + s.Run, State: agentsapi.TalkWorking, Started: true}
	}
	return Run{ID: s.Run, Where: whereLocal}, nil
}

func (f *fakeExecutor) Deliver(_ context.Context, d Delivery) error {
	f.mu.Lock()
	f.Delivers = append(f.Delivers, d)
	then := f.OnDeliver
	f.mu.Unlock()
	if then != nil {
		then()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.DeliverErr
}

func (f *fakeExecutor) Reopen(_ context.Context, run string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.OpenErr != nil {
		return f.OpenErr
	}
	f.Reopens = append(f.Reopens, run)
	if f.OnReopen != nil {
		f.OnReopen()
	}
	return nil
}

func (f *fakeExecutor) Reopened() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Reopens...)
}

func (f *fakeExecutor) Answer(_ context.Context, run, request string, reply Reply) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Answers = append(f.Answers, fakeAnswer{Run: run, Request: request, Text: reply.Text, Fields: reply.Fields})
	return nil
}

func (f *fakeExecutor) TranscriptLink(run string) (Link, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.Links[run]
	return l, ok
}

func (f *fakeExecutor) Agents(context.Context, string) (agentpick.Catalog, error) {
	return agentpick.Catalog{Agents: []agentpick.Agent{{Agent: "claude", Label: "Claude"}, {Agent: "codex", Label: "Codex"}, {Agent: "qwen", Label: "Qwen"}}}, nil
}

func (f *fakeExecutor) OpenSession(_ context.Context, run string, _ bool) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Opens = append(f.Opens, run)
	return nil, nil
}

func (f *fakeExecutor) OpenTimes(_ context.Context, _, session string, _ bool) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Opens = append(f.Opens, timesPage+session)
	return nil, nil
}

func (f *fakeExecutor) Branches(context.Context, string, string) (BranchList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return BranchList{Local: append([]string(nil), f.Local...), Origin: append([]string(nil), f.Origin...)}, f.BranchesErr
}

func (f *fakeExecutor) OpenBase(_ context.Context, _, _, base string) (Place, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Bases = append(f.Bases, base)
	if f.OpenBaseErr != nil {
		return Place{}, f.OpenBaseErr
	}
	return Place{Branch: base, Path: "/trees/" + base, Docs: "/repo"}, nil
}

func (f *fakeExecutor) Diff(_ context.Context, card, _ string) (DiffStat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.Diffs[card]
	if !ok {
		return DiffStat{}, ErrNotReady
	}
	return d, nil
}

func (f *fakeExecutor) ReadDiff(ctx context.Context, card, base string) (DiffStat, error) {
	return f.Diff(ctx, card, base)
}

func (f *fakeExecutor) FileDiff(_ context.Context, _ string, d DiffStat, r dossier.FileRow) (DiffStat, error) {
	return DiffStat{ResolvedBase: d.ResolvedBase, Tip: d.Tip, Files: 1, Added: r.Added, Removed: r.Removed, Patch: d.Patch}, nil
}

func (f *fakeExecutor) CommitFiles(_ context.Context, _ PRPlace, span dossier.Span) (dossier.FileList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.Lists[span]
	if !ok {
		return dossier.FileList{}, ErrNotReady
	}
	return l, nil
}

func (f *fakeExecutor) ReviewBases(context.Context, string, string, []string) (ReviewBases, error) {
	return ReviewBases{}, ErrNotReady
}

func (f *fakeExecutor) Changed(ctx context.Context, card, _ string) (string, []string, error) {
	f.mu.Lock()
	f.ChangedCalls++
	tip, files, err, hang := f.Tips[card], f.Files[card], f.ChangedErr, f.ChangedHang[card]
	f.mu.Unlock()
	if hang {
		<-ctx.Done()
		return "", nil, ctx.Err()
	}
	if err != nil {
		return "", nil, err
	}
	return tip, files, nil
}

func (f *fakeExecutor) Capacity(runtime, model string) CapacityState {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.Caps[runtime+"/"+model]; ok {
		return c
	}
	if c, ok := f.Caps[runtime]; ok {
		return c
	}
	return CapacityState{Free: true}
}

func (f *fakeExecutor) Runtimes(context.Context, string, string) []RuntimeInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Rts != nil {
		return append([]RuntimeInfo(nil), f.Rts...)
	}
	return []RuntimeInfo{{Name: runtimeClaude, Usable: true}, {Name: runtimeCodex, Usable: true}}
}

func (f *fakeExecutor) RuntimesNow(ws, repo string) ([]RuntimeInfo, bool) {
	f.mu.Lock()
	cold := f.RtsCold
	f.mu.Unlock()
	if cold {
		return nil, false
	}
	return f.Runtimes(context.Background(), ws, repo), true
}

func (f *fakeExecutor) Land(_ context.Context, run, into, more string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Lands = append(f.Lands, run+">"+into)
	f.LandMore = append(f.LandMore, more)
	return nil
}

func (f *fakeExecutor) Stop(_ context.Context, run string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Stops = append(f.Stops, run)
	return f.StopErr
}

func (f *fakeExecutor) MakeBase(_ context.Context, b EpicBase) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.MakeBaseErr != nil {
		return f.MakeBaseErr
	}
	f.Made = append(f.Made, b)
	return nil
}

func (f *fakeExecutor) Merged(_ context.Context, _, card, _ string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.Unmerged[card], f.MergedErr
}

func (f *fakeExecutor) RemoveWorktree(context.Context, string) error { return nil }

func (f *fakeExecutor) Stopped() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Stops...)
}

func (f *fakeExecutor) Events() <-chan ExecEvent {
	return f.events
}

func (f *fakeExecutor) RunOf(session string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	run, ok := f.Callers[session]
	return run, ok
}

func (f *fakeExecutor) RunFor(_ context.Context, _, session string) (string, bool, error) {
	run, ok := f.RunOf(session)
	return run, ok, nil
}

func (f *fakeExecutor) RunsOn(run string) (runsOn, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	on, ok := f.On[run]
	return on, ok
}

func (f *fakeExecutor) HandsOver(context.Context, string) (bool, error) { return false, nil }

func (f *fakeExecutor) Works(string, string) bool { return true }

func (f *fakeExecutor) LiveLine(string) string { return "" }

func (f *fakeExecutor) Adopt(_ context.Context, _, session, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Callers[session] = "fs_" + session
	return f.Callers[session], nil
}

func (f *fakeExecutor) AskUser(context.Context, string, agentsapi.PluginAskArgs) (agentsapi.PluginAskReply, error) {
	return agentsapi.PluginAskReply{State: agentsapi.AskWaiting}, nil
}

func (f *fakeExecutor) ForgetAsk(context.Context, string, string, string) error { return nil }

func (f *fakeExecutor) AskPerson(_ context.Context, ws string, ask agentsapi.AskPerson) (agentsapi.Question, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.PersonErr != nil {
		return agentsapi.Question{}, f.PersonErr
	}
	q, ok := f.Questions[ask.ID]
	if !ok {
		q = agentsapi.Question{Handle: strings.TrimPrefix(ask.To, "prs_"), Question: contract.Question{ID: ask.ID, Workspace: ws, From: ask.From, To: ask.To, About: ask.QuestionAbout, Text: ask.Text, State: agentsapi.QuestionOpen, At: time.Now()}}
		f.Questions[ask.ID] = q
	}
	return q, nil
}

func (f *fakeExecutor) WithdrawQuestion(_ context.Context, _ string, ref agentsapi.QuestionRef) (agentsapi.Question, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q, ok := f.Questions[ref.Question]
	switch {
	case f.PersonErr != nil:
		return q, f.PersonErr
	case !ok:
		return q, errors.New("no such question")
	case !q.Open():
		return q, errors.New("this question is not open any more")
	}
	q.State, q.Ended = agentsapi.QuestionWithdrawn, time.Now()
	f.Questions[q.ID] = q
	return q, nil
}

func (f *fakeExecutor) Rests(run string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Resting[run]
}

func (f *fakeExecutor) Prompt(context.Context, string, string, string) error { return nil }

func (f *fakeExecutor) SetNeeds(_ context.Context, ws string, needs []Need) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Needs[ws] = append([]Need(nil), needs...)
	f.NeedSets++
	return nil
}

func (f *fakeExecutor) SetStops(context.Context, string, []agentsapi.CardStop) error { return nil }

func (f *fakeExecutor) PutResult(context.Context, string, ResultWords) error { return nil }

func (f *fakeExecutor) Result(context.Context, string) (StepResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Said == nil {
		return StepResult{}, ErrNotReady
	}
	return *f.Said, nil
}

func (f *fakeExecutor) AskPR(_ context.Context, run, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.PRAsks = append(f.PRAsks, run+">"+text)
	return nil
}

func (f *fakeExecutor) Asked(run string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.PRAsks, func(a string) bool { return strings.HasPrefix(a, run+">") })
}

func (f *fakeExecutor) Access(context.Context, PRPlace) (PRAccess, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Who, f.AccessErr
}

func (f *fakeExecutor) OpenPR(_ context.Context, o PROpen) (PROpened, error) {
	if err := o.Still(); err != nil {
		return PROpened{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.PROpens = append(f.PROpens, o)
	if f.OpenPRErr != nil {
		return PROpened{}, f.OpenPRErr
	}
	how, number := openedNew, len(f.PROpens)
	if o.PR != nil {
		how, number = openedUpdated, o.PR.Number
	}
	return PROpened{PR: PullRequest{Kind: forgeGitHub, Host: hostGitHub, Repo: o.Origin, forgePR: forgePR{Number: number, State: prOpen, Base: o.Base, Title: o.Title, Head: "h"}}, How: how, Head: "h"}, nil
}

func (f *fakeExecutor) ReadPR(_ context.Context, _ PRPlace, p PullRequest) (forgePR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.PRReads = append(f.PRReads, p.Number)
	if read, ok := f.Reads[p.Number]; ok && f.ReadPRErr == nil {
		return read, nil
	}
	return p.forgePR, f.ReadPRErr
}

func (f *fakeExecutor) Unpushed(context.Context, PRPlace, string) (int, error) { return 0, nil }

func (f *fakeExecutor) Undo(context.Context, PRPlace, PullRequest) (Undo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Undone, f.UndoErr
}

func (f *fakeExecutor) DropBranch(_ context.Context, at PRPlace, _ PullRequest) (*LeftWork, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Dropped = append(f.Dropped, at.Card)
	return nil, nil
}

func (f *fakeExecutor) PRsAsked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.PRAsks...)
}

func (f *fakeExecutor) SetNews(context.Context, string, News) ([]agentsapi.NewsRead, error) {
	return nil, nil
}

func (f *fakeExecutor) AskDoc(_ context.Context, _, _, request string) (AskDocPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	page, ok := f.AskPages[request]
	if !ok {
		return AskDocPage{}, errUnknownRun
	}
	return page, nil
}

func (f *fakeExecutor) AskPress(_ context.Context, _ pluginsdk.UIEvent, _ string, press AskPress) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Presses = append(f.Presses, press)
	return nil
}

func (f *fakeExecutor) AskEvent(_ context.Context, _ pluginsdk.UIEvent, _, _, request, event string) (AskReply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.AskEvents = append(f.AskEvents, request+" "+event)
	return AskReply{Request: f.AskMoved}, nil
}

func (f *fakeExecutor) AskWait(run string) *agentsapi.AskWait {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Waits[run]
}

func (f *fakeExecutor) AnswerOf(_ context.Context, _, ref string) (agentsapi.Asked, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if asked, ok := f.Asks[ref]; ok || f.AskErr != nil {
		return asked, f.AskErr
	}
	return agentsapi.Asked{State: agentsapi.AskedOpen}, nil
}

func (f *fakeExecutor) Look(string) {}

func (f *fakeExecutor) Findings(context.Context, string, []string) ([]dayretro.Finding, error) {
	return nil, nil
}

func (f *fakeExecutor) set(change func(*fakeExecutor)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}
