package main

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/agentsapi"
)

const (
	requestPerson = "person"

	// askRefused is an end that only Factory has: Agents did not take the question.
	askRefused = "refused"

	refusedNoAccess = "no access here any more"
	refusedArgs     = "invalid_params: "
	refusedMany     = "already has "
	refusedUnknown  = "no such question"
	refusedEnded    = "not open any more"

	manyAddressees = "this text names %s: leave the one name that the question is for"
	notOnBoard     = "@%s has no access to this board"
)

var (
	errNoPersonAsk = errors.New("this question is not on this card")
	errNotYourAsk  = errors.New("only the person who asked can take this question back")
)

// personAsk is a question to a person on a card. With no State Agents does not have the question yet, so the pull loop sends it.
type personAsk struct {
	Question string    `json:"question"`
	Handle   string    `json:"handle"`
	Session  string    `json:"session,omitempty"`
	State    string    `json:"state,omitempty"`
	Why      string    `json:"why,omitempty"`
	Answer   string    `json:"answer,omitempty"`
	Ended    time.Time `json:"ended,omitzero"`
	Post     string    `json:"post"`
	// Back is the person who takes the question back, until Agents knows it.
	Back string `json:"back,omitempty"`
	// Told says that the thread has the question, and the answer when there is one.
	Told bool `json:"told,omitempty"`
}

func (p personAsk) open() bool { return p.State == "" || p.State == agentsapi.QuestionOpen }

func (r Request) asksPerson() bool { return r.Kind == requestPerson && r.Person != nil }

// takes gives the request with what Agents knows of the question. An end never becomes open again: a reply can be older than an event.
func (r Request) takes(q agentsapi.Question) (Request, bool) {
	was := *r.Person
	if !was.open() {
		return r, false
	}
	now := was
	now.Question, now.Handle, now.State = q.ID, cmp.Or(q.Handle, was.Handle), q.State
	if !q.Open() {
		now.Ended = q.Ended
	}
	if q.Answers() {
		now.State, now.Answer, now.Told = agentsapi.QuestionAnswered, q.Answer, false
	}
	r.Person = &now
	return r, now != was
}

// refuses gives the end of a question that Agents will never take. For any other error the question is sent again.
func (p personAsk) refuses(err error, now time.Time) (personAsk, bool) {
	text := err.Error()
	switch {
	case strings.Contains(text, refusedNoAccess):
		p.State = agentsapi.QuestionReturned
	case strings.Contains(text, refusedArgs), strings.Contains(text, refusedMany):
		p.State, p.Why = askRefused, strings.TrimPrefix(text[max(0, strings.Index(text, refusedArgs)):], refusedArgs)
	default:
		return p, false
	}
	p.Ended = now
	return p, true
}

func (r Request) askLine(now time.Time) string {
	p := *r.Person
	if p.State == askRefused {
		return "The question to @" + p.Handle + " was not sent. " + upperFirst(p.Why) + "."
	}
	return agentsapi.PersonLine(agentsapi.Question{
		Question: contract.Question{State: cmp.Or(p.State, agentsapi.QuestionOpen), At: r.Created},
		Handle:   p.Handle, Ended: p.Ended,
	}, now)
}

// askWords are the words of the question without the handle that it starts with.
func (r Request) askWords() string {
	text, lead := strings.TrimSpace(r.Ask), "@"+r.Person.Handle
	if len(text) > len(lead) && strings.EqualFold(text[:len(lead)], lead) && strings.ContainsRune(" ,:\n", rune(text[len(lead)])) {
		return strings.TrimLeft(text[len(lead):], " ,:\n")
	}
	return text
}

// askerIs says who takes a question back: the one who asked it, and the owner for an agent.
func (r Request) askerIs(who Address) bool {
	return r.From == who || who == userLocal && !isHuman(r.From)
}

// peopleIn finds the people whom a text names by @handle, never the one who wrote it.
func peopleIn(people []contract.Member, text string, by Address) []contract.Member {
	lower := strings.ToLower(text)
	return slices.DeleteFunc(slices.Clone(people), func(m contract.Member) bool {
		return m.Gone || personAddress(m.ID) == by || !mentioned(lower, m.Handle)
	})
}

// withoutHandles leaves the names that are not of these people, so an agent of the same name is not named too.
func withoutHandles(text string, people []contract.Member) string {
	lower := strings.ToLower(text)
	for _, m := range people {
		for from, to := mentionAt(lower, m.Handle); from >= 0; from, to = mentionAt(lower, m.Handle) {
			lower = lower[:from] + " " + lower[to:]
		}
	}
	return lower
}
