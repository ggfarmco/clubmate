package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/gitrepo"

	"clubmate/plugins/agents/internal/asking"
)

const (
	peopleBlockLimit = 2 * time.Second
	someoneAsks      = "Someone"
)

var (
	errAskSession = errors.New("only an agent session asks a person with this command")
	errAskHere    = errors.New("this session asks nobody: it is a review, an aside, a discussion or a quiet session")
	errAskCard    = errors.New("invalid_params: card is no card of this workspace")
	errAskDocKind = errors.New("invalid_params: doc must be a Markdown, HTML or Mermaid file in this session's folder")
	errAskFrom    = errors.New("invalid_params: from names no person and no session")
)

func questionPart(a *app) questionWire {
	return questionWire{a.questions, questionPorts{
		host: a.host, session: a.session, sessions: a.allSessions, handedTo: a.handedTo, worksBelow: a.activeBelow, closeTree: a.closeTree,
		submit: a.submit, mask: a.maskHubText, cards: a.taskLookups.cards.Fresh,
		people: a.cardNeeds.people.people, moved: a.cardNeeds.people.moved,
	}}
}

// questionWire connects the questions to people with the sessions, the notifications and the commands.
type questionWire struct {
	*asking.Questions
	questionPorts
}

type questionPorts struct {
	host       *pluginsdk.Host
	session    func(id string) *session
	sessions   func() []*session
	handedTo   func(*session) *session
	worksBelow func(workspace, id string) bool
	closeTree  func(ctx context.Context, s *session)
	submit     func(*session, *promptArgs) error
	mask       func(session, text string) string
	cards      func(ctx context.Context, workspace string) *factoryapi.Refs
	people     *pluginsdk.People
	// moved draws the Inbox and the pages of questions again, and counts again what waits for each person.
	moved func(ctx context.Context, workspace string)
}

func newQuestions(p questionPorts) *asking.Questions {
	return asking.NewQuestions(asking.Ports{Store: p.host, People: p.people, Sessions: askerSessions{p}, Outside: askedOutside{p}, Log: logError})
}

// begin goes on with the questions of the last run. A workspace with a session of a person is compared too.
func (w questionWire) begin() {
	var workspaces []string
	for _, s := range w.sessions() {
		if rec := s.snapshot(); rec.StartedByPerson != "" && !rec.closed() {
			workspaces = append(workspaces, rec.Workspace)
		}
	}
	w.Start(workspaces)
}

func (w questionWire) peopleChanged(ev pluginsdk.Event) {
	logError("follow the people", w.People.Changed(ev))
	w.begin()
}

// turned looks again at a session of a person who may be gone: it closes after its turn.
func (w questionWire) turned(rec record) {
	if rec.StartedByPerson != "" && !rec.closed() && !turnActive(rec) {
		w.Check(rec.Workspace)
	}
}

// promptIDs names the prompts that a closed session did not read. An answer among them goes to somebody else.
func promptIDs(queue []queuedPrompt) []string {
	ids := make([]string, 0, len(queue))
	for _, q := range queue {
		ids = append(append(ids, q.ID), q.Parts...)
	}
	return ids
}

type askPersonArgs struct {
	To   string `json:"to"`
	Text string `json:"text"`
	contract.QuestionAbout
}

type askPersonReply struct {
	Question string `json:"question"`
	To       string `json:"to"`
	State    string `json:"state"`
	Next     string `json:"next"`
}

const askPersonNext = "End your turn: the answer comes as your next prompt."

func (w questionWire) askPersonCommand(ctx context.Context, cmd pluginsdk.CommandRun, args askPersonArgs) (any, error) {
	s := w.session(cmd.Caller)
	if s == nil || s.snapshot().Workspace != cmd.WorkspaceID {
		return nil, errAskSession
	}
	rec := s.snapshot()
	if !rec.asksPeople() {
		return nil, errAskHere
	}
	about, board, err := w.about(rec, args.QuestionAbout)
	if err != nil {
		return nil, err
	}
	people, err := w.People.Read(ctx, rec.Workspace)
	if err != nil {
		return nil, err
	}
	to, err := asking.Named(asking.Seen(people, board), args.To)
	if err != nil {
		return nil, err
	}
	text := w.mask(rec.ID, args.Text)
	q, err := w.Ask(ctx, agentsapi.Question{Question: contract.Question{
		ID:        asking.QuestionID(rec.ID, to.ID, strconv.Itoa(s.currentTurn()), text, about.Card, about.Session, about.Doc),
		Workspace: rec.Workspace, From: contract.QuestionFrom{Session: rec.ID}, To: to.ID, Text: text, About: about, Doc: about.Doc,
	}})
	if err != nil {
		return nil, err
	}
	return askPersonReply{Question: q.ID, To: "@" + q.Handle, State: q.State, Next: askPersonNext}, nil
}

