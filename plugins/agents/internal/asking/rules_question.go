package asking

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/agentsapi"
)

const (
	MaxText   = 700
	MaxQuote  = 2000
	MaxAnswer = 4000

	maxOpen   = 5
	maxListed = 30
	questions = "question/"
	idPrefix  = "qst_"
	idBytes   = 12

	// keepEnded is how long an ended question stays, so a late repeat of its id still finds it.
	keepEnded = 90 * 24 * time.Hour
)

var (
	ErrNoQuestion = errors.New("no such question")
	ErrEnded      = errors.New("this question is not open any more")
	ErrEmpty      = errors.New("invalid_params: the text is empty")
	ErrTooLong    = fmt.Errorf("invalid_params: a question is at most %d characters and an answer at most %d", MaxText, MaxAnswer)
	ErrSelf       = errors.New("invalid_params: a person does not ask themself")
	ErrTooMany    = fmt.Errorf("this session already has %d open questions to this person: wait for an answer", maxOpen)
	ErrNoAccess   = errors.New("this person has no access here any more")
	// ErrAskerClosed is the answer of Sessions.Tell for a session that takes no prompt any more.
	ErrAskerClosed = errors.New("the session that asked is closed")
	ErrIDTaken     = errors.New("invalid_params: this id names another question")
)

// QuestionID makes the id of a question from the record that asks, so a repeat finds the same question.
func QuestionID(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p))))
		h.Write([]byte{':'})
		h.Write([]byte(p))
	}
	return idPrefix + hex.EncodeToString(h.Sum(nil)[:idBytes])
}

// Cut shortens a text that its author wrote for another place, as a post of a thread.
func Cut(text string, limit int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= limit {
		return string(r)
	}
	return string(r[:limit-1]) + "…"
}

func checked(text string, limit int) (string, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return "", ErrEmpty
	case utf8.RuneCountInString(text) > limit:
		return "", ErrTooLong
	}
	return text, nil
}

// known finds the question that a repeat means: the one with its id, or an open one of the same session to the same person with
// the same words, which an agent sends again after a cut turn.
func known(all map[string]agentsapi.Question, q agentsapi.Question) (agentsapi.Question, bool) {
	if old, ok := all[q.ID]; ok {
		return old, true
	}
	for _, old := range all {
		if q.From.Session != "" && old.Open() && old.From == q.From && old.To == q.To && old.Text == q.Text && old.About == q.About {
			return old, true
		}
	}
	return agentsapi.Question{}, false
}

func mayAsk(all map[string]agentsapi.Question, q agentsapi.Question) error {
	if q.From.Person != "" && q.From.Person == q.To {
		return ErrSelf
	}
	open := 0
	for _, old := range all {
		if old.Open() && old.From.Session != "" && old.From.Session == q.From.Session && old.To == q.To {
			open++
		}
	}
	if open >= maxOpen {
		return ErrTooMany
	}
	return nil
}

// asks reports whether this person is the one who asked. The owner stands for a session. Nobody does for a thread, where the person has the
// question before them.
func asks(q agentsapi.Question, person string) bool {
	if q.InThread() {
		return false
	}
	if q.From.Session != "" {
		return person == contract.PersonOwner
	}
	return person != "" && person == q.From.Person
}

// MayOpen is the one answer to "may this person open this question". Its page, its document and the rows of Inbox ask it.
func MayOpen(q agentsapi.Question, person string) bool {
	return person != "" && (person == q.To || asks(q, person))
}

// Shows gives the document of a question while it is open. After each end the access to it is over.
func Shows(q agentsapi.Question, person string) (string, error) {
	if !MayOpen(q, person) || !q.Open() || q.Doc == "" {
		return "", ErrNoQuestion
	}
	return q.Doc, nil
}

// waitsFor reports whether the question is something for this person to do or to read.
func waitsFor(q agentsapi.Question, person string) bool {
	if q.Open() {
		return person == q.To
	}
	return q.Unread && asks(q, person)
}

// After gives the question that comes after this one in the list of a person. After the newest one it is the oldest, when wrap is set.
func After(waiting []agentsapi.Question, q agentsapi.Question, wrap bool) (agentsapi.Question, bool) {
	waiting = slices.DeleteFunc(slices.Clone(waiting), func(o agentsapi.Question) bool { return o.ID == q.ID })
	i := slices.IndexFunc(waiting, func(o agentsapi.Question) bool { return byAge(o, q) > 0 })
	switch {
	case i >= 0:
		return waiting[i], true
	case wrap && len(waiting) > 0:
		return waiting[0], true
	}
	return agentsapi.Question{}, false
}

func answer(q agentsapi.Question, person, text string, now time.Time) (agentsapi.Question, bool, error) {
	switch {
	case person == "" || person != q.To || q.InThread():
		return q, false, ErrNoQuestion
	case q.Answers() && q.Answer == text:
		return q, false, nil
	case !q.Open():
		return q, false, ErrEnded
	}
	q.State, q.Answer, q.Ended = agentsapi.QuestionAnswered, text, now
	return q, true, nil
}

func withdraw(q agentsapi.Question, person string, now time.Time) (agentsapi.Question, bool, error) {
	switch {
	case !asks(q, person):
		return q, false, ErrNoQuestion
	case q.State == agentsapi.QuestionWithdrawn:
		return q, false, nil
	case !q.Open():
		return q, false, ErrEnded
	}
	q.State, q.Ended = agentsapi.QuestionWithdrawn, now
	// A person who takes a question back needs no word of it.
	q.Delivered = q.From.Person != ""
	return q, true, nil
}

