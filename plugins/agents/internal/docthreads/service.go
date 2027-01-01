package docthreads

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	versionLimit = 5 * time.Second
	lastRunWait  = 15 * time.Second
	stopWait     = 30 * time.Second
	answerPrefix = "a-"
)

var (
	// ErrNoHistory says that the agent has no history of the author or of the copy. A reader wraps it.
	ErrNoHistory = errors.New("the agent has no history of this session")
	// ErrCut says that the process went away before the question went out. A reader wraps it.
	ErrCut = errors.New("the agent stopped")
)

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	sumPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Service holds the threads of the workspaces that somebody opened.
type Service struct {
	ports Ports

	// mu is over memory only, since a screen waits for it.
	mu      sync.Mutex
	spaces  map[string]*space
	authors map[string]foundAuthor
	// authorWrites tells a search that began before the last change of an author.
	authorWrites int

	// authorMu lets one change of an author run at a time, with its write. No screen waits for it.
	authorMu sync.Mutex
}

type space struct {
	ready   chan struct{}
	err     error
	threads map[string]*live
}

// live is a thread in memory.
type live struct {
	// act lets one change of this thread run at a time, with its write. Service.mu comes inside it.
	act sync.Mutex

	thread Thread
	// at is another path that shows this thread: a landing moved the file.
	at string
	// clearing says that its copies are on their way out.
	clearing bool
	texts    map[string]string
	html     map[string]string
	// run is the try whose words are on the screen, last is the newest one. It can still wait for its copy.
	run, last *run
}

// run is one try to answer.
type run struct {
	message string
	try     int
	started time.Time
	text    strings.Builder
	usd     float64
	// saved is when the words that came so far went to the disk.
	saved time.Time
	halt  sync.Once
	// opened closes when the copy is stored or did not open.
	opened chan struct{}
	done   chan struct{}
}

func New(ports Ports) *Service {
	return &Service{ports: ports, spaces: map[string]*space{}, authors: map[string]foundAuthor{}}
}

// open reads the threads of a workspace once. A failed read is not kept.
func (s *Service) open(ctx context.Context, workspace string) error {
	s.mu.Lock()
	sp := s.spaces[workspace]
	if sp == nil {
		sp = &space{ready: make(chan struct{})}
		s.spaces[workspace] = sp
		go s.fill(s.ports.After(ctx), workspace, sp)
	}
	s.mu.Unlock()
	select {
	case <-sp.ready:
		return sp.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) fill(ctx context.Context, workspace string, sp *space) {
	threads, err := s.readAll(ctx, workspace)
	s.mu.Lock()
	sp.threads, sp.err = threads, err
	if err != nil {
		delete(s.spaces, workspace)
	}
	s.mu.Unlock()
	close(sp.ready)
	if err == nil {
		s.sweep(ctx, workspace)
	}
}

// ownLocked finds a thread of this person. Another person's thread looks like none.
func (s *Service) ownLocked(workspace, by, thread string) (*live, error) {
	sp := s.spaces[workspace]
	if sp == nil {
		return nil, refuse(RefuseGone)
	}
	l := sp.threads[thread]
	if l == nil || l.thread.By != by || l.thread.State == StateDeleted {
		return nil, refuse(RefuseGone)
	}
	return l, nil
}

func (s *Service) own(ctx context.Context, workspace, by, thread string) (*live, error) {
	if err := s.open(ctx, workspace); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ownLocked(workspace, by, thread)
}

func (s *Service) snapshot(l *live) Thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := l.thread
	t.Messages, t.Read = slices.Clone(t.Messages), maps.Clone(t.Read)
	return t
}

// edit changes a thread and stores it before anyone sees it. do is false when there is nothing to change.
func (s *Service) edit(ctx context.Context, l *live, do func(t *Thread) bool) error {
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	if t.State == StateDeleted {
		return refuse(RefuseGone)
	}
	if !do(&t) {
		return nil
	}
	return s.put(ctx, l, t)
}

// put needs l.act.
func (s *Service) put(ctx context.Context, l *live, t Thread) error {
	if err := s.save(ctx, t); err != nil {
		return err
	}
	s.mu.Lock()
	l.thread = t
	s.mu.Unlock()
	s.tell(ctx, l)
	return nil
}

// tell draws the thread again on each page that shows it.
func (s *Service) tell(ctx context.Context, l *live) {
	s.mu.Lock()
	workspace, path, at := l.thread.Workspace, l.thread.Path, l.at
	s.mu.Unlock()
	s.ports.Changed(ctx, workspace, path)
	if at != "" && at != path {
		s.ports.Changed(ctx, workspace, at)
	}
}

