package docthreads

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"clubmate/pkg/docrender"
)

// turnsLimit is for one question to the session of the author.
const turnsLimit = 5 * time.Second

var (
	// ErrNoRequest refuses a call about a request that is not with this session.
	ErrNoRequest = errors.New("this session has no document request with this id")
	// ErrReplaced refuses the end of a try when the person began another one.
	ErrReplaced = errors.New("this request was replaced by a later try: do not work on it")
	// ErrNotGiven refuses the end of a request that did not go out yet.
	ErrNotGiven = errors.New("this request is not with you yet: wait for its message")
)

// Ready is what may go to the agent now.
type Ready struct {
	OK bool
	// Text is built now. It is never the text of the press.
	Text string
	// Told are the undone edits that Text names.
	Told []string
	// Stamp is the state of the document at this check.
	Stamp uint64
}

// outcome is how the work on a request ended. Done is the call of the author; else the turn ended.
type outcome struct {
	done, failed, stopped bool
	why, text             string
}

func (t *Thread) edit(id string) *Edit {
	for i := range t.Edits {
		if t.Edits[i].ID == id {
			return &t.Edits[i]
		}
	}
	return nil
}

// find needs no lock. The edit is a copy.
func (s *Service) find(workspace, id string) (*live, Edit, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sp := s.spaces[workspace]; sp != nil {
		for _, l := range sp.threads {
			if e := l.thread.edit(id); e != nil && l.thread.State != StateDeleted {
				return l, *e, true
			}
		}
	}
	return nil, Edit{}, false
}

// update changes the part that an edit and a batch share. A request that is gone is no error.
func (s *Service) update(ctx context.Context, workspace, id string, do func(w *Work) bool) error {
	if IsBatch(id) {
		return s.updateBatch(ctx, workspace, id, do)
	}
	return s.updateEdit(ctx, workspace, id, func(e *Edit) bool { return do(&e.Work) })
}

func (s *Service) updateEdit(ctx context.Context, workspace, id string, do func(e *Edit) bool) error {
	l, _, ok := s.find(workspace, id)
	if !ok {
		return nil
	}
	err := s.edit(ctx, l, func(t *Thread) bool {
		e := t.edit(id)
		return e != nil && do(e)
	})
	if refused := (*Refusal)(nil); errors.As(err, &refused) {
		return nil
	}
	return err
}

// step moves a request by the table. An event that says nothing in its state changes nothing.
func (s *Service) step(ctx context.Context, workspace, id string, e editEvent, why string) error {
	return s.update(ctx, workspace, id, func(w *Work) bool { return w.step(e, why, s.ports.Now().UTC()) })
}

func (w *Work) step(e editEvent, why string, now time.Time) bool {
	to, ok := nextEdit(w.State, e)
	if !ok {
		return false
	}
	w.State, w.Why, w.EndedAt = to, why, time.Time{}
	switch {
	case e == evAgain:
		// It was out of the line, so it does not come back before a request that went on meanwhile.
		w.At = now
	case to == EditWorking:
		w.SentAt = now
	case e == evBack:
		w.SentAt = time.Time{}
	case !holdsLine(to):
		w.EndedAt = now
		if w.SentAt.IsZero() && e >= evOverSaved && e <= evDoneUnread {
			// A short turn can be over before anybody saw the request at the author.
			w.SentAt = now
		}
	}
	return true
}

// requestOf is the request as the queue of the session takes it.
func (s *Service) requestOf(workspace, id string) (Request, bool) {
	if IsBatch(id) {
		return s.requestOfBatch(workspace, id)
	}
	l, e, ok := s.find(workspace, id)
	if !ok {
		return Request{}, false
	}
	t := s.snapshot(l)
	r := Request{ID: id, By: e.By}
	if m := t.message(e.Message); m != nil {
		r.Text = s.textOf(&t, *m)
	}
	for _, sum := range e.Pictures {
		r.Pictures = append(r.Pictures, s.pictureFile(&t, sum))
	}
	return r, true
}

