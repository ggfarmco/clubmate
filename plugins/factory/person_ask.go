package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

const (
	requestPrefix  = "fr"
	questionPrefix = "qst"
	personKey      = "person/"

	// askNowWait is how long a press waits for what Agents says. The question is stored before, so nothing depends on it.
	askNowWait = 5 * time.Second
)

// addressee finds the one person whom a text asks. A person comes before an agent of the same name. An agent that answers a person names them and asks nothing.
func (a *app) addressee(ctx context.Context, ws string, b Board, text string, by Address, answers []Address) (contract.Member, bool, error) {
	if a.folks == nil || !strings.Contains(text, "@") {
		return contract.Member{}, false, nil
	}
	people, err := a.folks.Read(ctx, ws)
	if err != nil {
		return contract.Member{}, false, fmt.Errorf("read who has access here: %w", err)
	}
	named := peopleIn(people, text, by)
	asked := slices.DeleteFunc(slices.Clone(named), func(m contract.Member) bool { return slices.Contains(answers, personAddress(m.ID)) })
	if len(asked) == 0 {
		return contract.Member{}, false, nil
	}
	names := make([]string, 0, len(asked))
	for _, m := range asked {
		names = append(names, "@"+m.Handle)
	}
	if names = append(names, a.agentsNamed(ws, b, withoutHandles(text, named), by)...); len(names) > 1 {
		return contract.Member{}, false, fmt.Errorf(manyAddressees, texts.And(names))
	}
	if !asked[0].SeesBoard(liveBoard(b.ID)) {
		return contract.Member{}, false, fmt.Errorf(notOnBoard, asked[0].Handle)
	}
	return asked[0], true, nil
}

func (a *app) agentsNamed(ws string, b Board, lower string, by Address) []string {
	var out []string
	for _, r := range b.Roles {
		if mentioned(lower, r.ID) || mentioned(lower, r.Title) {
			out = append(out, "@"+cmp.Or(r.Title, r.ID))
		}
	}
	for _, ag := range a.store.agents(ws) {
		if agentAddress(ag.ID) != by && mentioned(lower, ag.Name) && !slices.Contains(out, "@"+ag.Name) {
			out = append(out, "@"+ag.Name)
		}
	}
	return out
}

// repliesTo are the people whose post this run got and has not answered yet.
func (a *app) repliesTo(ws, card, run string) []Address {
	var out []Address
	for _, w := range a.store.wakeList(ws) {
		if run == "" || w.Card != card || w.Run != run || !a.wasSent(w) {
			continue
		}
		if e, ok := a.postOf(ws, card, w.Post); ok && isHuman(e.By) {
			out = append(out, e.By)
		}
	}
	return out
}

// askPerson keeps the question first, then writes the post, then gives the question to Agents. What a restart cuts, the pull loop does again from the kept question.
func (a *app) askPerson(ctx context.Context, ws string, c Card, post Entry, to contract.Member, session string) (*threadPostReply, error) {
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return nil, err
	}
	r, entry, err := a.keepAsk(ctx, ws, c, post, to, session)
	if err != nil {
		return nil, err
	}
	a.sendAskNow(ctx, ws, r)
	reply := newPostReply(entry)
	if r, _ = a.store.request(ws, r.ID); r.asksPerson() && r.Person.State == askRefused {
		reply.NotAsked = r.askLine(a.now())
		return reply, nil
	}
	reply.Asked = "@" + to.Handle
	return reply, nil
}

