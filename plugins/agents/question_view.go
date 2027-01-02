package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"

	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/docthreads"
)

const (
	routeQuestion = "agents.question"
	routeAskForm  = "agents.ask-form"

	paramQuestion = "question"
	paramQuote    = "quote"
	paramDoc      = "doc"

	actQuestionLater = "later"
	actQuestionSend  = "send"
	actQuestionOpen  = "open"
	actQuestionBack  = "takeBack"
	actQuestionNext  = "next"
)

var (
	errAskPersonOnly = errors.New("only a person asks and answers here")
	errNoRequest     = errors.New("invalid_params: this press has no request id")
	errNoPlace       = errors.New("this page cannot open the place of the question")
	errPickPerson    = errors.New("invalid_params: pick a person")
)

// personQuestionRoutes are the form that asks a person, and the page where that person answers. The rules are in asking.
type personQuestionRoutes struct {
	*asking.Questions
	host    *pluginsdk.Host
	needs   *personNeeds
	session func(id string) *session
	mask    func(session, text string) string
	threads *docthreads.Service
}

func (w questionWire) routes(needs *personNeeds, threads *docthreads.Service) personQuestionRoutes {
	return personQuestionRoutes{Questions: w.Questions, host: w.host, needs: needs, session: w.session, mask: w.mask, threads: threads}
}

func (r personQuestionRoutes) add(h *pluginsdk.Host) {
	h.Route(routeQuestion, r.page)
	for action, press := range map[string]func(context.Context, pluginsdk.UIEvent, agentsapi.Question) (sdui.Result, error){
		actOpenDoc: r.openDoc, actQuestionLater: r.later, actQuestionSend: r.answer, actQuestionOpen: r.open, actQuestionBack: r.takeBack, actQuestionNext: r.next,
	} {
		h.On(routeQuestion, action, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
			if !namedPerson(ev.By, ev.IsPerson()) {
				return sdui.Result{}, errAskPersonOnly
			}
			q, err := r.find(ev.WorkspaceID, ev.Params[paramQuestion], ev.By.Person)
			if err != nil {
				return sdui.Result{}, err
			}
			return press(ctx, ev, q)
		})
	}
	h.Route(routeAskForm, r.form)
	h.On(routeAskForm, actQuestionSend, r.ask)
}

func (r personQuestionRoutes) find(workspace, id, person string) (agentsapi.Question, error) {
	q, err := r.Get(id, person)
	if err != nil || q.Workspace != workspace {
		return agentsapi.Question{}, pluginsdk.ErrGone
	}
	return q, nil
}

func (r personQuestionRoutes) page(ctx context.Context, req pluginsdk.ScreenRequest) (sdui.Screen, error) {
	q, err := r.find(req.WorkspaceID, req.Params[paramQuestion], req.Person)
	if err != nil {
		return sdui.Screen{}, err
	}
	ws, err := r.host.GetWorkspace(ctx, req.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	name := "@" + q.Handle
	if m, err := r.needs.people.Named(q.Workspace, q.To); err == nil {
		name = cmp.Or(m.Name, name)
	}
	var asked docthreads.Asked
	if q.InThread() {
		asked, err = r.threads.Asked(ctx, q.Workspace, req.Person, q.About.Thread, q.About.Message)
		if words := endedWords(err); words != "" {
			return endedPassage(words), nil
		}
		if err != nil {
			return sdui.Screen{}, err
		}
	}
	v := questionPage{Question: q, Asked: asked, Reader: req.Person, Name: name, Asker: r.Outside.AskerName(q), Place: r.needs.placeOf(q, req.Person), Workspace: ws.Name, Now: time.Now()}
	return sdui.Screen{Tree: v.tree(), Meta: sdui.ScreenMeta{Title: flowTitle}}, nil
}

// after gives the next question that waits for the person, or leaves the page. One that is done goes on with the oldest that is left.
func (r personQuestionRoutes) after(q agentsapi.Question, person string, done bool) sdui.Result {
	if next, ok := asking.After(r.For(q.Workspace, person), q, done); ok {
		return sdui.Result{Nav: &sdui.Nav{Replace: questionTarget(next.Question)}}
	}
	return sdui.Result{Nav: &sdui.Nav{Pop: true}}
}

// questionTarget is where the person answers: a question of a thread has its page beside the passage.
func questionTarget(q contract.Question) *sdui.NavTarget {
	if q.InThread() {
		return &sdui.NavTarget{Route: routePassage, Params: sdui.Params{paramThread: q.About.Thread}}
	}
	return &sdui.NavTarget{Route: routeQuestion, Params: sdui.Params{paramQuestion: q.ID}}
}

func (r personQuestionRoutes) later(_ context.Context, ev pluginsdk.UIEvent, q agentsapi.Question) (sdui.Result, error) {
	return r.after(q, ev.By.Person, false), nil
}

func (r personQuestionRoutes) answer(_ context.Context, ev pluginsdk.UIEvent, q agentsapi.Question) (sdui.Result, error) {
	var fields map[string]string
	if err := decode(ev.Value, &fields); err != nil {
		return sdui.Result{}, err
	}
	q, err := r.Answer(q.ID, ev.By.Person, fields[answerField(q.ID)])
	if err != nil {
		return sdui.Result{}, err
	}
	return r.done(q, ev.By.Person), nil
}

func (r personQuestionRoutes) takeBack(_ context.Context, ev pluginsdk.UIEvent, q agentsapi.Question) (sdui.Result, error) {
	_, err := r.Withdraw(q.ID, ev.By.Person)
	return sdui.Result{}, err
}

func (r personQuestionRoutes) next(_ context.Context, ev pluginsdk.UIEvent, q agentsapi.Question) (sdui.Result, error) {
	if err := r.Read(q.ID, ev.By.Person); err != nil {
		return sdui.Result{}, err
	}
	return r.done(q, ev.By.Person), nil
}

// done leaves a question that waits no more, and names it: something other than a question can wait for the person too.
func (r personQuestionRoutes) done(q agentsapi.Question, person string) sdui.Result {
	to := r.after(q, person, true)
	to.Value = agentsapi.Answered(askedKeyPrefix+q.ID, "")
	return to
}

// open goes to the place of the question. The page there checks the rights of the person again.
func (r personQuestionRoutes) open(_ context.Context, ev pluginsdk.UIEvent, q agentsapi.Question) (sdui.Result, error) {
	to := r.needs.placeOf(q, ev.By.Person).target(q)
	if q.InThread() {
		to = questionTarget(q.Question)
	}
	if to == nil {
		return sdui.Result{}, errNoPlace
	}
	if q.Unread && q.To != ev.By.Person {
		if err := r.Read(q.ID, ev.By.Person); err != nil {
			return sdui.Result{}, err
		}
	}
	return sdui.Result{Nav: &sdui.Nav{Push: to}}, nil
}

func (r personQuestionRoutes) openDoc(_ context.Context, ev pluginsdk.UIEvent, q agentsapi.Question) (sdui.Result, error) {
	if _, err := asking.Shows(q, ev.By.Person); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: "docs.asked", Params: sdui.Params{paramQuestion: q.ID}}}}, nil
}

