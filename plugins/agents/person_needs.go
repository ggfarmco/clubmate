package main

import (
	"context"
	"iter"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/factoryapi"
)

// personNeeds connects what waits for people other than the owner with the Inbox, the counts and the notifications.
type personNeeds struct {
	asking.PersonNeeds
	personPorts
	// people is the one list of people of the plugin: the questions compare with it too.
	people *pluginsdk.People
	// asks lists the questions that wait for a person in a workspace: to them, and theirs that ended. It never waits.
	asks func(workspace, person string) []personAsk
}

// personPorts is what personNeeds needs from the rest of the plugin.
type personPorts struct {
	host      *pluginsdk.Host
	notes     *notifier
	questions func() *asking.Questions
	cards     func(ctx context.Context, workspace string, again func(context.Context)) *factoryapi.Refs
	title     func(session string) string
	// thread has the words of a question of a thread, when this person may read them now.
	thread func(q agentsapi.Question, person string) (docthreads.Asked, bool)
}

func (p *personNeeds) wire(ports personPorts) {
	p.personPorts = ports
	p.people = p.host.NewPeople(func(ctx context.Context, workspace string) {
		p.questions().Check(workspace)
		p.moved(ctx, workspace)
		for _, route := range []string{routeSession, routeAskDoc, routeAskForm, docsapi.RouteThreads} {
			logError("draw "+route+" after a change of the people", p.host.Invalidate(ctx, workspace, route, nil))
		}
	})
	p.asks = func(workspace, person string) []personAsk {
		var out []personAsk
		for _, q := range p.questions().For(workspace, person) {
			place := p.place(q, person)
			if q.InThread() {
				asked, ok := p.thread(q, person)
				if !ok {
					continue
				}
				q.Text, place = asking.Cut(asked.Text, asking.MaxText), askPlace{Doc: asked.File}.words()
			}
			ask := personAsk{Question: q.Question, Asker: p.questions().Outside.AskerName(q), Place: place}
			if !q.Open() {
				title, text := agentsapi.PersonNews(q)
				ask.End = &askEnd{Title: title, Text: text, At: q.Ended}
			}
			out = append(out, ask)
		}
		return out
	}
}

// place names where a question stands, in the words that this person has a right to.
func (p *personNeeds) place(q agentsapi.Question, person string) string {
	return p.placeOf(q, person).words()
}

// placeOf gives the parts of the place that this person has a right to read.
func (p *personNeeds) placeOf(q agentsapi.Question, person string) askPlace {
	owner := person == contract.PersonOwner
	reader, err := p.people.Named(q.Workspace, person)
	if !owner && err != nil {
		return askPlace{}
	}
	at := askPlace{Doc: q.Doc, Reads: owner || reader.SeesSessions()}
	if q.About.Card != "" {
		if refs := p.cards(p.host.Own("name the card of a question"), q.Workspace, func(ctx context.Context) { p.moved(ctx, q.Workspace) }); refs != nil {
			if ref, ok := refs.Find(q.About.Card); ok && (owner || reader.SeesBoard(ref.Board)) {
				at.Card = ref
			}
		}
	} else if at.Reads {
		at.Session = p.title(q.About.Session)
	}
	return at
}

// sees reports whether the person has access to the workspace now. A list of people that is not read yet hides it: moved draws the
// Inbox again when it is.
func (p *personNeeds) sees(workspace, person string) bool {
	return slices.Contains(p.members(workspace), person)
}

func (p *personNeeds) members(workspace string) []string {
	if p.people == nil {
		return nil
	}
	list, err := p.people.Of(workspace)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range list {
		if !m.Gone {
			out = append(out, m.ID)
		}
	}
	return out
}

func (p *personNeeds) rows(workspace, person string) []waitingRow {
	var asks []personAsk
	if p.asks != nil {
		asks = p.asks(workspace, person)
	}
	return personRows(workspace, person, asks, p.List(workspace))
}

// addTo puts what waits for the person into the activity of the workspaces.
func (p *personNeeds) addTo(activity map[string]workspaceActivity, person string, workspaces iter.Seq[string]) {
	for ws := range workspaces {
		if rows := p.rows(ws, person); len(rows) > 0 {
			activity[ws] = activity[ws].withRows(rows)
		}
	}
}

// takenBack reports whether the question of a notification to this person was taken back, so the notification has nothing to open.
func (p *personNeeds) takenBack(question, person string) bool {
	if question == "" || p.questions == nil {
		return false
	}
	q, err := p.questions().Get(question, person)
	return err == nil && q.To == person && q.State == agentsapi.QuestionWithdrawn
}

func (p *personNeeds) listed(workspace, key string) bool {
	return slices.ContainsFunc(p.List(workspace), func(h homeNeed) bool { return keyOfNeed(h.Entry) == key })
}

// set takes the entries of a plugin that name another person, and gives what the plugin had listed before.
func (p *personNeeds) set(ctx context.Context, workspace, home string, entries []needEntry) []needEntry {
	prev := p.Set(workspace, home, entries)
	if len(prev)+len(entries) == 0 {
		return nil
	}
	for _, e := range needsAdded(prev, entries) {
		p.notes.cardAsks(workspace, home, e, func() bool { return p.listed(workspace, keyOfNeed(e)) })
	}
	p.withdraw(workspace, needsGone(prev, entries))
	p.moved(ctx, workspace)
	return prev
}

func (p *personNeeds) withdraw(workspace string, gone []needEntry) {
	if p.notes == nil {
		return
	}
	for _, e := range gone {
		p.notes.withdrawn(cardResolved(workspace, keyOfNeed(e)))
	}
}

// dropHome hides the entries of a plugin that stopped. Their notifications stay unless it was turned off.
func (p *personNeeds) dropHome(ctx context.Context, home string, off bool) {
	for _, ws := range p.Of(home) {
		prev := p.Set(ws, home, nil)
		if off {
			p.withdraw(ws, prev)
		}
		p.moved(ctx, ws)
	}
}

// moved draws the Inbox and the pages of questions again and tells each person of the workspace how much waits for them.
func (p *personNeeds) moved(ctx context.Context, workspace string) {
	if p.host == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	logError("refresh Inbox", p.host.Invalidate(ctx, "", routeInbox, nil))
	logError("refresh the pages of questions", p.host.Invalidate(ctx, workspace, routeQuestion, nil))
	logError("tell how much waits for people", p.Tell(ctx, workspace, func() map[string]int {
		out := map[string]int{}
		for _, person := range p.members(workspace) {
			out[person] = len(p.rows(workspace, person))
		}
		return out
	}, func(ctx context.Context, person string, count int) error {
		return p.host.SetNeedsPerson(ctx, workspace, sectionID, person, count)
	}))
}