func (t *Thread) message(id string) *Message {
	if i := slices.IndexFunc(t.Messages, func(m Message) bool { return m.ID == id }); i >= 0 {
		return &t.Messages[i]
	}
	return nil
}

// Fix takes a request for a change of a passage and gives it to the author later. The same message with the same digest is taken once.
func (s *Service) Fix(ctx context.Context, q Question) error {
	if err := q.check(); err != nil {
		return err
	}
	if q.Edit == "" {
		return errors.New("edit is the id of the request")
	}
	q.Text = strings.TrimSpace(q.Text)
	l, err := s.enter(ctx, q)
	if err != nil {
		return err
	}
	path, err := s.fix(ctx, l, q)
	if err != nil {
		s.leave(l)
		return err
	}
	if path != "" {
		s.press(q.Edit)
		go s.advance(s.ports.After(ctx), q.Workspace, path)
	}
	return nil
}

// fix gives the path of a request that was taken, and nothing for one that came before.
func (s *Service) fix(ctx context.Context, l *live, q Question) (string, error) {
	seen := s.snapshot(l)
	if seen.State == "" {
		var err error
		if seen.Author, err = s.authorOf(ctx, q.Workspace, q.Path); err != nil {
			return "", err
		}
	}
	// The session is asked before the lock of the thread.
	to, err := s.recipient(ctx, seen.Author.Session)
	if err != nil {
		return "", err
	}
	l.act.Lock()
	defer l.act.Unlock()
	t := s.snapshot(l)
	if known, err := t.has(q); known || err != nil {
		return "", err
	}
	if t.edit(q.Edit) != nil {
		return "", refuse(RefuseChanged)
	}
	f, err := s.admit(ctx, &t, q)
	if err != nil {
		return "", err
	}
	if code := mayFix(f, to.Closed, t.edits()); code != "" {
		return "", refuseFix(code)
	}
	if t.Author.Session != seen.Author.Session {
		return "", refuse(RefuseRecipient)
	}
	if err := s.ports.Turns.MayWrite(ctx, to.Session, q.Person); err != nil {
		return "", err
	}
	path, err := s.receive(ctx, l, &t, q)
	if err != nil {
		return "", err
	}
	if q.Place != nil && seen.State != "" {
		t.stands(q.Shown, *q.Place)
	}
	now := s.ports.Now().UTC()
	for i := range t.Edits {
		// The new request takes the place of one that stopped before the author.
		if e := &t.Edits[i]; e.State == EditOverlap || e.State == EditLost || e.State == EditClosed {
			e.step(evCancel, "", now)
		}
	}
	t.Edits = append(t.Edits, Edit{
		Work:    Work{ID: q.Edit, Session: to.Session, By: q.Person, Path: path, State: EditWaiting, At: now},
		Message: q.Message, Pictures: t.picturesTo(q.Message), Base: t.newest().Sum,
	})
	return path, s.put(ctx, l, t)
}

