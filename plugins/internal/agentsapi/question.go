package agentsapi

import (
	"time"

	"clubmate/pkg/contract"
)

// TopicPersonQuestion carries a Question each time its state changes. An event can be lost, so a reader that starts asks
// agents.question-ask again with the ids of its open questions: a repeat gives the question as it is now.
const TopicPersonQuestion = "agents.person-question"

// The states of a question to a person. Only an answer goes through "answered": it is stored there until it is delivered.
const (
	QuestionOpen      = "open"
	QuestionAnswered  = "answered"
	QuestionClosed    = "closed"
	QuestionWithdrawn = "withdrawn"
	QuestionReturned  = "returned"
)

// AskPerson puts one question to one person, whose id is To. A second call with the same id changes nothing and gives the Question
// as it is now. With no From the one who called asks.
type AskPerson struct {
	ID    string                `json:"id"`
	From  contract.QuestionFrom `json:"from,omitzero"`
	To    string                `json:"to"`
	Text  string                `json:"text"`
	Quote string                `json:"quote,omitempty"`
	Show  string                `json:"show,omitempty"`
	contract.QuestionAbout
}

// QuestionRef names a question for agents.question-withdraw and agents.question-doc.
type QuestionRef struct {
	Question string `json:"question"`
	// Person is who acts, when a plugin calls for itself for a person who may not call it.
	Person string `json:"person,omitempty"`
}

// QuestionDoc is the document that a question shows to the person whom it asks.
type QuestionDoc struct {
	Path string `json:"path"`
	// Asker is the name of who asks.
	Asker string `json:"asker"`
	// Access says how long this person can read it.
	Access string `json:"access"`
}

// Question is a question as Agents keeps it. Handle is the one that the person had when they were asked.
type Question struct {
	contract.Question
	Handle string    `json:"handle"`
	Ended  time.Time `json:"ended,omitzero"`
	// Unread is an end that a person has yet to see: the one who asked, or the owner for a session that is closed.
	Unread bool `json:"unread,omitempty"`
}

func (q Question) Open() bool { return q.State == QuestionOpen }

// Answers reports whether the person answered, delivered or not.
func (q Question) Answers() bool { return q.State == QuestionAnswered || q.State == QuestionClosed }

// PersonAsk is an open question to a person on the row of the session that asked it.
type PersonAsk struct {
	Question string    `json:"question"`
	Person   string    `json:"person"`
	Handle   string    `json:"handle"`
	Text     string    `json:"text"`
	Since    time.Time `json:"since"`
}
