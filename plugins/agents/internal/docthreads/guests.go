package docthreads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const callsAgain = 30 * time.Second

// guestMessage is the form that the page gives an id. No name of another file of the thread has it, so the words of a guest replace nothing.
var guestMessage = regexp.MustCompile(`^m_[0-9a-f]{24}$`)

// Said is a reply of a guest. By is their name as Read keeps it.
type Said struct {
	Workspace string   `json:"-"`
	By        string   `json:"-"`
	Thread    string   `json:"-"`
	Message   string   `json:"message"`
	Text      string   `json:"text"`
	Pictures  []string `json:"pictures,omitempty"`
	Digest    string   `json:"digest"`
}

// addressed finds the people whom a question names. Nobody is asked when the list cannot be read.
func (s *Service) addressed(ctx context.Context, q Question) (people, who []contract.Member, err error) {
	if len(q.To) == 0 {
		return nil, nil, nil
	}
	if namesPeople(q.To) {
		if people, err = s.ports.People.Read(ctx, q.Workspace); err != nil {
			return nil, nil, fmt.Errorf("read who has access here: %w", err)
		}
	}
	who, code := called(q.Text, q.To, contract.Others(people, pluginsdk.PersonOf(q.By)))
	if code != "" {
		return nil, nil, refuse(code)
	}
	return people, who, nil
}

func (q Question) copyFor() GuestCopy {
	if q.Whole == "" {
		return GuestCopy{}
	}
	return GuestCopy{Sum: q.Whole, Place: q.CopyPlace.trimmed().short()}
}

// Invite puts a question to people alone. Neither the author nor a copy hears of it, and the last answer stays as it is.
func (s *Service) Invite(ctx context.Context, q Question) error {
	if err := q.check(); err != nil {
		return err
	}
	if !namesPeople(q.To) || namesAuthor(q.To) {
		return errors.New("a question to people names one or more of them and not the author")
	}
	q.Text = strings.TrimSpace(q.Text)
	l, err := s.join(ctx, q)
	if err != nil {
		return err
	}
	if err := s.invite(ctx, l, q); err != nil {
		s.leave(l)
		return err
	}
	return nil
}

func (s *Service) invite(ctx context.Context, l *live, q Question) error {
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	if known, err := t.has(q); known || err != nil {
		return err
	}
	people, who, err := s.addressed(ctx, q)
	if err != nil {
		return err
	}
	if code := mayNote(t.State, q.Text, len(q.Pictures)); code != "" {
		return refuse(code)
	}
	if t.State == "" {
		t.Repo, t.Rel = repoOf(t.Path)
	} else if !t.follow(q.Path) {
		return refuse(RefuseGone)
	}
	if _, err := s.receive(ctx, l, &t, q); err != nil {
		return err
	}
	t.call(q.Message, who, people, q.copyFor(), s.ports.Now().UTC())
	return s.put(ctx, l, t)
}

// TakeBack ends the access of one guest, also after their answer and after Resolve. A repeat changes nothing.
func (s *Service) TakeBack(ctx context.Context, workspace, by, thread, person string) error {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	return s.edit(ctx, l, func(t *Thread) bool { return t.end(person, GuestTaken, s.ports.Now().UTC()) })
}