// recipient is the session that goes on for the author. A session that is gone is answered by the facts of the author.
func (s *Service) recipient(ctx context.Context, session string) (Where, error) {
	if session == "" {
		return Where{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, turnsLimit)
	defer cancel()
	w, err := s.ports.Turns.Where(ctx, session, "")
	if errors.Is(err, ErrClosed) {
		return Where{Session: session, Closed: true}, nil
	}
	return w, err
}

func refuseFix(code string) error {
	r := &Refusal{Code: code}
	if code == RefuseUnavailable {
		r.Words = "Changes are not available for the agent of this author. Ask in its session."
	}
	return r
}

// edits says that a request of this thread still waits for the author or is with them.
func (t *Thread) edits() bool {
	return slices.ContainsFunc(t.Edits, func(e Edit) bool { return holdsLine(e.State) })
}

// newest is where the passage stood last. A change of this thread moved it, so an older place would meet that change.
func (t *Thread) newest() PlaceAt {
	if n := len(t.Places); n > 0 {
		return t.Places[n-1]
	}
	return PlaceAt{Sum: t.Version.Sum, Place: t.Place}
}

// stands keeps a new place of the passage.
func (t *Thread) stands(sum string, place Place) {
	place = place.trimmed().short()
	if last := t.newest(); last.Sum == sum && last.Place == place {
		return
	}
	t.Places = append(slices.Clone(t.Places), PlaceAt{Sum: sum, Place: place})
}

// placeFor is where the passage stands in the version that the person saw, or else in the newest version where it is known.
func (t *Thread) placeFor(sum string) (string, Place) {
	for _, p := range slices.Backward(t.Places) {
		if p.Sum == sum {
			return p.Sum, p.Place
		}
	}
	if n := len(t.Places); n > 0 && sum != t.Version.Sum {
		return t.Places[n-1].Sum, t.Places[n-1].Place
	}
	return t.Version.Sum, t.Place
}

// Giving checks the place of a request and builds its text. Not OK: the prompt leaves the queue, and the request has its reason. A session asks
// before it starts an agent and again right before the request goes out, since a start can take minutes.
func (s *Service) Giving(ctx context.Context, workspace, id string) Ready {
	_, e, ok := s.find(workspace, id)
	path := e.Path
	if IsBatch(id) {
		w := s.works(workspace, func(w Work) bool { return w.ID == id })
		if ok = len(w) > 0; ok {
			path = w[0].Path
		}
	}
	if !ok {
		return Ready{}
	}
	var ready Ready
	_ = s.docs.Alone(docKey(workspace, path), func() error {
		ready = s.checked(ctx, workspace, id)
		return nil
	})
	return ready
}

// Fresh says that no edit, undo, cancel or new place changed the document since the check. It takes no lock, so a session may ask under its own.
func (s *Service) Fresh(id string, stamp uint64) bool {
	n, ok := s.stamps.Load(id)
	return ok && n.(*atomic.Uint64).Load() == stamp
}

// checked needs the lock of the document.
func (s *Service) checked(ctx context.Context, workspace, id string) Ready {
	check, what := s.checkEdit, "request"
	if IsBatch(id) {
		check, what = s.checkBatch, "notes"
	}
	ready, err := check(ctx, workspace, id)
	if err != nil {
		s.ports.Log("check the "+what+" for an author", err)
		if err := s.step(ctx, workspace, id, evRefused, "Clubmate could not prepare the "+what+": "+firstLine(err.Error())); err != nil {
			s.ports.Log("keep why a request did not go out", err)
		}
		return Ready{}
	}
	return ready
}

// reading is a document with its number from before the read: a change that comes meanwhile makes the check old.
type reading struct {
	doc    Text
	number *atomic.Uint64
	stamp  uint64
}

func (s *Service) read(ctx context.Context, workspace, path string) (reading, error) {
	r := reading{number: s.number(workspace, path)}
	r.stamp = r.number.Load()
	var err error
	r.doc, err = s.current(ctx, workspace, path)
	return r, err
}

// ready ends a check that passed. When the file moved, the line of its old path goes on without this request.
func (s *Service) ready(ctx context.Context, workspace string, w Work, now reading, text string, told []string) Ready {
	if now.doc.Path != w.Path {
		go s.advance(s.ports.After(ctx), workspace, w.Path)
		now.number = s.number(workspace, now.doc.Path)
		now.stamp = now.number.Load()
	}
	s.stamps.Store(w.ID, now.number)
	return Ready{OK: true, Text: text, Told: told, Stamp: now.stamp}
}

func (s *Service) checkEdit(ctx context.Context, workspace, id string) (Ready, error) {
	// The queue can have the prompt again before the module heard of it.
	if err := s.step(ctx, workspace, id, evBack, ""); err != nil {
		return Ready{}, err
	}
	l, e, ok := s.find(workspace, id)
	if !ok || e.State != EditHanded {
		return Ready{}, nil
	}
	now, err := s.read(ctx, workspace, e.Path)
	if err != nil {
		return Ready{}, err
	}
	t := s.snapshot(l)
	at, ok := s.locate(&t, e, now.doc.Text)
	if !ok {
		return Ready{}, s.lose(ctx, &t, e, now.doc.Text)
	}
	was, since := s.textBefore(&t, e, now.doc.Text)
	before := Version{Sum: sumOf(was)}
	if since == "" {
		before.Sum = now.doc.Sum
	}
	before.File = versionFile(before.Sum)
	if err := s.saveFile(&t, before.File, was); err != nil {
		return Ready{}, err
	}
	text, told := s.requestOfEdit(ctx, &t, e, now.doc.Path, at)
	if before != e.Before || since != e.Since || now.doc.Path != e.Path {
		err := s.updateEdit(ctx, workspace, id, func(e *Edit) bool {
			e.Before, e.Since, e.Path = before, since, now.doc.Path
			return true
		})
		if err != nil {
			return Ready{}, err
		}
	}
	return s.ready(ctx, workspace, e.Work, now, text, told), nil
}

// textBefore is the Before of a request that goes out now. A try that ended in the middle can have left its change in the file, so the next one
// starts from the text before that: an undo then takes back both. since is the version that tells where the passage is there. When somebody
// changed the place meanwhile, or the person chose another one, Before is the file of now.
func (s *Service) textBefore(t *Thread, e Edit, now string) (text, since string) {
	for old := t.edit(e.Replaces); old != nil; old = t.edit(old.Replaces) {
		if old.After.File == "" {
			// Nobody saw a change of this try.
			continue
		}
		if len(old.Own) == 0 || old.After.Sum != e.Base {
			break
		}
		both, err := s.versionsOf(t, *old)
		if err != nil {
			s.ports.Log("read the version before an earlier try", err)
			break
		}
		if text, ok := restoreLines(both.before, both.after, now, hunksOf(old.Own)); ok {
			return text, old.inBefore().Base
		}
		break
	}
	return now, ""
}

// inBefore is the edit with the version that tells where the passage is in its Before.
func (e Edit) inBefore() Edit {
	e.Base = cmp.Or(e.Since, e.Base)
	return e
}

func (s *Service) locate(t *Thread, e Edit, now string) (span, bool) {
	_, place := t.placeFor(e.Base)
	return s.linesIn(t, e.Base, place, now)
}

// linesIn finds a passage of the version sum in a later text. Without that version the words have to stand there exactly once, and the page must
// have said that they did so before too: else the one that is left can be another passage.
func (s *Service) linesIn(t *Thread, sum string, place Place, now string) (span, bool) {
	base, err := s.readFile(t, versionFile(sum))
	if err != nil {
		if !place.Once {
			return span{}, false
		}
		return linesOf(now, place, false)
	}
	at, ok := linesOf(base, place, true)
	if !ok {
		return span{}, false
	}
	return placeIn(base, now, at)
}

func (s *Service) baseOf(t *Thread, e Edit) (string, span, bool) {
	base, err := s.readFile(t, versionFile(e.Base))
	if err != nil {
		return "", span{}, false
	}
	_, place := t.placeFor(e.Base)
	at, ok := linesOf(base, place, true)
	return base, at, ok
}

// rival is an edit that changed the passage of a request before that went out, with the text after it and the place of the passage there.
type rival struct {
	id, after string
	place     PlaceAt
}

// rivalOf finds the newest edit that changed the passage and whose text stands in the file now. An older one does not count after somebody else
// changed the passage again: the person then needs a new place, and not the words of a request that is long over.
func (s *Service) rivalOf(t *Thread, e Edit, now string) (rival, bool) {
	base, at, ok := s.baseOf(t, e)
	if !ok {
		return rival{}, false
	}
	edits := s.editsOf(t.Workspace, e.Path)
	for i := range slices.Backward(edits) {
		found, text, place := rival{}, base, at
		for _, o := range edits[i:] {
			if o.edit.ID == e.ID || o.edit.After.File == "" || o.edit.State == EditUndone {
				continue
			}
			both, err := s.versionsOf(&o.thread, o.edit)
			if err != nil {
				continue
			}
			if to, ok := crossed(text, place, both.before, both.after); ok {
				text, place = both.after, to
				found = rival{id: o.edit.ID, after: text, place: PlaceAt{Sum: o.edit.After.Sum}}
			}
		}
		if found.id != "" && stands(text, now, place) {
			_, was := t.placeFor(e.Base)
			found.place.Place = placeOf(text, place, was.Kind)
			return found, true
		}
	}
	return rival{}, false
}

// lose stops a request whose passage is gone: another request changed it, or somebody else did. After another request the thread knows what
// stands there now, so the person can ask again under the same passage.
func (s *Service) lose(ctx context.Context, t *Thread, e Edit, now string) error {
	event := evLost
	other, crossed := s.rivalOf(t, e, now)
	if crossed {
		event = evOverlap
		if err := s.saveFile(t, versionFile(other.place.Sum), other.after); err != nil {
			return err
		}
	}
	l, _, ok := s.find(t.Workspace, e.ID)
	if !ok {
		return nil
	}
	return s.edit(ctx, l, func(t *Thread) bool {
		e := t.edit(e.ID)
		if e == nil || !e.step(event, "", s.ports.Now().UTC()) {
			return false
		}
		if e.Rival = other.id; crossed {
			t.stands(other.place.Sum, other.place.Place)
		}
		return true
	})
}

// threadEdit is an edit with the thread that has its files.
type threadEdit struct {
	thread Thread
	edit   Edit
}

// editsOf are all edits of a document, the oldest first.
func (s *Service) editsOf(workspace, path string) []threadEdit {
	s.mu.Lock()
	var out []threadEdit
	if sp := s.spaces[workspace]; sp != nil {
		for _, l := range sp.threads {
			for _, e := range l.thread.Edits {
				if e.Path == path && l.thread.State != StateDeleted {
					out = append(out, threadEdit{l.thread, e})
				}
			}
		}
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b threadEdit) int { return a.edit.At.Compare(b.edit.At) })
	return out
}