// askSource is what a person asks about. They must have the right to read it themself.
type askSource struct {
	Title    string
	Session  string
	Doc      string
	DocTitle string
	Quote    string
	People   []contract.Member
}

// source reads the session and the document as the person: a request for a file that they may not read ends here.
func (r personQuestionRoutes) source(ctx context.Context, workspace, person string, p sdui.Params) (askSource, error) {
	people, err := r.People.Read(ctx, workspace)
	if err != nil {
		return askSource{}, err
	}
	at := slices.IndexFunc(people, func(m contract.Member) bool { return m.ID == person })
	if person != contract.PersonOwner && (at < 0 || !people[at].SeesSessions()) || p[paramSession] == "" && p[paramDoc] == "" {
		return askSource{}, pluginsdk.ErrGone
	}
	out := askSource{Session: p[paramSession], Quote: asking.Cut(p[paramQuote], asking.MaxQuote), People: contract.Others(people, person)}
	if out.Session != "" {
		s := r.session(out.Session)
		if s == nil || s.snapshot().Workspace != workspace {
			return askSource{}, pluginsdk.ErrGone
		}
		out.Title = cmp.Or(s.snapshot().Title, newSessionLabel)
	}
	if p[paramDoc] == "" {
		return out, nil
	}
	var read struct{ Path, Title string }
	if err := r.host.RunCommand(ctx, cmdid.DocsRead, workspace, map[string]string{"path": p[paramDoc]}, &read); err != nil {
		return askSource{}, fmt.Errorf("read the document of a question: %w", err)
	}
	out.Doc, out.DocTitle, out.Title = read.Path, read.Title, read.Title
	return out, nil
}

func (r personQuestionRoutes) form(ctx context.Context, req pluginsdk.ScreenRequest) (sdui.Screen, error) {
	src, err := r.source(ctx, req.WorkspaceID, req.Person, req.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	return src.screen(), nil
}

// askSent is what the form sends: the picked person, and whether the whole document goes with the quote.
type askSent struct {
	To   string `json:"to"`
	Text string `json:"text"`
	Doc  bool   `json:"withDoc"`
}

func (r personQuestionRoutes) ask(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	person := ev.By.Person
	switch {
	case !namedPerson(ev.By, ev.IsPerson()):
		return sdui.Result{}, errAskPersonOnly
	case ev.RequestID == "":
		return sdui.Result{}, errNoRequest
	}
	var sent askSent
	if err := json.Unmarshal(ev.Value, &sent); err != nil {
		return sdui.Result{}, fmt.Errorf("invalid_params: %w", err)
	}
	if sent.To == "" {
		return sdui.Result{}, errPickPerson
	}
	src, err := r.source(ctx, ev.WorkspaceID, person, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	doc := ""
	if sent.Doc {
		doc = src.Doc
	}
	q, err := r.Ask(ctx, agentsapi.Question{Question: contract.Question{
		ID: asking.QuestionID(ev.WorkspaceID, person, ev.RequestID), Workspace: ev.WorkspaceID, From: contract.QuestionFrom{Person: person}, To: sent.To,
		Text: r.mask(src.Session, sent.Text), Quote: r.mask(src.Session, src.Quote), Doc: doc, About: contract.QuestionAbout{Session: src.Session, Doc: src.Doc},
	}})
	if err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Replace: questionTarget(q.Question)}}, nil
}