func (q Question) check() error {
	if !idPattern.MatchString(q.Thread) || !idPattern.MatchString(q.Message) {
		return errors.New("thread and message must be ids of up to 64 letters, digits, - and _")
	}
	if !sumPattern.MatchString(q.Shown) || !sumPattern.MatchString(q.Digest) {
		return errors.New("shown and digest must be a SHA-256 in hex")
	}
	if q.Place != nil && !slices.Contains([]string{"text", "table", "code", "diagram"}, q.Place.Kind) {
		return errors.New("the kind of a place is text, table, code or diagram")
	}
	return nil
}

// Ask takes a question and answers later. The same message with the same digest is taken once.
func (s *Service) Ask(ctx context.Context, q Question) error {
	if err := q.check(); err != nil {
		return err
	}
	q.Text = strings.TrimSpace(q.Text)
	l, err := s.enter(ctx, q)
	if err != nil {
		return err
	}
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	if i := slices.IndexFunc(t.Messages, func(m Message) bool { return m.ID == q.Message }); i >= 0 {
		if t.Messages[i].Digest != q.Digest {
			return refuse(RefuseChanged)
		}
		return nil
	}
	if err := s.take(ctx, l, t, q); err != nil {
		s.leave(l)
		return err
	}
	s.start(ctx, l)
	return nil
}

// enter finds the thread of the question. A new one stays hidden until it is stored.
func (s *Service) enter(ctx context.Context, q Question) (*live, error) {
	if err := s.open(ctx, q.Workspace); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	threads := s.spaces[q.Workspace].threads
	if threads[q.Thread] != nil || q.Place == nil {
		return s.ownLocked(q.Workspace, q.By, q.Thread)
	}
	l := &live{texts: map[string]string{}, html: map[string]string{}}
	l.thread = Thread{ID: q.Thread, Workspace: q.Workspace, By: q.By, Path: q.Path, CreatedAt: s.ports.Now().UTC(), Place: q.Place.trimmed()}
	threads[q.Thread] = l
	return l, nil
}

// leave takes back a new thread that was not stored.
func (s *Service) leave(l *live) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.thread.State == "" {
		delete(s.spaces[l.thread.Workspace].threads, l.thread.ID)
	}
}

// take checks the question, then writes its files, then the key. It needs l.act.
func (s *Service) take(ctx context.Context, l *live, t Thread, q Question) (err error) {
	if t.State == "" {
		if t.Author, err = s.authorOf(ctx, t.Workspace, t.Path); err != nil {
			return err
		}
		t.Repo, t.Rel = repoOf(t.Path)
	} else if !t.follow(q.Path) {
		return refuse(RefuseGone)
	}
	author, known, err := s.facts(ctx, t.Workspace, t.Author)
	if err != nil {
		return err
	}
	f := factsOf(t, author, known)
	f.draft, f.text, f.pictures = false, utf8.RuneCountInString(q.Text), len(q.Pictures)
	if code := mayAsk(f); code != "" {
		return refuse(code)
	}
	vctx, cancel := context.WithTimeout(ctx, versionLimit)
	sum, text, err := s.ports.Documents.Version(vctx, t.Workspace, q.Path)
	cancel()
	if err != nil {
		return fmt.Errorf("read the document: %w", err)
	}
	changed := sum != q.Shown
	version := Version{Sum: q.Shown}
	if !changed {
		version.File = versionFile(sum)
		if err := s.saveFile(&t, version.File, text); err != nil {
			return err
		}
	}
	if t.State == "" {
		t.State, t.Version = StateOpen, version
	}
	m := Message{ID: q.Message, By: ByPerson, File: messageFile(q.Message), First: firstLine(q.Text), At: s.ports.Now().UTC(), Version: q.Shown, Digest: q.Digest, Changed: changed}
	if len(q.Pictures) > 0 {
		if m.Pictures, err = s.ports.Pictures.Take(ctx, s.dir(&t), q.Pictures); err != nil {
			return err
		}
	}
	if err := s.saveFile(&t, m.File, q.Text); err != nil {
		return err
	}
	t.Messages = append(t.Messages, m)
	t.see(q.By, m.ID)
	t.Answer = s.asked(t.Answer, q.Message)
	s.mu.Lock()
	l.texts[m.ID] = q.Text
	s.mu.Unlock()
	return s.put(ctx, l, t)
}

func (s *Service) asked(last Answer, message string) Answer {
	now := s.ports.Now().UTC()
	return Answer{Message: message, Try: last.Try + 1, State: AnswerAsked, StartedAt: now, ActiveAt: now}
}

func (s *Service) facts(ctx context.Context, workspace string, ref AuthorRef) (Author, bool, error) {
	if ref.Session == "" {
		return Author{}, false, nil
	}
	return s.ports.Authors.Facts(ctx, workspace, ref.Session)
}

// start runs the try that the thread waits for. It needs l.act, so the tries stand in the order of their questions.
func (s *Service) start(ctx context.Context, l *live) {
	s.mu.Lock()
	a, last := l.thread.Answer, l.last
	r := &run{message: a.Message, try: a.Try, started: a.StartedAt, opened: make(chan struct{}), done: make(chan struct{})}
	l.last = r
	s.mu.Unlock()
	go s.answer(s.ports.After(ctx), l, r, last)
}