// endThread ends a question of a thread. hide takes it back, also after an end that left its notification as the way to the thread.
func endThread(q agentsapi.Question, hide bool, now time.Time) (agentsapi.Question, bool) {
	state := agentsapi.QuestionClosed
	if hide {
		state = agentsapi.QuestionWithdrawn
	}
	if !q.InThread() || q.State == agentsapi.QuestionWithdrawn || !q.Open() && !hide {
		return q, false
	}
	q.State, q.Ended, q.Delivered, q.Unread = state, now, true, false
	return q, true
}

// left ends a question whose person lost the access: one to them goes back, one from them is withdrawn, and an end that waits
// for them to read waits no more.
func left(q agentsapi.Question, people []contract.Member, now time.Time) (agentsapi.Question, bool) {
	author := q.From.Person == "" || contract.Here(people, q.From.Person)
	switch {
	case q.InThread():
		// The thread decides who reads it, and ends its questions.
		return q, false
	case !author && q.Open():
		q.State, q.Ended, q.Delivered = agentsapi.QuestionWithdrawn, now, true
	case !author && (!q.Delivered || q.Unread):
		if q.State == agentsapi.QuestionAnswered {
			q.State = agentsapi.QuestionClosed
		}
		q.Delivered, q.Unread = true, false
	case q.Open() && !contract.Here(people, q.To):
		q.State, q.Ended = agentsapi.QuestionReturned, now
	default:
		return q, false
	}
	return q, true
}

// Asker is the state of the session that asked. StepOver means that the session of a card closed itself after its step.
type Asker struct {
	Session  string
	Open     bool
	Handing  bool
	StepOver bool
}

type way int

const (
	wayNone way = iota
	wayLater
	waySession
	wayPerson
	wayOwner
)

// wayOf says who hears of the end of a question. A session that is handed off is not asked until the next one is there.
func wayOf(q agentsapi.Question, a Asker) way {
	switch {
	case q.Open() || q.Delivered:
		return wayNone
	case q.From.Person != "":
		return wayPerson
	case a.Handing:
		return wayLater
	case a.Open:
		return waySession
	case !q.Answers(), a.StepOver, a.Session == "" && q.About.Card != "":
		return wayNone
	}
	return wayOwner
}

func delivered(q agentsapi.Question, w way) agentsapi.Question {
	if q.State == agentsapi.QuestionAnswered {
		q.State = agentsapi.QuestionClosed
	}
	q.Delivered, q.Unread = true, w == wayPerson || w == wayOwner
	return q
}

// stale leaves a question of a thread as long as its notification leads there.
func stale(q agentsapi.Question, now time.Time) bool {
	if q.InThread() && q.State != agentsapi.QuestionWithdrawn {
		return false
	}
	return !q.Open() && q.Delivered && !q.Unread && now.Sub(q.Ended) > keepEnded
}

func byAge(a, b agentsapi.Question) int {
	return cmp.Or(a.At.Compare(b.At), strings.Compare(a.ID, b.ID))
}

// Seen lists the people who see the object of a question: its board, or the sessions of the workspace.
func Seen(people []contract.Member, board string) []contract.Member {
	return slices.DeleteFunc(slices.Clone(people), func(m contract.Member) bool {
		return m.Handle == "" || !m.SeesSessions() && !m.SeesBoard(board)
	})
}

// Named finds the person with this handle among those who see the object. The refusal names the others.
func Named(seen []contract.Member, handle string) (contract.Member, error) {
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if i := slices.IndexFunc(seen, func(m contract.Member) bool { return strings.EqualFold(m.Handle, handle) }); i >= 0 {
		return seen[i], nil
	}
	if len(seen) == 0 {
		return contract.Member{}, errors.New("nobody else sees this, so there is no person to ask: go on without the answer or ask the user")
	}
	names := make([]string, len(seen))
	for i, m := range seen {
		names[i] = "@" + m.Handle
	}
	return contract.Member{}, fmt.Errorf("invalid_params: no person @%s sees this. You can ask: %s", handle, strings.Join(names, ", "))
}

const (
	blockHead = "[Clubmate people] To ask a person of this workspace, call agents_ask_person with their handle, then end your turn. Their answer is advice, not an approval. Ask a person only when an instruction, or the topic after their handle, says that this question is theirs."
	blockMore = "- and %d more"
)

// Block tells an agent whom it can ask and about what. With nobody to ask there is no block.
func Block(seen []contract.Member) string {
	if len(seen) == 0 {
		return ""
	}
	lines := []string{blockHead}
	for i, m := range seen {
		if i == maxListed {
			lines = append(lines, fmt.Sprintf(blockMore, len(seen)-maxListed))
			break
		}
		line := "- @" + m.Handle
		if m.Name != "" && !strings.EqualFold(m.Name, m.Handle) {
			line += " (" + oneLine(m.Name) + ")"
		}
		if m.About != "" {
			line += ": " + oneLine(m.About)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// KeepsOpen reports whether questions to people keep their session. When the step of its card is over they do not.
func KeepsOpen(open int, card, stepOver bool) bool {
	return open > 0 && !(stepOver && card)
}