// requestOfEdit builds the message to the author, and names the undone edits that it tells of.
func (s *Service) requestOfEdit(ctx context.Context, t *Thread, e Edit, path string, at span) (text string, told []string) {
	_, place := t.placeFor(e.Base)
	f := requestFacts{id: e.ID, path: path, place: place, at: at, repeat: e.Repeat}
	if i := slices.IndexFunc(t.Messages, func(m Message) bool { return m.ID == e.Message }); i >= 0 {
		f.text, f.talk = s.textOf(t, t.Messages[i]), s.talk(t, t.Messages[:i], e.Pictures)
		if len(e.Pictures) > len(t.Messages[i].Pictures) {
			f.pictures = numbersOf(t.Messages[i], e.Pictures)
		}
	}
	f.undone, told = s.undoneFor(ctx, t.Workspace, e.Path, e.Session)
	return requestText(f), told
}

// undoneFor are the changes of a document that a person took back and that the author did not hear of.
func (s *Service) undoneFor(ctx context.Context, workspace, path, session string) (undone []undoneEdit, told []string) {
	for _, o := range s.editsOf(workspace, path) {
		if o.edit.State != EditUndone || o.edit.UndoTold || !s.sameAuthor(ctx, o.edit.Session, session) {
			continue
		}
		both, err := s.readSides(&o.thread, o.edit)
		if err != nil {
			s.ports.Log("read an undone change of a document", err)
			continue
		}
		undone = append(undone, undoneEdit{after: both.after, before: both.before})
		told = append(told, o.edit.ID)
	}
	return undone, told
}

