package docthreads

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/docrender"
	"clubmate/plugins/internal/gitrepo"
)

const (
	AuthorKnown       = "known"
	AuthorUnknown     = "unknown"
	AuthorUnavailable = "unavailable"
)

// AuthorView is who answers about the document.
type AuthorView struct {
	State   string       `json:"state"`
	Session string       `json:"session,omitempty"`
	Title   string       `json:"title,omitempty"`
	Closed  bool         `json:"closed,omitempty"`
	Words   string       `json:"words,omitempty"`
	Choose  []ChoiceView `json:"choose,omitempty"`
	// Fix is what the first Fix this about this document would get.
	Fix *RefusalView `json:"fix,omitempty"`
	// Checks counts the changes that the person did not look at yet.
	Checks   int           `json:"checks,omitempty"`
	Notes    *NotesView    `json:"notes,omitempty"`
	Reviewed *ReviewedView `json:"reviewed,omitempty"`
	// People are those whom the person can ask beside the author.
	People []PersonView `json:"people,omitempty"`
}

type PersonView struct {
	ID     string `json:"id"`
	Handle string `json:"handle"`
	Name   string `json:"name,omitempty"`
}

type ChoiceView struct {
	Session string    `json:"session"`
	Title   string    `json:"title"`
	Agent   string    `json:"agent"`
	Closed  bool      `json:"closed,omitempty"`
	At      time.Time `json:"at"`
}

type MessageView struct {
	ID       string    `json:"id"`
	By       string    `json:"by"`
	Text     string    `json:"text"`
	HTML     string    `json:"html,omitempty"`
	Pictures []Picture `json:"pictures,omitempty"`
	At       time.Time `json:"at"`
	Digest   string    `json:"digest,omitempty"`
	Note     string    `json:"note,omitempty"`
	// Name is how a guest is called.
	Name string    `json:"name,omitempty"`
	To   []Mention `json:"to,omitempty"`
}

