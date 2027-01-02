package docthreads

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/plugins/internal/coalesce"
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
	idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// editPattern also keeps an edit apart from a batch of notes, which begins with b_.
	editPattern = regexp.MustCompile(`^e_[A-Za-z0-9_-]{1,64}$`)
	sumPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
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

	// stamps has for each request the number of its document, which grows when somebody changes the document through this module.
	stamps sync.Map
	// numbers are the same numbers by document. pressed are the requests whose button a person pressed a moment ago.
	numbers map[string]*atomic.Uint64
	pressed map[string]bool
	// docs lets one request of a document move at a time. looks joins the looks at one session, and those of one person at one document.
	docs, looks coalesce.Keyed

	// authorMu lets one change of an author run at a time, with its write. No screen waits for it.
	authorMu sync.Mutex
	// calls lets one thread at a time tell its questions to people.
	calls coalesce.Keyed
	// keptMu does the same for the batches of notes and the marks of read documents. The lock of a thread comes before it.
	keptMu sync.Mutex
}

type space struct {
	ready   chan struct{}
	err     error
	threads map[string]*live
	kept    kept
	// where is what the session of each request said last.
	where map[string]Where
	// read has the files in which the passages were looked up last, by person and document.
	read map[string]readMarks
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
	// guestHTML are the answers as guests read them.
	guestHTML map[string]drawnText
	// sides are the texts of an edit that is over.
	sides map[string]sides
	// seated is where its passage stands.
	seated seated
	// run is the try whose words are on the screen, last is the newest one. It can still wait for its copy.
	run, last *run
	// resends says that the questions to its people wait for another try.
	resends bool
}

func newLive(t Thread) *live {
	return &live{thread: t, texts: map[string]string{}, html: map[string]string{}, sides: map[string]sides{}}
}

// run is one try to answer.
type run struct {
	message string
	try     int
	started time.Time
	// asked is when its prompt was built, in nanoseconds: what came later the copy does not know.
	asked int64
	text  strings.Builder
	usd   float64
	// saved is when the words that came so far went to the disk.
	saved time.Time
	halt  sync.Once
	// opened closes when the copy is stored or did not open.
	opened chan struct{}
	done   chan struct{}
}

func New(ports Ports) *Service {
	return &Service{ports: ports, spaces: map[string]*space{}, authors: map[string]foundAuthor{}, numbers: map[string]*atomic.Uint64{}, pressed: map[string]bool{}}
}

