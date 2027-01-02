package docthreads

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"clubmate/pkg/contract"
)

const (
	maxMentions = 20
	// maxGuestValue keeps a part of a value of the storage free, so that a guest cannot fill the thread until Take back has no place in it.
	maxGuestValue = 192 << 10
	wordsPicture  = "Picture"
)

// mayRead is the one rule of what a guest may read, also of a thread that is closed.
func mayRead(g *Guest, people []contract.Member) bool {
	return g != nil && g.End == "" && slices.ContainsFunc(people, func(m contract.Member) bool { return m.ID == g.Person && !m.Gone && m.Joined == g.Joined })
}

// readOnly says why a guest who reads the thread cannot write in it. It is empty when they can: that needs somebody who reads the answer.
func readOnly(t *Thread, reviewer string, people []contract.Member) string {
	switch {
	case t.State == StateResolved:
		return "Resolved · " + refusalWords[RefuseReadOnly]
	case t.State != StateOpen || !contract.Here(people, reviewer):
		return refusalWords[RefuseReadOnly]
	}
	return ""
}

func (t *Thread) guest(person string) *Guest {
	i := slices.IndexFunc(t.Guests, func(g Guest) bool { return g.Person == person })
	if i < 0 {
		return nil
	}
	return &t.Guests[i]
}

func namesPeople(to []Mention) bool {
	return slices.ContainsFunc(to, func(m Mention) bool { return m.Person != MentionAuthor })
}

func namesAuthor(to []Mention) bool {
	return slices.ContainsFunc(to, func(m Mention) bool { return m.Person == MentionAuthor })
}

// called finds the people whom the picked names of a text mean, each once. A name that is not where it has to be calls nobody, and the message
// is refused.
func called(text string, to []Mention, others []contract.Member) ([]contract.Member, string) {
	if len(to) > maxMentions {
		return nil, RefusePeople
	}
	units := utf16.Encode([]rune(text))
	var out []contract.Member
	end := 0
	for _, m := range to {
		if m.Start < end || m.End <= m.Start || m.End > len(units) {
			return nil, RefusePeople
		}
		end = m.End
		word := string(utf16.Decode(units[m.Start:m.End]))
		if m.Person == MentionAuthor {
			if !strings.HasPrefix(word, "@") {
				return nil, RefusePeople
			}
			continue
		}
		i := slices.IndexFunc(others, func(o contract.Member) bool { return o.ID == m.Person })
		if i < 0 || !strings.EqualFold(word, "@"+others[i].Handle) {
			return nil, RefusePeople
		}
		if !slices.ContainsFunc(out, func(o contract.Member) bool { return o.ID == m.Person }) {
			out = append(out, others[i])
		}
	}
	return out, ""
}

// call asks these people in a message. Who reads the thread already keeps what they have, and a copy only adds to it.
func (t *Thread) call(message string, who, people []contract.Member, give GuestCopy, now time.Time) {
	for _, m := range who {
		g := t.guest(m.ID)
		if !mayRead(g, people) {
			t.end(m.ID, GuestLeft, now)
			t.Guests = slices.DeleteFunc(t.Guests, func(o Guest) bool { return o.Person == m.ID })
			t.Guests = append(t.Guests, Guest{Person: m.ID, Handle: m.Handle, Joined: m.Joined, At: now})
			g = t.guest(m.ID)
		}
		if give.Sum != "" {
			g.Copy = give
		}
		t.move(CallReplaced, func(c Call) bool { return c.Person == m.ID })
		t.Calls = append(t.Calls, Call{Message: message, Person: m.ID, At: now, State: CallWaiting})
	}
}

// move ends the questions that wait.
func (t *Thread) move(state string, which func(Call) bool) {
	for i := range t.Calls {
		if c := &t.Calls[i]; c.State == CallWaiting && which(*c) {
			c.State = state
		}
	}
}

func (t *Thread) answered(person string) {
	t.move(CallAnswered, func(c Call) bool { return c.Person == person })
}

func (t *Thread) closeCalls() { t.move(CallClosed, func(Call) bool { return true }) }

