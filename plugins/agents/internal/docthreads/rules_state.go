package docthreads

import (
	"cmp"
	"slices"
	"time"
)

const (
	AnswerNone        = ""
	AnswerAsked       = "asked"
	AnswerAnswering   = "answering"
	AnswerDone        = "done"
	AnswerStopped     = "stopped"
	AnswerFailed      = "failed"
	AnswerInterrupted = "interrupted"
)

type change int

const (
	changeAsk change = iota
	changeFirst
	changeEnd
	changeStop
	// changeLost is the end of the process, also with the plugin.
	changeLost
	changeRefused
)

// next is the whole table of the states of an answer. ok is false when the change says nothing in this state, as a late word after a stop.
func next(state string, c change) (to string, ok bool) {
	runs := state == AnswerAsked || state == AnswerAnswering
	switch {
	case c == changeAsk:
		return AnswerAsked, !runs
	case !runs:
		return state, false
	case c == changeFirst:
		return AnswerAnswering, state == AnswerAsked
	case c == changeEnd && state == AnswerAsked, c == changeRefused:
		return AnswerFailed, true
	case c == changeEnd:
		return AnswerDone, true
	case c == changeStop:
		return AnswerStopped, true
	}
	return AnswerInterrupted, true
}

// retries says if the person can ask the same question again.
func retries(state string) bool {
	return state == AnswerStopped || state == AnswerFailed || state == AnswerInterrupted
}

// The codes of a refusal. The page shows the words as they are.
const (
	RefuseChanged     = "changed"
	RefuseEmpty       = "empty"
	RefuseBusy        = "busy"
	RefuseResolved    = "resolved"
	RefuseGone        = "gone"
	RefuseTooLarge    = "too_large"
	RefuseNoAuthor    = "no_author"
	RefuseAuthorGone  = "author_gone"
	RefuseUnavailable = "unavailable"

	// These are for a change of the document and for a note.
	RefuseEditing      = "editing"
	RefuseAuthorClosed = "author_closed"
	RefuseSent         = "sent"
	RefuseEdited       = "edited"
	RefuseRecipient    = "recipient"

	// These are for the people whom a question names.
	RefusePeople    = "people"
	RefuseNoVersion = "no_version"
	RefuseNotShared = "not_shared"
	RefuseReadOnly  = "read_only"
	RefuseFull      = "full"
)

var refusalWords = map[string]string{
	RefuseChanged:     "This question was sent before with other words.",
	RefuseEmpty:       "Write a question first.",
	RefuseBusy:        "Claude still answers here. Wait, or stop the answer.",
	RefuseResolved:    "This conversation is resolved. Reopen it to ask more.",
	RefuseGone:        "This conversation is no longer here.",
	RefuseTooLarge:    "The question is too long.",
	RefuseNoAuthor:    "Clubmate does not know which session wrote this document.",
	RefuseAuthorGone:  "The author’s session is no longer here.",
	RefuseUnavailable: "Questions are not available: the agent of the author cannot start a read-only conversation.",

	RefuseEditing:      "Claude already has a request for this passage. Wait for it, or cancel it.",
	RefuseAuthorClosed: whyClosed,
	RefuseSent:         "Claude already has this request",
	RefuseEdited:       "This note changed on another device. Look at it and save again.",
	RefuseRecipient:    "Another session answers for this document now. Look at the recipient and send again.",

	RefusePeople:    "Someone whom you asked has no access here now. Look at the names and send again.",
	RefuseNoVersion: "This version changed before you sent it. Ask without the whole document, or select the passage again.",
	RefuseNotShared: "This conversation is no longer shared with you.",
	RefuseReadOnly:  "Read only",
	RefuseFull:      "This conversation is full. Ask the reviewer to start a new one.",
}

// Refusal is a question or a press that changed nothing.
type Refusal struct{ Code, Words string }

func (r *Refusal) Error() string { return cmp.Or(r.Words, refusalWords[r.Code]) }

func refuse(code string) error { return &Refusal{Code: code} }

const (
	maxText     = 20_000
	maxQuote    = 16_000
	maxNear     = 200
	maxAround   = 12_000
	maxTalk     = 40_000
	maxPictures = 10
	maxFirst    = 200
)

// askFacts is all that decides if a question may go out.
type askFacts struct {
	// named says that somebody is known as the author, author says that this session is still here.
	named    bool
	author   bool
	copies   bool
	state    string
	answer   string
	text     int
	pictures int
	// draft asks only if the person may write here, before there is a text.
	draft bool
}

// factsOf has all but the question itself, which take adds.
func factsOf(t Thread, author Author, known bool) askFacts {
	return askFacts{named: t.Author.Session != "", author: known, copies: author.Copies, state: t.State, answer: t.Answer.State, draft: true}
}

// mayAsk is empty when the question may go out. The page, the handler and Retry ask the same rule.
func mayAsk(f askFacts) string {
	_, free := next(f.answer, changeAsk)
	switch {
	case f.state == StateDeleted:
		return RefuseGone
	case f.state == StateResolved:
		return RefuseResolved
	case !f.author && f.named:
		return RefuseAuthorGone
	case !f.author:
		return RefuseNoAuthor
	case !f.copies:
		return RefuseUnavailable
	case !free:
		return RefuseBusy
	case f.draft:
		return ""
	case f.text == 0 && f.pictures == 0:
		return RefuseEmpty
	case f.text > maxText, f.pictures > maxPictures:
		return RefuseTooLarge
	}
	return ""
}

// needsChoice says that another session has to answer.
func needsChoice(code string) bool {
	return code == RefuseNoAuthor || code == RefuseAuthorGone || code == RefuseUnavailable
}

// cameAt is when a message of these came, or the zero time for one that is not here.
func cameAt(messages []Message, id string) time.Time {
	if i := slices.IndexFunc(messages, func(m Message) bool { return m.ID == id }); i >= 0 {
		return messages[i].At
	}
	return time.Time{}
}

// unread are the words of others that came after the last message that the reader saw. An answer stands behind its question, so a newer message
// can stand below it.
func unread(messages []Message, seen string, own func(Message) bool) []Message {
	last := cameAt(messages, seen)
	return slices.DeleteFunc(slices.Clone(messages), func(m Message) bool { return own(m) || !m.At.After(last) })
}

const (
	whyRestart  = "Clubmate restarted before the answer was complete."
	whyLost     = "The agent stopped before the answer was complete."
	whyNoAnswer = "No answer came."
	whyModel    = "The author’s model is no longer offered. %s answers here."
	whyClosed   = "The author’s session is closed."
	whyNoRight  = "The person who asked may not start agents any more."
)