// about fills the place of a question of a session, and names the board whose readers may be asked.
func (w questionWire) about(rec record, about contract.QuestionAbout) (contract.QuestionAbout, string, error) {
	board := ""
	if rec.Card != nil {
		board = rec.Card.Board
	}
	switch {
	case rec.Card != nil && (about.Card == "" || about.Card == rec.Card.ID):
		about.Card = rec.Card.ID
	case about.Card != "":
		ref, ok := w.cards(w.host.Own("find the card of a question"), rec.Workspace).Find(about.Card)
		if !ok {
			return about, "", errAskCard
		}
		about.Card, board = ref.ID, ref.Board
	}
	about.Session = cmp.Or(about.Session, rec.ID)
	if about.Doc == "" {
		return about, board, nil
	}
	doc, err := docIn(rec.Worktree, about.Doc)
	about.Doc = doc
	return about, board, err
}

// docIn keeps the document of a question inside the folder of the session: the person whom it asks may read this one file.
func docIn(root, path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path = gitrepo.Canonical(path)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || docext.Kind(path) == "" || !gitrepo.Within(path, gitrepo.Canonical(root)) {
		return "", errAskDocKind
	}
	return path, nil
}

// asksPeople reports whether an agent may put a question to a person from this session. The same sessions get the block with the people.
func (r record) asksPeople() bool {
	return hearsMemory(r) && !r.quiet() && !r.restricted() && !r.discusses() && r.cardTalk() == nil
}

func (w questionWire) askCommand(ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.AskPerson) (any, error) {
	from := args.From
	if from == (contract.QuestionFrom{}) {
		from = askerOf(cmd)
	}
	if (from.Person == "") == (from.Session == "") {
		return nil, errAskFrom
	}
	if from.Session != "" {
		s := w.session(from.Session)
		if s == nil || s.snapshot().Workspace != cmd.WorkspaceID {
			return nil, errAskFrom
		}
	}
	return w.Ask(ctx, agentsapi.Question{Question: contract.Question{
		ID: args.ID, Workspace: cmd.WorkspaceID, From: from, To: args.To,
		Text: asking.Cut(w.mask(from.Session, args.Text), asking.MaxText), Quote: w.mask(from.Session, args.Quote), Doc: args.Show, About: args.QuestionAbout,
	}})
}

func askerOf(cmd pluginsdk.CommandRun) contract.QuestionFrom {
	switch cmd.By.Kind {
	case contract.KindAgent:
		return contract.QuestionFrom{Session: cmp.Or(cmd.By.Session, cmd.Caller)}
	case contract.KindApp, contract.KindCLI:
		return contract.QuestionFrom{Person: cmd.By.Person}
	}
	return contract.QuestionFrom{}
}

// actorOf is the person who acts on a question. Only a plugin that calls for itself can name another one.
func actorOf(cmd pluginsdk.CommandRun, named string) string {
	if cmd.By.Kind == contract.KindPlugin {
		return named
	}
	return askerOf(cmd).Person
}

func (w questionWire) withdrawCommand(_ context.Context, cmd pluginsdk.CommandRun, args agentsapi.QuestionRef) (any, error) {
	if person := actorOf(cmd, args.Person); person != "" || cmd.By.Kind != contract.KindPlugin {
		return w.Withdraw(args.Question, person)
	}
	return w.Drop(args.Question)
}

func (w questionWire) docCommand(_ context.Context, cmd pluginsdk.CommandRun, args agentsapi.QuestionRef) (any, error) {
	if cmd.Via != docsPlugin {
		return nil, errDocsOnly
	}
	person := actorOf(cmd, args.Person)
	path, err := w.Doc(args.Question, person)
	if err != nil {
		return nil, pluginsdk.WithReason(contract.ReasonGone, err)
	}
	q, err := w.Get(args.Question, person)
	if err != nil {
		return nil, pluginsdk.WithReason(contract.ReasonGone, err)
	}
	if q.Workspace != cmd.WorkspaceID {
		return nil, pluginsdk.ErrGone
	}
	return agentsapi.QuestionDoc{Path: path, Asker: w.Outside.AskerName(q), Access: agentsapi.PersonAccess(q, person)}, nil
}