type AnswerView struct {
	State     string    `json:"state"`
	Message   string    `json:"message,omitempty"`
	Activity  string    `json:"activity,omitempty"`
	Why       string    `json:"why,omitempty"`
	Choose    bool      `json:"choose,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	ActiveAt  time.Time `json:"activeAt,omitzero"`
	Retry     bool      `json:"retry,omitempty"`
}

// RefusalView is what the next question or Retry here would get. The page shows it before the press.
type RefusalView struct {
	Code  string `json:"code"`
	Words string `json:"words"`
}

// choose says that only another session can take a change. This holds too when only another one can answer.
func (r *RefusalView) choose() bool { return r != nil && needsOpenAuthor(r.Code) }

// ThreadView is one thread for the person who has it. Live is the part of the answer that came so far.
type ThreadView struct {
	ID       string        `json:"id"`
	State    string        `json:"state"`
	Place    Place         `json:"place"`
	Sum      string        `json:"sum"`
	Author   string        `json:"author"`
	Unread   int           `json:"unread"`
	Count    int           `json:"count"`
	Messages []MessageView `json:"messages"`
	Answer   AnswerView    `json:"answer"`
	Refusal  *RefusalView  `json:"refusal,omitempty"`
	// Places has the passage in later versions, the newest last.
	Places []PlaceAt `json:"places,omitempty"`
	// Now is where the passage stands in the file, when that is known.
	Now *SeatView `json:"now,omitempty"`
	// Check says that the last change waits for a look of the person.
	Check bool         `json:"check,omitempty"`
	Fix   *RefusalView `json:"fix,omitempty"`
	Edit  *EditView    `json:"edit,omitempty"`
	// People are those whom the person asked here.
	People *PeopleView `json:"people,omitempty"`
	Live   string      `json:"-"`
}

// Screen is what one person sees beside a document: the author, and their own threads in the order of their making.
func (s *Service) Screen(ctx context.Context, workspace, by, path string) (AuthorView, []ThreadView, error) {
	if err := s.open(ctx, workspace); err != nil {
		return AuthorView{}, nil, err
	}
	author, err := s.authorView(ctx, workspace, path)
	if err != nil {
		return AuthorView{}, nil, err
	}
	author.People = s.colleagues(workspace, by)
	choose := author.State != AuthorKnown || author.Fix.choose()
	var views []ThreadView
	threads := s.ofDocument(workspace, by, path)
	s.seats(ctx, workspace, by, path, threads)
	if author.Notes, err = s.notesView(ctx, workspace, path, threads); err != nil {
		return AuthorView{}, nil, err
	}
	if author.Reviewed, err = s.reviewedOf(ctx, workspace, by, path); err != nil {
		return AuthorView{}, nil, err
	}
	for _, l := range threads {
		v, err := s.threadView(ctx, l, by)
		if err != nil {
			return AuthorView{}, nil, err
		}
		choose = choose || v.Answer.Choose || v.Fix.choose() || v.Edit != nil && slices.Contains(v.Edit.Acts, ActChoose)
		if v.Check {
			author.Checks++
		}
		views = append(views, v)
	}
	if choose {
		if author.Choose, err = s.choices(ctx, workspace); err != nil {
			return AuthorView{}, nil, err
		}
	}
	return author, views, nil
}

func (s *Service) choices(ctx context.Context, workspace string) ([]ChoiceView, error) {
	sessions, err := s.ports.Authors.Eligible(ctx, workspace)
	out := make([]ChoiceView, 0, len(sessions))
	for _, a := range sessions {
		out = append(out, ChoiceView{Session: a.Session, Title: a.Title, Agent: a.Agent, Closed: a.Closed, At: a.At})
	}
	return out, err
}

func (s *Service) authorView(ctx context.Context, workspace, path string) (AuthorView, error) {
	ref, err := s.authorOf(ctx, workspace, path)
	if err != nil {
		return AuthorView{}, err
	}
	a, known, err := s.facts(ctx, workspace, ref)
	if err != nil {
		return AuthorView{}, err
	}
	v := AuthorView{State: AuthorKnown, Session: a.Session, Title: a.Title, Closed: a.Closed}
	switch code := mayAsk(factsOf(Thread{Author: ref}, a, known)); code {
	case "":
	case RefuseNoAuthor, RefuseAuthorGone:
		v.State, v.Words = AuthorUnknown, refusalWords[code]
	default:
		v.State, v.Words = AuthorUnavailable, refusalWords[code]
	}
	fix, _, err := s.fixCode(ctx, factsOf(Thread{Author: ref}, a, known), ref.Session, false)
	v.Fix = fixView(fix)
	return v, err
}

// ofDocument also finds the threads of a file that a landing moved: the same file of the repository, when the old path is gone.
func (s *Service) ofDocument(workspace, by, path string) []*live {
	var out, moved []*live
	s.mu.Lock()
	for _, l := range s.spaces[workspace].threads {
		switch t := &l.thread; {
		case t.By != by || t.State != StateOpen && t.State != StateResolved:
		case t.Path == path:
			out = append(out, l)
		case t.Rel != "" && strings.HasSuffix(path, string(filepath.Separator)+t.Rel):
			moved = append(moved, l)
		}
	}
	s.mu.Unlock()
	for _, l := range moved {
		if t := s.snapshot(l); t.follow(path) {
			out = append(out, l)
			s.mu.Lock()
			l.at = path
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	slices.SortFunc(out, func(a, b *live) int {
		if c := a.thread.CreatedAt.Compare(b.thread.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.thread.ID, b.thread.ID)
	})
	return out
}

// follow moves the thread to the path where a person sees it now. It is false for another document.
func (t *Thread) follow(path string) bool {
	if path == t.Path {
		return true
	}
	if t.Rel == "" {
		return false
	}
	if _, err := os.Stat(t.Path); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if repo, rel := repoOf(path); repo != t.Repo || rel != t.Rel {
		return false
	}
	t.Path = path
	return true
}

// repoOf is the same for a file in a worktree and for that file in the main checkout.
func repoOf(path string) (repo, rel string) {
	root, ok := gitrepo.RepoRoot(filepath.Dir(path))
	if !ok {
		return "", ""
	}
	main, ok := gitrepo.PrimaryRoot(root)
	if !ok {
		return "", ""
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", ""
	}
	return main, rel
}

func (s *Service) threadView(ctx context.Context, l *live, by string) (ThreadView, error) {
	t := s.snapshot(l)
	t.remark(s.allBatches(t.Workspace))
	var err error
	if t.Author, err = s.behind(ctx, t); err != nil {
		return ThreadView{}, err
	}
	author, known, err := s.facts(ctx, t.Workspace, t.Author)
	if err != nil {
		return ThreadView{}, err
	}
	s.mu.Lock()
	texts, drawn, seated := maps.Clone(l.texts), maps.Clone(l.html), l.seated
	words := ""
	if l.run != nil {
		words = l.run.text.String()
	}
	s.mu.Unlock()
	fresh := unread(shared(t.Messages), t.Read[by], func(m Message) bool { return m.By == ByPerson })
	v := ThreadView{ID: t.ID, State: t.State, Place: t.Place, Sum: t.Version.Sum, Author: t.Author.Session, Unread: len(fresh), People: t.peopleView(fresh), Count: len(shared(t.Messages)), Live: words}
	fix, _, err := s.fixCode(ctx, factsOf(t, author, known), t.Author.Session, t.edits())
	if err != nil {
		return ThreadView{}, err
	}
	v.Places, v.Check, v.Fix, v.Edit = t.Places, t.check(), fixView(fix), s.editView(l, &t, fix)
	if seated.key == t.seatKey(seated.key.sum) {
		v.Place, v.Places, v.Now = seated.place, seated.places, seated.now
	}
	for _, m := range t.Messages {
		mv := MessageView{ID: m.ID, By: m.By, Text: texts[m.ID], Pictures: m.Pictures, At: m.At, Digest: m.Digest, Note: m.Note, To: m.To}
		if m.By == ByGuest {
			mv.Name, mv.Digest = "@"+m.Handle, ""
		}
		if m.By == ByAgent {
			html, ok := drawn[m.ID]
			if !ok {
				html = docrender.Render([]byte(mv.Text), docrender.Options{Closed: true}).HTML
				s.keepHTML(l, m.ID, mv.Text, html)
			}
			mv.HTML = html
		}
		v.Messages = append(v.Messages, mv)
	}
	a := t.Answer
	if code := mayAsk(factsOf(t, author, known)); code != "" {
		v.Refusal = &RefusalView{Code: code, Words: refusalWords[code]}
	}
	v.Answer = AnswerView{State: a.State, Message: a.Message, Activity: a.Activity, Why: a.Why, Choose: a.Choose, StartedAt: a.StartedAt, ActiveAt: a.ActiveAt, Retry: retries(a.State) && v.Refusal == nil}
	return v, nil
}

func (s *Service) keepHTML(l *live, message, text, html string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.texts[message] == text {
		l.html[message] = html
	}
}

// reads are the folders that a copy may read besides its own. The folder of the thread is not one of them: it keeps what the person wrote only
// for themselves. A question carries its words and the bytes of its pictures.
func (s *Service) reads(t *Thread) []string { return []string{filepath.Dir(t.Path)} }