// sameAuthor also knows a session that went on in another one.
func (s *Service) sameAuthor(ctx context.Context, before, now string) bool {
	if before == now {
		return true
	}
	was, err := s.recipient(ctx, before)
	if err != nil {
		s.ports.Log("find the author of a change that was taken back", err)
		return false
	}
	is, err := s.recipient(ctx, now)
	return err == nil && was.Session == is.Session
}

// Look reads where the requests of this session are. It never starts a queue, so a session that cannot start is not asked again and again.
func (s *Service) Look(session string) {
	if len(s.watching(session)) > 0 {
		s.looks.Go(session, func() { s.look(s.ports.Own("follow the requests about a document"), session) })
	}
}

type spaceWork struct {
	workspace string
	Work
}

func (s *Service) watching(session string) []spaceWork {
	s.mu.Lock()
	var spaces []string
	for workspace, sp := range s.spaces {
		if sp.threads != nil {
			spaces = append(spaces, workspace)
		}
	}
	s.mu.Unlock()
	var out []spaceWork
	for _, workspace := range spaces {
		for _, w := range s.works(workspace, func(w Work) bool { return w.Session == session && watched(w.State) }) {
			out = append(out, spaceWork{workspace, w})
		}
	}
	return out
}

func (s *Service) look(ctx context.Context, session string) {
	for _, w := range s.watching(session) {
		err := s.docs.Alone(docKey(w.workspace, w.Path), func() error {
			_, err := s.follow(ctx, w.workspace, w.ID)
			return err
		})
		if err != nil {
			s.ports.Log("follow a request about a document", err)
		}
	}
}