// end takes the access of a guest away, with the copy and with the way in from each question.
func (t *Thread) end(person, how string, now time.Time) bool {
	g := t.guest(person)
	if g == nil || g.End != "" {
		return false
	}
	g.End, g.EndAt, g.Copy = how, now, GuestCopy{}
	for i := range t.Calls {
		if t.Calls[i].Person == person {
			t.Calls[i].State = CallEnded
		}
	}
	return true
}

// settle compares the guests with the people of the workspace. Without the reviewer nobody waits for an answer.
func (t *Thread) settle(reviewer string, people []contract.Member, now time.Time) bool {
	changed := false
	for _, g := range slices.Clone(t.Guests) {
		if !mayRead(&g, people) {
			changed = t.end(g.Person, GuestLeft, now) || changed
		}
	}
	if len(t.waiting()) > 0 && !contract.Here(people, reviewer) {
		t.closeCalls()
		changed = true
	}
	return changed
}

func (t *Thread) waiting() []Call {
	return slices.DeleteFunc(slices.Clone(t.Calls), func(c Call) bool { return c.State != CallWaiting })
}

// hides says that the notification of a question goes too. After an answer or Resolve it stays as the way to the thread.
func (c Call) hides() bool { return c.State == CallEnded || c.State == CallReplaced }

// visible are the messages that a guest reads. A note was for its writer or for the author, and so was the answer to it.
func visible(messages []Message) []Message {
	notes := map[string]bool{}
	for _, m := range messages {
		notes[m.ID] = m.Note != ""
	}
	return slices.DeleteFunc(slices.Clone(messages), func(m Message) bool { return m.Note != "" || notes[m.Answers] })
}

// PeopleView is what the reviewer sees of the people whom they asked. The clients add only the time since Since.
type PeopleView struct {
	Waiting *WaitingView `json:"waiting,omitempty"`
	// Replied is there while a reply is unread.
	Replied string      `json:"replied,omitempty"`
	Guests  []GuestView `json:"guests"`
}

type WaitingView struct {
	Short string    `json:"short"`
	Words string    `json:"words"`
	Since time.Time `json:"since"`
}

// GuestView is one person. State is waiting, reads, taken or left, and Words say it.
type GuestView struct {
	Person string    `json:"person"`
	Handle string    `json:"handle"`
	State  string    `json:"state"`
	Words  string    `json:"words"`
	Since  time.Time `json:"since"`
}

const guestReads = "reads"

func waitingFor(whom string) string { return "Waiting for " + whom }

func (t *Thread) peopleView(unread []Message) *PeopleView {
	if len(t.Guests) == 0 {
		return nil
	}
	v := &PeopleView{}
	waiting := t.waiting()
	for _, g := range t.Guests {
		o := GuestView{Person: g.Person, Handle: g.Handle, State: guestReads, Words: fmt.Sprintf("@%s can read this thread", g.Handle), Since: g.At}
		i := slices.IndexFunc(waiting, func(c Call) bool { return c.Person == g.Person })
		switch {
		case g.End == GuestTaken:
			o.State, o.Words, o.Since = g.End, fmt.Sprintf("Question to @%s taken back", g.Handle), g.EndAt
		case g.End != "":
			o.State, o.Words, o.Since = g.End, fmt.Sprintf("@%s left the workspace", g.Handle), g.EndAt
		case i >= 0:
			o.State, o.Words, o.Since = CallWaiting, waitingFor("@"+g.Handle), waiting[i].At
		}
		v.Guests = append(v.Guests, o)
	}
	if len(waiting) > 0 {
		short := fmt.Sprintf("%d people", len(waiting))
		if len(waiting) == 1 {
			short = "@" + t.guest(waiting[0].Person).Handle
		}
		v.Waiting = &WaitingView{Short: short, Words: waitingFor(short), Since: waiting[0].At}
	}
	v.Replied = repliedWords(unread)
	return v
}

func repliedWords(unread []Message) string {
	var who []string
	for _, m := range unread {
		if m.By == ByGuest && !slices.Contains(who, "@"+m.Handle) {
			who = append(who, "@"+m.Handle)
		}
	}
	switch len(who) {
	case 0:
		return ""
	case 1, 2:
		return strings.Join(who, " and ") + " replied"
	}
	return fmt.Sprintf("%d people replied", len(who))
}