func (a *app) keepAsk(ctx context.Context, ws string, c Card, post Entry, to contract.Member, session string) (Request, Entry, error) {
	defer a.postingOn(c.ID)()
	post.ID, post.Kind, post.Aside = cmp.Or(post.ID, id.New(entryPrefix)), entryPost, true
	asked := Request{
		ID: hashID(requestPrefix, post.ID, to.ID), Kind: requestPerson, Step: post.Step, From: post.By, To: personAddress(to.ID), Run: post.Run, Ask: post.Text, Created: a.now(),
		Person: &personAsk{Question: hashID(questionPrefix, post.ID, to.ID), Handle: to.Handle, Session: session, Post: post.ID},
	}
	for _, r := range a.store.personAsks(ws, c.ID) {
		twice := r.From == asked.From && r.To == asked.To && r.Ask == asked.Ask && r.Person.open() && a.now().Sub(r.Created) < postTwice
		if r.ID == asked.ID || twice {
			entry, err := a.tl.append(ctx, ws, c.ID, r.askPost())
			return r, entry, err
		}
	}
	put := func(r Request) error {
		_, _, err := a.store.mutateGate(ctx, ws, c.ID, func(_ *Card, put func(Request) Request) error {
			put(r)
			return nil
		})
		return err
	}
	if err := put(asked); err != nil {
		return Request{}, Entry{}, err
	}
	post.At = asked.Created
	entry, err := a.tl.append(ctx, ws, c.ID, post)
	if err != nil {
		asked.Person.State, asked.Person.Told = agentsapi.QuestionWithdrawn, true
		if undo := put(asked); undo != nil {
			fmt.Fprintf(os.Stderr, "factory: drop a question that has no post: %v\n", undo)
		}
		return Request{}, Entry{}, err
	}
	return asked, entry, nil
}

// askPost is the question as the thread has it.
func (r Request) askPost() Entry {
	return Entry{ID: r.Person.Post, Kind: entryPost, By: r.From, Step: r.Step, Text: r.Ask, Run: r.Run, Aside: true, At: r.Created}
}

func (r Request) answerPost() Entry {
	return Entry{ID: hashID(entryPrefix, "answer", r.Person.Question), Kind: entryPost, By: r.To, Step: r.Step, Text: r.Person.Answer, Aside: true}
}

// sendAsk brings one question up to date: Agents gets it, or says how it stands, and the thread gets what it has not yet.
func (a *app) sendAsk(ctx context.Context, ws, request string) error {
	defer a.lockAsk(request)()
	r, ok := a.store.request(ws, request)
	if !ok || !r.asksPerson() {
		return nil
	}
	if r.Person.open() && r.Person.Back != "" {
		if err := a.withdrawAsk(ctx, ws, r); err != nil {
			return err
		}
	} else if r.Person.open() {
		q, err := a.exec.AskPerson(ctx, ws, r.toAsk())
		switch {
		case err == nil:
			err = a.keepQuestion(ctx, ws, r, q)
		default:
			ended, final := r.Person.refuses(err, a.now())
			switch {
			case final && r.Person.State == "":
				err = a.store.changeRequest(ctx, ws, r, func(r *Request) bool { r.Person = &ended; return true })
			case final:
				err = nil
			}
		}
		if err != nil {
			return err
		}
	}
	a.asksChecked.Store(request, true)
	return a.tellThread(ctx, ws, request)
}

func (r Request) toAsk() agentsapi.AskPerson {
	_, to, _ := ParseAddress(string(r.To))
	ask := agentsapi.AskPerson{ID: r.Person.Question, To: to, Text: r.askWords(), QuestionAbout: contract.QuestionAbout{Card: r.Card}}
	if ask.From.Session = r.Person.Session; ask.From.Session == "" {
		ask.From.Person = personID(r.From)
	}
	return ask
}

func personID(who Address) string {
	if ref, ok := strings.CutPrefix(string(who), addrPerson+":"); ok {
		return ref
	}
	return contract.PersonOwner
}

func (a *app) keepQuestion(ctx context.Context, ws string, r Request, q agentsapi.Question) error {
	return a.store.changeRequest(ctx, ws, r, func(r *Request) bool {
		next, changed := r.takes(q)
		*r = next
		return changed
	})
}