// open reads the threads of a workspace once. A failed read is not kept.
func (s *Service) open(ctx context.Context, workspace string) error {
	s.mu.Lock()
	sp := s.spaces[workspace]
	if sp == nil {
		sp = &space{ready: make(chan struct{}), where: map[string]Where{}, read: map[string]readMarks{}}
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
	var own kept
	if err == nil {
		own, err = s.readKept(ctx, workspace, threads)
	}
	s.mu.Lock()
	sp.threads, sp.kept, sp.err = threads, own, err
	if err != nil {
		delete(s.spaces, workspace)
	}
	s.mu.Unlock()
	close(sp.ready)
	if err == nil {
		s.sweep(ctx, workspace)
		s.greet(ctx, workspace)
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
	t.Messages, t.Read, t.Edits = slices.Clone(t.Messages), maps.Clone(t.Read), slices.Clone(t.Edits)
	t.Guests, t.Calls = slices.Clone(t.Guests), slices.Clone(t.Calls)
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
	moved := t.State == StateDeleted || !slices.Equal(l.thread.Calls, t.Calls)
	l.thread = t
	s.mu.Unlock()
	s.tell(ctx, l)
	s.tellGuests(ctx, t)
	if moved && len(t.Calls) > 0 {
		s.sendCalls(l)
	}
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
	if strings.EqualFold(q.Thread, reviewedDir) || strings.EqualFold(q.Thread, heldDir) {
		return errors.New("this thread id is taken")
	}
	if q.Edit != "" && !editPattern.MatchString(q.Edit) {
		return errors.New("edit must be e_ and up to 64 letters, digits, - and _")
	}
	if !sumPattern.MatchString(q.Shown) || !sumPattern.MatchString(q.Digest) {
		return errors.New("shown and digest must be a SHA-256 in hex")
	}
	return q.checkPlaces()
}

func (q Question) checkPlaces() error {
	if q.Whole != "" && (q.Whole != q.Shown || q.CopyPlace == nil) {
		return errors.New("whole is the version in shown, and copyPlace is the passage in it")
	}
	for _, p := range []*Place{q.Place, q.CopyPlace} {
		if p == nil {
			continue
		}
		if err := p.check(); err != nil {
			return err
		}
	}
	return nil
}

func (p Place) check() error {
	if !slices.Contains([]string{kindText, kindTable, kindCode, kindDiagram}, p.Kind) {
		return errors.New("the kind of a place is text, table, code or diagram")
	}
	return nil
}

func checkSum(shown string) error {
	if !sumPattern.MatchString(shown) {
		return errors.New("shown must be a SHA-256 in hex")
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
	if known, err := t.has(q); known || err != nil {
		return err
	}
	if err := s.take(ctx, l, t, q); err != nil {
		s.leave(l)
		return err
	}
	s.start(ctx, l)
	return nil
}

// has says that the message came before. The same id with other words is refused.
func (t *Thread) has(q Question) (bool, error) {
	i := slices.IndexFunc(t.Messages, func(m Message) bool { return m.ID == q.Message })
	if i >= 0 && (t.Messages[i].Digest != q.Digest || t.Messages[i].By != ByPerson) {
		return true, refuse(RefuseChanged)
	}
	return i >= 0, nil
}

// enter finds the thread of the question, with its author.
func (s *Service) enter(ctx context.Context, q Question) (*live, error) {
	l, err := s.join(ctx, q)
	if err != nil {
		return nil, err
	}
	return l, s.adopt(ctx, l)
}

// join finds the thread of a message. A new one stays hidden until it is stored.
func (s *Service) join(ctx context.Context, q Question) (*live, error) {
	if err := s.open(ctx, q.Workspace); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	threads := s.spaces[q.Workspace].threads
	if threads[q.Thread] != nil || q.Place == nil {
		return s.ownLocked(q.Workspace, q.By, q.Thread)
	}
	// A disk of macOS takes both spellings for one folder, so the end of one thread would delete the files of the other.
	for id := range threads {
		if strings.EqualFold(id, q.Thread) {
			return nil, errors.New("this thread id is taken")
		}
	}
	l := newLive(Thread{ID: q.Thread, Workspace: q.Workspace, By: q.By, Path: q.Path, CreatedAt: s.ports.Now().UTC(), Place: q.Place.trimmed()})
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
func (s *Service) take(ctx context.Context, l *live, t Thread, q Question) error {
	people, who, err := s.addressed(ctx, q)
	if err != nil {
		return err
	}
	f, err := s.admit(ctx, &t, q)
	if err != nil {
		return err
	}
	if code := mayAsk(f); code != "" {
		return refuse(code)
	}
	if _, err := s.receive(ctx, l, &t, q); err != nil {
		return err
	}
	t.call(q.Message, who, people, q.copyFor(), s.ports.Now().UTC())
	t.Answer = s.asked(t.Answer, q.Message)
	return s.put(ctx, l, t)
}

// admit finds who stands behind the thread and gives the facts for the rule.
func (s *Service) admit(ctx context.Context, t *Thread, q Question) (askFacts, error) {
	if t.State == "" {
		var err error
		if t.Author, err = s.authorOf(ctx, t.Workspace, t.Path); err != nil {
			return askFacts{}, err
		}
		t.Repo, t.Rel = repoOf(t.Path)
	} else if !t.follow(q.Path) {
		return askFacts{}, refuse(RefuseGone)
	}
	author, known, err := s.facts(ctx, t.Workspace, t.Author)
	if err != nil {
		return askFacts{}, err
	}
	f := factsOf(*t, author, known)
	f.draft, f.text, f.pictures = false, runes(q.Text), len(q.Pictures)
	return f, nil
}

// receive writes the files of a message and adds it to the thread. The caller stores the thread.
func (s *Service) receive(ctx context.Context, l *live, t *Thread, q Question) (path string, err error) {
	now, err := s.current(ctx, t.Workspace, q.Path)
	if err != nil {
		return "", fmt.Errorf("read the document: %w", err)
	}
	changed := now.Sum != q.Shown
	version, shown, have := Version{Sum: q.Shown}, now.Text, true
	if changed {
		shown, have = s.keptText(*t, q)
	}
	if have {
		version.File = versionFile(q.Shown)
		if err := s.saveFile(t, version.File, shown); err != nil {
			return "", err
		}
	}
	if q.Whole != "" && !have {
		return "", refuse(RefuseNoVersion)
	}
	if t.State == "" {
		t.State, t.Version = StateOpen, version
	}
	m := Message{ID: q.Message, By: ByPerson, File: messageFile(q.Message), Version: q.Shown, Digest: q.Digest, Changed: changed, To: q.To}
	return now.Path, s.add(ctx, l, t, q.By, m, q.Text, q.Pictures)
}

// add keeps the words and the pictures of a person and adds the message to the thread. The caller stores the thread.
func (s *Service) add(ctx context.Context, l *live, t *Thread, by string, m Message, text string, pictures []string) error {
	var err error
	if len(pictures) > 0 {
		if m.Pictures, err = s.ports.Pictures.Take(ctx, s.dir(t), pictures); err != nil {
			return err
		}
	}
	if err := s.saveFile(t, m.File, text); err != nil {
		return err
	}
	m.First, m.At = firstLine(text), s.ports.Now().UTC()
	t.Messages = append(t.Messages, m)
	t.see(by, m.ID)
	s.setText(l, m.ID, text)
	return nil
}

// keptText is an older version that the page still shows: the copy for an open field, or the one of a thread of this person on the document. Without it the place of a new passage is
// only its words, and a word that stands twice has no place.
func (s *Service) keptText(own Thread, q Question) (string, bool) {
	from := []Thread{own}
	for _, l := range s.ofDocument(own.Workspace, q.By, q.Path) {
		from = append(from, s.snapshot(l))
	}
	files := []string{s.heldFile(own.Workspace, q.By, q.Shown)}
	for i := range from {
		files = append(files, s.versionPath(&from[i], q.Shown))
	}
	for _, file := range files {
		if text, err := os.ReadFile(file); err == nil {
			return string(text), true
		} else if !errors.Is(err, os.ErrNotExist) {
			s.ports.Log("read a version of a document", err)
		}
	}
	return "", false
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
	t.forget(answerPrefix + message)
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
	if err := s.cancelAll(ctx, l); err != nil {
		return err
	}
	stopped, editing := false, false
	err = s.edit(ctx, l, func(t *Thread) bool {
		// A request can come while the others leave the queue.
		if editing = t.edits(); editing || t.State == StateResolved {
			return false
		}
		stopped = t.resolve(s.ports.Now().UTC())
		return true
	})
	if err == nil && editing {
		return refuse(RefuseEditing)
	}
	if err != nil || !stopped {
		return err
	}
	go s.halt(s.ports.After(ctx), s.snapshot(l).Copy.Thread)
	return nil
}

// cancelAll takes back the requests that the author did not get yet. It refuses while the author has one.
func (s *Service) cancelAll(ctx context.Context, l *live) error {
	t := s.snapshot(l)
	for _, e := range t.Edits {
		if !holdsLine(e.State) {
			continue
		}
		err := s.docs.Alone(docKey(t.Workspace, e.Path), func() error {
			_, e, ok := s.find(t.Workspace, e.ID)
			switch {
			case !ok || !holdsLine(e.State):
				return nil
			case e.State == EditWorking:
				return refuse(RefuseSent)
			}
			return s.recall(ctx, t.Workspace, e.Work)
		})
		if err != nil {
			return err
		}
	}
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

// forget removes an answer. Who saw it last has still seen all that came before it.
func (t *Thread) forget(answer string) {
	at := cameAt(t.Messages, answer)
	t.Messages = slices.DeleteFunc(t.Messages, func(m Message) bool { return m.ID == answer })
	last := Message{}
	for _, m := range t.Messages {
		if m.At.After(last.At) && !m.At.After(at) {
			last = m
		}
	}
	for person, seen := range t.Read {
		if seen == answer {
			t.Read[person] = last.ID
		}
	}
}

func (t *Thread) see(by, message string) bool {
	if !cameAt(t.Messages, message).After(cameAt(t.Messages, t.Read[by])) {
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

// Delete hides the thread at once. Its copy, its files and its key go after that. Work that the author has goes on: only its thread is gone.
func (s *Service) Delete(ctx context.Context, workspace, by, thread string) error {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return err
	}
	if err := s.edit(ctx, l, func(t *Thread) bool { t.State = StateDeleted; return true }); err != nil {
		return err
	}
	go func() {
		ctx := s.ports.After(ctx)
		s.withdraw(ctx, s.snapshot(l))
		s.sweep(ctx, workspace)
	}()
	return nil
}

// withdraw takes the requests of a deleted thread out of the queues, and the next ones of the document go. A check would refuse them too.
func (s *Service) withdraw(ctx context.Context, t Thread) {
	for _, e := range t.Edits {
		if inQueue(e.State) {
			if _, err := s.ports.Turns.Take(ctx, e.Session, e.ID); err != nil && !errors.Is(err, ErrClosed) {
				s.ports.Log("take back a request of a deleted thread", err)
			}
		}
		if holdsLine(e.State) {
			s.advance(ctx, t.Workspace, e.Path)
		}
	}
}

// Author is the session behind a thread of this person.
func (s *Service) Author(ctx context.Context, workspace, by, thread string) (string, error) {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return "", err
	}
	ref, err := s.behind(ctx, s.snapshot(l))
	return ref.Session, err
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