// peopleBlock tells an agent whom it can ask. It comes once, and again when the people changed or the context was compacted.
func (w questionWire) peopleBlock(ctx context.Context, rec record, compacted bool) (text, told string) {
	if !rec.asksPeople() {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, peopleBlockLimit)
	defer cancel()
	people, err := w.People.Read(ctx, rec.Workspace)
	if err != nil {
		logError("read the people for a prompt", err)
		return "", ""
	}
	board := ""
	if rec.Card != nil {
		board = rec.Card.Board
	}
	text = asking.Block(asking.Seen(people, board))
	if told = textHash(text); text == "" || told == rec.PeopleTold && !compacted {
		return "", ""
	}
	return text, told
}

func (w questionWire) markPeople(session, told string) {
	s := w.session(session)
	if s == nil || told == "" {
		return
	}
	s.mu.Lock()
	s.rec.PeopleTold = told
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

// askerSessions is asking.Sessions.
type askerSessions struct{ questionPorts }

func (a askerSessions) Asker(id string) asking.Asker {
	s := a.session(id)
	if s == nil {
		return asking.Asker{}
	}
	if s.snapshot().handingOff() {
		return asking.Asker{Session: id, Handing: true}
	}
	if s = a.handedTo(s); s == nil {
		return asking.Asker{}
	}
	rec := s.snapshot()
	return asking.Asker{Session: rec.ID, Open: !rec.closed() && !s.worktreeGone(), Handing: rec.handingOff(), StepOver: rec.AutoClosed && rec.Card != nil}
}

// Tell puts the end of a question in the queue of the turn. The id of the prompt is the id of the question, so a repeat after a
// restart adds nothing. The person who answered is its author, and an answer that the session waits for needs no team key.
func (a askerSessions) Tell(_ context.Context, id string, q agentsapi.Question, text string) error {
	s := a.session(id)
	if s == nil {
		return asking.ErrAskerClosed
	}
	args := promptArgs{ID: q.ID, Text: text, Queued: true}
	if q.Answers() {
		args.By, args.Keyless = q.To, true
	}
	err := a.submit(s, &args)
	if errors.Is(err, errClosed) {
		return asking.ErrAskerClosed
	}
	return err
}

func (a askerSessions) StopLeft(ctx context.Context, workspace string, here func(string) bool) (works bool) {
	for _, s := range a.sessions() {
		rec := s.snapshot()
		switch {
		case rec.Workspace != workspace || rec.StartedByPerson == "" || rec.closed() || here(rec.StartedByPerson):
		case turnActive(rec) || a.worksBelow(workspace, rec.ID):
			works = true
		default:
			a.closeTree(ctx, s)
		}
	}
	return works
}

func (a askerSessions) Changed(id string) {
	if s := a.session(id); s != nil {
		s.changed(changeStatus, false)
	}
}

// askedOutside is asking.Outside.
type askedOutside struct{ questionPorts }

func (o askedOutside) Notify(ctx context.Context, n contract.Notification) error {
	n.Listed = true
	return o.host.Call(ctx, "notify.post", n, nil)
}

func (o askedOutside) Moved(ctx context.Context, q agentsapi.Question) {
	_, err := o.host.Publish(ctx, agentsapi.TopicPersonQuestion, q)
	logError("publish "+agentsapi.TopicPersonQuestion, err)
	o.moved(ctx, q.Workspace)
}

func (o askedOutside) AskerName(q agentsapi.Question) string {
	if s := o.session(q.From.Session); s != nil {
		return agentLabel(s.snapshot().Agent)
	}
	if q.From.Person == contract.PersonOwner {
		if me, err := user.Current(); err == nil && me.Name != "" {
			return me.Name
		}
		return someoneAsks
	}
	m, err := o.people.Named(q.Workspace, q.From.Person)
	if err != nil {
		return someoneAsks
	}
	return cmp.Or(m.Name, "@"+m.Handle)
}