func (a *app) tellThread(ctx context.Context, ws, request string) error {
	r, ok := a.store.request(ws, request)
	if !ok || r.Person.Told {
		return nil
	}
	if err := a.tl.load(ctx, ws, r.Card); err != nil {
		return err
	}
	posts := []Entry{r.askPost()}
	if r.Person.Answer != "" {
		posts = append(posts, r.answerPost())
	}
	for _, e := range posts {
		if _, err := a.tl.append(ctx, ws, r.Card, e); err != nil {
			return err
		}
	}
	return a.store.changeRequest(ctx, ws, r, func(now *Request) bool {
		now.Person.Told = now.Person.Answer == r.Person.Answer
		return now.Person.Told
	})
}

// sendAsks goes on with each question that is not with Agents, not in the thread, or not compared with Agents since the start: an event can be lost.
func (a *app) sendAsks(ctx context.Context, ws string) {
	for _, r := range a.store.personAsks(ws, "") {
		_, checked := a.asksChecked.Load(r.ID)
		if r.Person.Told && (!r.Person.open() || checked && r.Person.State != "" && r.Person.Back == "") {
			continue
		}
		a.launchAsk(ws, r, func() {})
	}
}

// launchAsk sends what is stored of a question with the right of the plugin. The one who pressed was checked before it was stored.
func (a *app) launchAsk(ws string, r Request, done func()) {
	a.launchAsync(ws, personKey+r.ID, func(ctx context.Context) error {
		defer done()
		err := a.sendAsk(ctx, ws, r.ID)
		if c, ok := a.store.card(ws, r.Card); ok {
			a.touch(ws, c.ID, c.Board)
		}
		return err
	}, func(err error, tries int) {
		if tries == 1 {
			fmt.Fprintf(os.Stderr, "factory: ask a person on card %s: %v\n", r.Card, err)
		}
	})
}

// sendAskNow gives the pull loop a new wish of a person and waits a moment, so the reply can say what came of it. Without an answer in time the loop goes on.
func (a *app) sendAskNow(ctx context.Context, ws string, r Request) {
	if a.pl == nil {
		return
	}
	a.forgetFails(personKey + r.ID)
	sent := make(chan struct{})
	a.launchAsk(ws, r, func() { close(sent) })
	wait := time.NewTimer(askNowWait)
	defer wait.Stop()
	select {
	case <-sent:
	case <-wait.C:
	case <-ctx.Done():
	}
}

// peopleAsked takes the questions of a session, and each change of one question.
func (a *app) peopleAsked(ctx context.Context, ev ExecEvent) {
	ws := ev.Workspace
	listed := map[string]bool{}
	for _, q := range ev.Questions {
		listed[q.ID] = true
		if err := a.takeQuestion(ctx, ev, q); ignoreNoChange(err) != nil {
			fmt.Fprintf(os.Stderr, "factory: keep a question to a person on card %s: %v\n", ev.Card, err)
		}
	}
	if ev.Kind == execPeople {
		for _, r := range a.openAsks(ws, ev.Card, ev.Run) {
			if !listed[r.Person.Question] {
				a.asksChecked.Delete(r.ID)
			}
		}
	}
	a.sendAsks(ctx, ws)
	if c, ok := a.store.card(ws, ev.Card); ok {
		a.touch(ws, c.ID, c.Board)
	}
}