// follow brings a request to where its session has it. It needs the lock of the document.
func (s *Service) follow(ctx context.Context, workspace, id string) (Where, error) {
	was := s.works(workspace, func(w Work) bool { return w.ID == id })
	if len(was) == 0 {
		return Where{}, nil
	}
	w := was[0]
	wctx, cancel := context.WithTimeout(ctx, turnsLimit)
	at, err := s.ports.Turns.Where(wctx, w.Session, id)
	cancel()
	if errors.Is(err, ErrClosed) {
		// The session is gone with its queue. What it did before that is in the file.
		at = Where{Session: w.Session, Closed: true, Place: PlaceRemoved}
		if w.State == EditWorking {
			at.Place = PlaceOver
		}
	} else if err != nil {
		return at, err
	}
	if !watched(w.State) {
		return at, nil
	}
	s.seenAt(ctx, workspace, id, at)
	if at.Session != w.Session {
		if err := s.update(ctx, workspace, id, func(w *Work) bool { w.Session = at.Session; return true }); err != nil {
			return at, err
		}
	}
	if e, ok := eventOf(at); ok {
		err = s.step(ctx, workspace, id, e, firstLine(at.Why))
	} else if at.Place == PlaceOver {
		err = s.end(ctx, workspace, id, outcome{failed: at.Failed, stopped: at.Stopped, why: at.Why, text: at.Words})
	}
	if err == nil && (at.Place == PlaceGoing || at.Place == PlaceOver) {
		err = s.told(ctx, workspace, at.Told)
	}
	s.moveOn(ctx, workspace, w)
	return at, err
}

// moveOn gives the next request of the document to its author when w left the line. The lock of the document is still held here.
func (s *Service) moveOn(ctx context.Context, workspace string, w Work) {
	if now := s.works(workspace, func(o Work) bool { return o.ID == w.ID }); holdsLine(w.State) && (len(now) == 0 || !holdsLine(now[0].State)) {
		go s.advance(s.ports.After(ctx), workspace, w.Path)
	}
}

