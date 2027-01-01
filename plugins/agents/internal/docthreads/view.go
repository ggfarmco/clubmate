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
	Live     string        `json:"-"`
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
	choose := author.State != AuthorKnown
	var views []ThreadView
	for _, l := range s.ofDocument(workspace, by, path) {
		v, err := s.threadView(ctx, l, by)
		if err != nil {
			return AuthorView{}, nil, err
		}
		choose = choose || v.Answer.Choose || v.Refusal != nil && needsChoice(v.Refusal.Code)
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
	return v, nil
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
	author, known, err := s.facts(ctx, t.Workspace, t.Author)
	if err != nil {
		return ThreadView{}, err
	}
	s.mu.Lock()
	texts, drawn := maps.Clone(l.texts), maps.Clone(l.html)
	words := ""
	if l.run != nil {
		words = l.run.text.String()
	}
	s.mu.Unlock()
	v := ThreadView{ID: t.ID, State: t.State, Place: t.Place, Sum: t.Version.Sum, Author: t.Author.Session, Unread: unread(t.Messages, t.Read[by]), Count: len(t.Messages), Live: words}
	for _, m := range t.Messages {
		mv := MessageView{ID: m.ID, By: m.By, Text: texts[m.ID], Pictures: m.Pictures, At: m.At, Digest: m.Digest}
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

// reads are the folders that a copy may read besides its own.
func (s *Service) reads(t *Thread) []string { return []string{filepath.Dir(t.Path), s.dir(t)} }