// takeQuestion keeps how a question stands. A question that an agent of the card asked by its own command is new here.
func (a *app) takeQuestion(ctx context.Context, ev ExecEvent, q agentsapi.Question) error {
	ws, known := ev.Workspace, false
	for _, r := range a.store.personAsks(ws, "") {
		if r.Person.Question != q.ID {
			continue
		}
		known = true
		if err := a.keepQuestion(ctx, ws, r, q); err != nil {
			return err
		}
	}
	if known || ev.Run == "" {
		return nil
	}
	_, _, err := a.store.mutateGate(ctx, ws, ev.Card, func(c *Card, put func(Request) Request) error {
		agent, works := a.store.cardRun(ws, c.ID, ev.Run)
		request := hashID(requestPrefix, q.ID)
		if _, kept := a.store.request(ws, request); kept || !works {
			return errNoChange
		}
		r := Request{
			ID: request, Card: c.ID, Kind: requestPerson, Step: a.stepOfRun(ws, *c, ev.Run), From: agent, To: personAddress(q.To), Run: ev.Run, Ask: "@" + q.Handle + " " + q.Text, Created: cmp.Or(q.At, a.now()),
			Person: &personAsk{Question: q.ID, Handle: q.Handle, Session: q.From.Session, Post: hashID(entryPrefix, "question", q.ID)},
		}
		r, _ = r.takes(q)
		put(r)
		return nil
	})
	return err
}

// takeBackAsk ends an open question for the one who asked it, or for the owner when an agent did.
func (a *app) takeBackAsk(ctx context.Context, ws, card, request string) error {
	r, ok := a.store.request(ws, request)
	who := actorOf(ctx)
	switch {
	case !ok || r.Card != card || !r.asksPerson():
		return errNoPersonAsk
	case !r.askerIs(who):
		return errNotYourAsk
	}
	c, ok := a.store.card(ws, card)
	if !ok {
		return errCardNotFound
	}
	if err := mayChange(ctx, c.Board, contract.RightBoardAct); err != nil {
		return err
	}
	err := a.store.changeRequest(ctx, ws, r, func(r *Request) bool {
		if !r.Person.open() || r.Person.Back != "" {
			return false
		}
		next := *r.Person
		next.Back, r.Person = personID(who), &next
		return true
	})
	if err != nil {
		return err
	}
	a.sendAskNow(ctx, ws, r)
	return nil
}

func (a *app) withdrawAsk(ctx context.Context, ws string, r Request) error {
	q, err := a.exec.WithdrawQuestion(ctx, ws, agentsapi.QuestionRef{Question: r.Person.Question, Person: r.Person.Back})
	switch {
	case err == nil:
	case strings.Contains(err.Error(), refusedEnded):
		q, err = a.exec.AskPerson(ctx, ws, r.toAsk())
	case r.Person.State == "" && strings.Contains(err.Error(), refusedUnknown):
		q, err = agentsapi.Question{Ended: a.now(), Question: contract.Question{ID: r.Person.Question, State: agentsapi.QuestionWithdrawn}}, nil
	}
	if err != nil {
		return err
	}
	return a.keepQuestion(ctx, ws, r, q)
}

func (a *app) openAsks(ws, card, run string) []Request {
	return slices.DeleteFunc(a.store.personAsks(ws, card), func(r Request) bool { return r.Run != run || !r.Person.open() })
}

// runsNow are the sessions whose work the card waits for on its step.
func (a *app) runsNow(ws string, c Card) []string {
	if k := c.atWork(); k != nil {
		var out []string
		for _, s := range k.Seats {
			if s.State == seatWorking && s.Run != "" {
				out = append(out, s.Run)
			}
		}
		return out
	}
	if cl, ok := a.store.claim(ws, c.ID); ok && c.State == stateWorking {
		return []string{cl.Run}
	}
	return nil
}

// stepAsks are the open questions of the agents on the step of the card. A question of a person is not among them: it never stops the step.
func (a *app) stepAsks(ws string, c Card) []Request {
	var out []Request
	for _, run := range a.runsNow(ws, c) {
		out = append(out, a.openAsks(ws, c.ID, run)...)
	}
	return out
}

// waitedPeople names the people whom the card waits for: no agent on the step has a turn, and at least one asked a person.
func (a *app) waitedPeople(ws string, c Card) []string {
	if a.asksNow(ws, c) || slices.ContainsFunc(a.runsNow(ws, c), func(run string) bool { return !a.exec.Rests(run) }) {
		return nil
	}
	var names []string
	for _, r := range a.stepAsks(ws, c) {
		if name := a.whoName(ws, r.To); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}