// Retry asks the last question again after an answer that did not come to its end.
func (s *Service) Retry(ctx context.Context, workspace, by, path, thread, message string) error {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	if t.Answer.Message != message || !t.follow(path) {
		return refuse(RefuseGone)
	}
	author, known, err := s.facts(ctx, workspace, t.Author)
	if err != nil {
		return err
	}
	if code := mayAsk(factsOf(t, author, known)); code != "" {
		return refuse(code)
	}
	if !retries(t.Answer.State) {
		return refuse(RefuseGone)
	}
	t.Answer = s.asked(t.Answer, message)
	t.Messages = slices.DeleteFunc(t.Messages, func(m Message) bool { return m.Answers == message })
	for person, seen := range t.Read {
		if seen == answerPrefix+message {
			t.Read[person] = message
		}
	}
	if err := s.put(ctx, l, t); err != nil {
		return err
	}
	s.start(ctx, l)
	return nil
}

// Stop ends the answer to this message. An older message changes nothing.
func (s *Service) Stop(ctx context.Context, workspace, by, thread, message string) error {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	stopped := false
	err = s.edit(ctx, l, func(t *Thread) bool {
		stopped = t.Answer.Message == message && t.stop(s.ports.Now().UTC())
		return stopped
	})
	if err != nil || !stopped {
		return err
	}
	go s.halt(s.ports.After(ctx), s.snapshot(l).Copy.Thread)
	return nil
}

func (t *Thread) stop(now time.Time) bool {
	to, ok := next(t.Answer.State, changeStop)
	if ok {
		t.Answer.State, t.Answer.EndedAt, t.Answer.Activity = to, now, ""
	}
	return ok
}

// Resolve closes the conversation and keeps its copy, so that Reopen goes on with the memory. An answer that runs stops first.
func (s *Service) Resolve(ctx context.Context, workspace, by, thread string) error {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	stopped := false
	err = s.edit(ctx, l, func(t *Thread) bool {
		if t.State == StateResolved {
			return false
		}
		stopped = t.stop(s.ports.Now().UTC())
		t.State = StateResolved
		return true
	})
	if err != nil || !stopped {
		return err
	}
	go s.halt(s.ports.After(ctx), s.snapshot(l).Copy.Thread)
	return nil
}

func (s *Service) Reopen(ctx context.Context, workspace, by, thread string) error {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	return s.edit(ctx, l, func(t *Thread) bool {
		closed := t.State == StateResolved
		t.State = StateOpen
		return closed
	})
}

// Seen keeps the last message that the person saw. It never goes back, and a message that a retry replaced changes nothing.
func (s *Service) Seen(ctx context.Context, workspace, by, thread, message string) error {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	return s.edit(ctx, l, func(t *Thread) bool { return t.see(by, message) })
}

func (t *Thread) see(by, message string) bool {
	at := func(id string) int { return slices.IndexFunc(t.Messages, func(m Message) bool { return m.ID == id }) }
	if at(message) <= at(t.Read[by]) {
		return false
	}
	if t.Read == nil {
		t.Read = map[string]string{}
	}
	t.Read[by] = message
	return true
}

func (s *Service) halt(ctx context.Context, thread string) {
	if thread == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, stopWait)
	defer cancel()
	if err := s.ports.Reader.Stop(ctx, thread); err != nil {
		s.ports.Log("stop an answer in a document", err)
	}
}

// Delete hides the thread at once. Its copy, its files and its key go after that.
func (s *Service) Delete(ctx context.Context, workspace, by, thread string) error {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	if err := s.edit(ctx, l, func(t *Thread) bool { t.State = StateDeleted; return true }); err != nil {
		return err
	}
	go s.sweep(s.ports.After(ctx), workspace)
	return nil
}

// Author is the session behind a thread of this person.
func (s *Service) Author(ctx context.Context, workspace, by, thread string) (string, error) {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return "", err
	}
	return s.snapshot(l).Author.Session, nil
}

// Warm starts the process for the questions of a document. It makes no copy and spends no token.
func (s *Service) Warm(ctx context.Context, workspace, path string) error {
	ref, err := s.authorOf(ctx, workspace, path)
	if err != nil {
		return err
	}
	author, known, err := s.facts(ctx, workspace, ref)
	if err != nil || !known || !author.Copies {
		return err
	}
	go func() {
		ctx := s.ports.After(ctx)
		if err := s.ports.Reader.Warm(ctx, workspace, author.Agent); err != nil {
			s.ports.Log("start the reader of document questions", err)
			return
		}
		// A delete that could not reach the agent before can reach it now.
		s.sweep(ctx, workspace)
	}()
	return nil
}