func (s *Service) told(ctx context.Context, workspace string, ids []string) error {
	for _, id := range ids {
		err := s.updateEdit(ctx, workspace, id, func(e *Edit) bool {
			first := !e.UndoTold
			e.UndoTold = true
			return first
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// seenAt keeps for the screen why a request waits.
func (s *Service) seenAt(ctx context.Context, workspace, id string, at Where) {
	s.mu.Lock()
	where := s.spaces[workspace].where
	was := where[id]
	where[id] = at
	s.mu.Unlock()
	if was.Place == at.Place && was.Waits == at.Waits && was.WaitWords == at.WaitWords && was.Activity == at.Activity {
		return
	}
	if b, ok := s.batch(workspace, id); ok {
		s.tellBatch(ctx, b)
	} else if l, _, ok := s.find(workspace, id); ok {
		s.tell(ctx, l)
	}
}

// Done is the call of the author: the request is complete. The file tells what changed.
func (s *Service) Done(ctx context.Context, workspace, session, id, text string) error {
	if err := s.open(ctx, workspace); err != nil {
		return err
	}
	all := s.works(workspace, func(w Work) bool { return w.ID == id })
	if len(all) == 0 {
		return ErrNoRequest
	}
	return s.docs.Alone(docKey(workspace, all[0].Path), func() error {
		// The call can come before the module heard that the request went out.
		at, err := s.follow(ctx, workspace, id)
		if err != nil {
			return err
		}
		now := s.works(workspace, func(w Work) bool { return w.ID == id })
		if len(now) == 0 || session != now[0].Session && session != at.Session {
			return ErrNoRequest
		}
		w := now[0]
		if !wentOut(w.State) {
			return ErrNotGiven
		}
		if s.replaced(workspace, w) {
			return ErrReplaced
		}
		defer s.moveOn(ctx, workspace, w)
		return s.end(ctx, workspace, id, outcome{done: true, text: s.masked(text)})
	})
}

// replaced says that a later try took the place of this one. A try that the author works on is the one that counts: the later one gives way.
func (s *Service) replaced(workspace string, w Work) bool {
	l, _, ok := s.find(workspace, w.ID)
	if !ok || w.State != EditCancelled && !retriable(w.State) {
		return false
	}
	t := s.snapshot(l)
	return t.gaveWay(w.ID)
}

// gaveWay says that a later try counts instead of this one. When that one is cancelled, this one counts again.
func (t *Thread) gaveWay(id string) bool {
	return slices.ContainsFunc(t.Edits, func(e Edit) bool { return e.Replaces == id && e.State != EditCancelled })
}

func (s *Service) masked(text string) string {
	var b strings.Builder
	w := s.ports.Mask(&b)
	_, err := io.WriteString(w, text)
	if err = errors.Join(err, w.Close()); err != nil {
		s.ports.Log("mask an answer about a document", err)
		return ""
	}
	return b.String()
}

func (s *Service) end(ctx context.Context, workspace, id string, end outcome) error {
	if IsBatch(id) {
		return s.endBatch(ctx, workspace, id, end)
	}
	return s.endEdit(ctx, workspace, id, end)
}

// endEdit reads the file, finds the own change and keeps both with the answer of the author in one write. It needs the lock of the document.
func (s *Service) endEdit(ctx context.Context, workspace, id string, end outcome) error {
	l, e, ok := s.find(workspace, id)
	if !ok {
		return nil
	}
	t := s.snapshot(l)
	r := s.result(ctx, &t, e)
	event := overEvent(end.done, end.failed, end.stopped, r.err == nil, len(r.own.hunks) > 0)
	if _, ok := nextEdit(e.State, event); !ok || errors.Is(r.err, errLaterRequest) && e.State != EditWorking {
		if !end.done || e.State == EditSaved || e.State == EditCancelled || e.State == EditUndone {
			return nil
		}
		// A late call still brings the answer.
		event = -1
	}
	why := firstLine(end.why)
	if r.err != nil && why == "" {
		why = "Clubmate could not read the document: " + firstLine(r.err.Error())
	}
	err := s.edit(ctx, l, func(t *Thread) bool {
		now := s.ports.Now().UTC()
		if e := t.edit(id); event >= 0 && e.step(event, why, now) {
			r.keep(t, e)
		}
		if text := strings.TrimSpace(end.text); text != "" && !end.failed && !end.stopped {
			s.say(l, t, answerMessage(e.Message, 1, text, now), id, text)
		}
		return true
	})
	s.number(workspace, e.Path).Add(1)
	return err
}

// say puts an answer of the author into the thread. It has the name of its request: an answer of the copy to the same message is another one.
func (s *Service) say(l *live, t *Thread, m Message, edit, text string) {
	m.ID, m.File = answerPrefix+edit, messageFile(answerPrefix+edit)
	if err := s.saveFile(t, m.File, text); err != nil {
		s.ports.Log("keep an answer of the author", err)
	}
	t.insert(m)
	s.mu.Lock()
	defer s.mu.Unlock()
	l.texts[m.ID] = text
	delete(l.html, m.ID)
}

// result is what the file says after the work on a request.
type result struct {
	err   error
	after Version
	place Place
	own   ownChange
}

func (r *result) keep(t *Thread, e *Edit) {
	if r.err != nil {
		return
	}
	e.After, e.Own, e.Others, e.Moved = r.after, linesFrom(r.own.hunks), r.own.others, r.own.moved
	if len(r.own.hunks) > 0 || e.Since != "" {
		// Without a change of its own, a later try can still have put back what the earlier one changed.
		t.Places = append(slices.Clone(t.Places), PlaceAt{Sum: r.after.Sum, Place: r.place})
	}
}

var errLaterRequest = errors.New("a later request changed the document")

// laterOf finds the first request that went out after this one. Its changes would stand in After as if they were of this request.
func (s *Service) laterOf(workspace string, e Edit) (Work, bool) {
	if e.SentAt.IsZero() {
		return Work{}, false
	}
	later := s.works(workspace, func(w Work) bool { return w.Path == e.Path && w.ID != e.ID && w.SentAt.After(e.SentAt) })
	if len(later) == 0 {
		return Work{}, false
	}
	return slices.MinFunc(later, func(a, b Work) int { return a.SentAt.Compare(b.SentAt) }), true
}

// textAfter is the file after the work on a request. When nobody could read it then, the next request has it as its Before.
func (s *Service) textAfter(ctx context.Context, workspace string, e Edit) (Text, error) {
	if w, ok := s.laterOf(workspace, e); ok {
		l, next, isEdit := s.find(workspace, w.ID)
		if e.State != EditUnread || !isEdit || next.Before.File == "" {
			return Text{}, errLaterRequest
		}
		t := s.snapshot(l)
		text, err := s.readFile(&t, next.Before.File)
		return Text{Path: e.Path, Sum: next.Before.Sum, Text: text}, err
	}
	ctx, cancel := context.WithTimeout(ctx, versionLimit)
	defer cancel()
	return s.ports.Documents.Exact(ctx, workspace, e.Path)
}

func (s *Service) result(ctx context.Context, t *Thread, e Edit) (r result) {
	now, err := s.textAfter(ctx, t.Workspace, e)
	if err != nil {
		r.err = err
		return r
	}
	before, err := s.readFile(t, e.Before.File)
	if err != nil {
		r.err = err
		return r
	}
	r.after = Version{Sum: now.Sum, File: versionFile(now.Sum)}
	if r.err = s.saveFile(t, r.after.File, now.Text); r.err != nil {
		return r
	}
	e = e.inBefore()
	at, ok := s.locate(t, e, before)
	if !ok {
		r.err = fmt.Errorf("the passage is not in the version before the request")
		return r
	}
	r.own = ownOf(before, now.Text, at)
	_, place := t.placeFor(e.Base)
	r.place = placeOf(now.Text, placeAfter(before, now.Text, at, r.own.hunks), place.Kind)
	return r
}

// sides is an own change as text, and now is what stands there when an undo met a later change. HTML is there only for whole blocks.
type sides struct{ before, after, now, beforeHTML, afterHTML string }

func (s *Service) readSides(t *Thread, e Edit) (sides, error) {
	if len(e.Own) == 0 {
		return sides{}, nil
	}
	both, err := s.versionsOf(t, e)
	if err != nil {
		return sides{}, err
	}
	out := sides{}
	out.before, out.after = sidesOf(both.before, both.after, e.Own)
	if wholeBlocks(both.before, e.Own, func(h Lines) span { return span{h.A0, h.A1} }) {
		out.beforeHTML = docrender.Render([]byte(out.before), docrender.Options{Closed: true}).HTML
	}
	if wholeBlocks(both.after, e.Own, func(h Lines) span { return span{h.B0, h.B1} }) {
		out.afterHTML = docrender.Render([]byte(out.after), docrender.Options{Closed: true}).HTML
	}
	if e.Clash.File != "" {
		now, err := s.readFile(t, e.Clash.File)
		if err != nil {
			return sides{}, err
		}
		out.now = standsNow(both.after, now, e.Own)
	}
	return out, nil
}