// shared finds a thread for its guest. Any other thread, one that is not there and one that was taken back look the same.
func (s *Service) shared(ctx context.Context, workspace, by, thread string) (*live, []contract.Member, error) {
	if err := s.open(ctx, workspace); err != nil {
		return nil, nil, err
	}
	people, err := s.ports.People.Read(ctx, workspace)
	if err != nil {
		return nil, nil, fmt.Errorf("read who has access here: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.sharedLocked(workspace, pluginsdk.PersonOf(by), thread, people)
	if l == nil {
		return nil, nil, refuse(RefuseNotShared)
	}
	return l, people, nil
}

func (s *Service) sharedLocked(workspace, person, thread string, people []contract.Member) *live {
	sp := s.spaces[workspace]
	if sp == nil {
		return nil
	}
	l := sp.threads[thread]
	if l == nil || l.thread.State != StateOpen && l.thread.State != StateResolved || !mayRead(l.thread.guest(person), people) {
		return nil
	}
	return l
}

// Reply takes the words of a guest. They start nobody. The same message with the same digest is taken once.
func (s *Service) Reply(ctx context.Context, r Said) error {
	if !guestMessage.MatchString(r.Message) || !sumPattern.MatchString(r.Digest) {
		return errors.New("message must be m_ and 24 digits in hex, and digest a SHA-256 in hex")
	}
	r.Text = strings.TrimSpace(r.Text)
	l, people, err := s.shared(ctx, r.Workspace, r.By, r.Thread)
	if err != nil {
		return err
	}
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	g := t.guest(pluginsdk.PersonOf(r.By))
	if !mayRead(g, people) || t.State == StateDeleted {
		return refuse(RefuseNotShared)
	}
	if m := t.message(r.Message); m != nil {
		if m.By != ByGuest || m.Person != g.Person || m.Digest != r.Digest {
			return refuse(RefuseChanged)
		}
		return nil
	}
	if why := readOnly(&t, pluginsdk.PersonOf(t.By), people); why != "" {
		return &Refusal{Code: RefuseReadOnly, Words: why}
	}
	if code := mayNote(t.State, r.Text, len(r.Pictures)); code != "" {
		return refuse(code)
	}
	if data, err := json.Marshal(t); err != nil || len(data) > maxGuestValue {
		return errors.Join(err, refuse(RefuseFull))
	}
	m := Message{ID: r.Message, By: ByGuest, Person: g.Person, Handle: g.Handle, File: "g-" + r.Message + ".md", Version: g.Copy.Sum, Digest: r.Digest}
	if m.Version == "" {
		m.Version = t.Version.Sum
	}
	t.answered(g.Person)
	if err := s.add(ctx, l, &t, r.By, m, r.Text, r.Pictures); err != nil {
		return err
	}
	return s.put(ctx, l, t)
}

// GuestSeen is Seen for a guest.
func (s *Service) GuestSeen(ctx context.Context, workspace, by, thread, message string) error {
	l, _, err := s.shared(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	return s.edit(ctx, l, func(t *Thread) bool {
		return slices.ContainsFunc(visible(t.Messages), func(m Message) bool { return m.ID == message }) && t.see(by, message)
	})
}

// GuestPicture is Picture for a guest: only what they read names a picture for them.
func (s *Service) GuestPicture(ctx context.Context, workspace, by, thread, sum string) (string, error) {
	l, _, err := s.shared(ctx, workspace, by, thread)
	if err != nil {
		return "", err
	}
	t := s.snapshot(l)
	return s.pictureIn(&t, visible(t.Messages), sum)
}

// Asked is a question for the line in Needs you and for its page: the passage and the words of the message.
type Asked struct {
	Passage, Text string
	// File is the name of the document.
	File string
	// Waits says that the person did not answer yet.
	Waits bool
}

// Guest gives the words of a question to a person from memory. It is false for one who may not read them now, and while that is not known: then
// Moved comes when it is.
func (s *Service) Guest(workspace, person, thread, message string) (Asked, bool) {
	people, err := s.ports.People.Fresh(workspace)
	if err != nil {
		return Asked{}, false
	}
	s.mu.Lock()
	l := s.sharedLocked(workspace, person, thread, people)
	s.mu.Unlock()
	if l == nil {
		return Asked{}, false
	}
	return s.askedIn(l, person, message)
}

// Asked is Guest for a page, which waits. Without a message it is the last question to this person.
func (s *Service) Asked(ctx context.Context, workspace, person, thread, message string) (Asked, error) {
	l, _, err := s.shared(ctx, workspace, person, thread)
	if err != nil {
		return Asked{}, err
	}
	a, ok := s.askedIn(l, person, message)
	if !ok {
		return Asked{}, refuse(RefuseNotShared)
	}
	return a, nil
}

func (s *Service) askedIn(l *live, person, message string) (Asked, bool) {
	t := s.snapshot(l)
	i := -1
	for at, c := range t.Calls {
		if c.Person == person && (message == "" || c.Message == message) {
			i = at
		}
	}
	if i < 0 {
		return Asked{}, false
	}
	c := t.Calls[i]
	s.mu.Lock()
	text := l.texts[c.Message]
	s.mu.Unlock()
	if text == "" {
		text = wordsPicture
	}
	return Asked{File: filepath.Base(t.Path), Passage: s.ports.MaskText(t.Place.Quote), Text: s.cleanOf(&t)(text), Waits: c.State == CallWaiting}, true
}

// cleanOf takes secrets and full paths out of the words of a message. The passage and a copy keep their paths: the person chose to show that text.
func (s *Service) cleanOf(t *Thread) func(string) string {
	roots := []string{t.Repo, t.Copy.Cwd}
	if t.Rel != "" {
		roots = append(roots, strings.TrimSuffix(t.Path, string(filepath.Separator)+t.Rel))
	}
	if home, err := os.UserHomeDir(); err == nil {
		// A folder of the person is no root to show names from: what is in it keeps only its last name.
		roots = slices.DeleteFunc(roots, func(r string) bool { return r == home })
	}
	return func(text string) string { return withoutPaths(s.ports.MaskText(text), roots) }
}

// colleagues are the people for the list of a field. An empty list is right also while they are not read: then the page is drawn again.
func (s *Service) colleagues(workspace, by string) []PersonView {
	people, err := s.ports.People.Fresh(workspace)
	if err != nil {
		return nil
	}
	var out []PersonView
	for _, m := range contract.Others(people, pluginsdk.PersonOf(by)) {
		out = append(out, PersonView{ID: m.ID, Handle: m.Handle, Name: m.Name})
	}
	return out
}

func (s *Service) tellGuests(ctx context.Context, t Thread) {
	if len(t.Guests) > 0 {
		s.ports.GuestChanged(ctx, t.Workspace, t.ID)
	}
}

func callsKey(t Thread) string { return t.Workspace + "/" + t.ID }

// sendCalls tells the people of a thread what the thread says now. It begins after the locks of the caller, and a failure is tried again.
func (s *Service) sendCalls(l *live) {
	ctx := s.ports.Own("send the questions of a document to people")
	s.calls.Go(callsKey(s.snapshot(l)), func() {
		err := s.syncCalls(ctx, l)
		if err == nil {
			return
		}
		s.ports.Log("send the questions of a document to people", err)
		s.mu.Lock()
		waits := l.resends
		l.resends = true
		s.mu.Unlock()
		if !waits {
			go s.resend(ctx, l)
		}
	})
}

func (s *Service) resend(ctx context.Context, l *live) {
	select {
	case <-s.ports.Quit:
		return
	case <-time.After(callsAgain):
	}
	s.mu.Lock()
	l.resends = false
	s.mu.Unlock()
	s.sendCalls(l)
	s.sweep(ctx, s.snapshot(l).Workspace)
}

// syncCalls makes the questions of the thread in Needs you what the thread says. It reads the thread itself, so the last one is right, and the
// ends go first: nobody has two lines. Each step can be done again.
func (s *Service) syncCalls(ctx context.Context, l *live) error {
	t := s.snapshot(l)
	var errs []error
	for _, c := range t.Calls {
		if c.State != CallWaiting || t.State == StateDeleted {
			errs = append(errs, s.ports.Invites.End(ctx, t.invite(c), c.hides() || t.State == StateDeleted))
		}
	}
	if t.State == StateDeleted {
		return errors.Join(errs...)
	}
	for _, c := range t.waiting() {
		err := s.ports.Invites.Put(ctx, t.invite(c))
		if errors.Is(err, ErrNoAccess) {
			err = s.edit(ctx, l, func(t *Thread) bool { return t.end(c.Person, GuestLeft, s.ports.Now().UTC()) })
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (t *Thread) invite(c Call) Invite {
	return Invite{Workspace: t.Workspace, Thread: t.ID, Message: c.Message, Person: c.Person, From: pluginsdk.PersonOf(t.By)}
}

// greet goes on with the guests of a workspace whose threads were just read.
func (s *Service) greet(ctx context.Context, workspace string) {
	asked := s.withGuests(workspace)
	if len(asked) == 0 {
		return
	}
	for _, l := range asked {
		s.sendCalls(l)
	}
	s.ports.Invites.Moved(ctx, workspace)
	s.comparePeople(ctx, workspace)
}

func (s *Service) withGuests(workspace string) []*live {
	s.mu.Lock()
	defer s.mu.Unlock()
	sp := s.spaces[workspace]
	if sp == nil {
		return nil
	}
	var out []*live
	for _, l := range sp.threads {
		if len(l.thread.Guests) > 0 && l.thread.State != StateDeleted {
			out = append(out, l)
		}
	}
	return out
}

// PeopleChanged ends the access of guests who left these workspaces, or any of them when none is named.
func (s *Service) PeopleChanged(ctx context.Context, workspaces []string) {
	s.mu.Lock()
	if len(workspaces) == 0 {
		workspaces = slices.Collect(maps.Keys(s.spaces))
	}
	s.mu.Unlock()
	for _, workspace := range workspaces {
		s.comparePeople(ctx, workspace)
	}
}

// comparePeople also ends the access of a guest who left and came back since, and it draws the pages of all guests again.
func (s *Service) comparePeople(ctx context.Context, workspace string) {
	asked := s.withGuests(workspace)
	if len(asked) == 0 {
		return
	}
	people, err := s.ports.People.Read(ctx, workspace)
	if err != nil {
		// Who reads a thread is asked again each time, so this is only the note of it.
		s.ports.Log("compare the guests of documents with the people", err)
		go s.peopleAgain(workspace)
		return
	}
	for _, l := range asked {
		t := s.snapshot(l)
		s.tellGuests(ctx, t)
		if !t.settle(pluginsdk.PersonOf(t.By), people, time.Time{}) {
			continue
		}
		err := s.edit(ctx, l, func(t *Thread) bool { return t.settle(pluginsdk.PersonOf(t.By), people, s.ports.Now().UTC()) })
		var refused *Refusal
		if err != nil && !errors.As(err, &refused) {
			s.ports.Log("end the access of a guest", err)
			go s.peopleAgain(workspace)
		}
	}
}

func (s *Service) peopleAgain(workspace string) {
	select {
	case <-s.ports.Quit:
	case <-time.After(callsAgain):
		s.comparePeople(s.ports.Own("compare the guests of documents with the people"), workspace)
	}
}
