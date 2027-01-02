package docthreads

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"clubmate/pkg/docrender"
)

// Press is a press of a person on a button of an edit. Person is By as the queue of a session names it, and Path is the document on the screen.
type Press struct {
	Workspace, By, Person, Path, Thread, Edit string
}

const wordsMoved = "This request is not as it was on the screen. Look at it again."

// refuseMoved refuses a button that the edit does not have any more.
func refuseMoved() error { return &Refusal{Code: RefuseGone, Words: wordsMoved} }

// onEdit finds the edit of a press and runs do while no other request of its document moves.
func (s *Service) onEdit(ctx context.Context, p Press, do func(l *live, t Thread, e Edit) error) error {
	l, err := s.own(ctx, p.Workspace, p.By, p.Thread)
	if err != nil {
		return err
	}
	t := s.snapshot(l)
	e := t.edit(p.Edit)
	if e == nil {
		return refuse(RefuseGone)
	}
	return s.docs.Alone(docKey(p.Workspace, e.Path), func() error {
		t := s.snapshot(l)
		e := t.edit(p.Edit)
		if e == nil || t.State == StateDeleted {
			return refuse(RefuseGone)
		}
		return do(l, t, *e)
	})
}

// pressFacts are the facts for the buttons of an edit. fix is what another request would get.
func (s *Service) pressFacts(t *Thread, e *Edit, waits, fix string) pressFacts {
	f := factsOfEdit(t, e)
	f.waits, f.fix = waits, fix
	switch e.State {
	case EditUnread:
		w, later := s.laterOf(t.Workspace, *e)
		_, next, isEdit := s.find(t.Workspace, w.ID)
		f.readable = !later || isEdit && next.Before.File != ""
	case EditLost:
		_, err := os.Stat(s.versionPath(t, e.Base))
		f.kept = err == nil
	}
	return f
}

func has(f pressFacts, act string) bool { return slices.Contains(pressesOf(f), act) }

// fixCode is what a request to the session would get now.
func (s *Service) fixCode(ctx context.Context, f askFacts, session string, editing bool) (string, Where, error) {
	to := Where{}
	if f.author {
		var err error
		if to, err = s.recipient(ctx, session); err != nil {
			return "", to, err
		}
	}
	return mayFix(f, to.Closed, editing), to, nil
}

// Cancel takes back a request that the author did not get.
func (s *Service) Cancel(ctx context.Context, p Press) error {
	return s.onEdit(ctx, p, func(_ *live, t Thread, e Edit) error {
		switch {
		case e.State == EditCancelled:
			return nil
		case e.State == EditWorking:
			return refuse(RefuseSent)
		case !has(s.pressFacts(&t, &e, "", ""), ActCancel):
			return refuseMoved()
		}
		return s.recall(ctx, p.Workspace, e.Work)
	})
}

// recall takes a request out of the line. It needs the lock of the document.
func (s *Service) recall(ctx context.Context, workspace string, w Work) error {
	if inQueue(w.State) {
		if err := s.takeBack(ctx, w); err != nil {
			return err
		}
	}
	s.number(workspace, w.Path).Add(1)
	defer s.moveOn(ctx, workspace, w)
	return s.step(ctx, workspace, w.ID, evCancel, "")
}

// Accept is Looks good: the person saw the change, and the conversation closes. It approves no document and marks nothing as read.
func (s *Service) Accept(ctx context.Context, p Press) error {
	l, err := s.own(ctx, p.Workspace, p.By, p.Thread)
	if err != nil {
		return err
	}
	stopped, refused := false, error(nil)
	err = s.edit(ctx, l, func(t *Thread) bool {
		e := t.edit(p.Edit)
		if e == nil || e.Accepted.IsZero() && !has(factsOfEdit(t, e), ActAccept) {
			refused = refuseMoved()
			return false
		}
		if !e.Accepted.IsZero() {
			return false
		}
		stopped = t.resolve(s.ports.Now().UTC())
		return true
	})
	if err = errors.Join(err, refused); err != nil || !stopped {
		return err
	}
	go s.halt(s.ports.After(ctx), s.snapshot(l).Copy.Thread)
	return nil
}

// RetryEdit sends a request once more, as a new one that takes the place of the old. After work that is over and that nobody could read it only
// reads the file.
func (s *Service) RetryEdit(ctx context.Context, p Press, next, shown string) error {
	return s.onEdit(ctx, p, func(l *live, t Thread, e Edit) error {
		if known := t.edit(next); known != nil {
			if known.Replaces != e.ID {
				return refuse(RefuseChanged)
			}
			return nil
		}
		author, known, err := s.facts(ctx, t.Workspace, t.Author)
		if err != nil {
			return err
		}
		code, to, err := s.fixCode(ctx, factsOf(t, author, known), t.Author.Session, t.edits())
		if err != nil {
			return err
		}
		switch f := s.pressFacts(&t, &e, "", code); {
		case has(f, ActRetry) && e.State == EditUnread:
			return s.readAgain(ctx, l, &t, e)
		case has(f, ActRetry), has(f, ActAgain):
		case code != "" && retriable(e.State):
			return refuseFix(code)
		default:
			return refuseMoved()
		}
		if !editPattern.MatchString(next) || !sumPattern.MatchString(shown) {
			return errors.New("next must be e_ and up to 64 letters, digits, - and _, and shown a SHA-256 in hex")
		}
		if err := s.ports.Turns.MayWrite(ctx, to.Session, p.Person); err != nil {
			return err
		}
		return s.tryAgain(ctx, l, p, e, Edit{
			Work:     Work{ID: next, Session: to.Session, By: p.Person, State: EditWaiting},
			Replaces: e.ID, Repeat: e.State == EditUnsure || !e.SentAt.IsZero(),
		})
	})
}

// tryAgain keeps the new try. The old one leaves the queue when the new one is on its way: see replace.
func (s *Service) tryAgain(ctx context.Context, l *live, p Press, old, next Edit) error {
	now, err := s.documentOf(ctx, l, p)
	if err != nil {
		return err
	}
	left := s.leftBy(ctx, l, old)
	var refused error
	err = s.edit(ctx, l, func(t *Thread) bool {
		e := t.edit(old.ID)
		if _, free := askable(t); e == nil || e.State != old.State || t.edits() || !free || !factsOfEdit(t, e).last || t.State != StateOpen {
			refused = refuseMoved()
			return false
		}
		t.follow(p.Path)
		if left != nil {
			left.keep(t, e)
		}
		next.Path, next.At, next.Message, next.Base = now.Path, s.ports.Now().UTC(), e.Message, t.newest().Sum
		next.Pictures = t.picturesTo(e.Message)
		t.Edits = append(t.Edits, next)
		return true
	})
	if err = errors.Join(err, refused); err != nil {
		return err
	}
	s.goNow(ctx, p.Workspace, next.ID, next.Path)
	return nil
}

// leftBy is the change that a try made although nobody saw its end. It is nil when there is none, or when it cannot be told from later work.
func (s *Service) leftBy(ctx context.Context, l *live, old Edit) *result {
	if old.SentAt.IsZero() && old.State == EditUnsure {
		old.SentAt = old.At
	}
	if old.After.File != "" || old.Before.File == "" || old.SentAt.IsZero() {
		return nil
	}
	t := s.snapshot(l)
	r := s.result(ctx, &t, old)
	if r.err != nil {
		s.ports.Log("look for the change of an earlier try", r.err)
		return nil
	}
	if len(r.own.hunks) == 0 {
		return nil
	}
	return &r
}

func askable(t *Thread) (string, bool) { return next(t.Answer.State, changeAsk) }

// goNow starts the line of a document for a request that a person pressed.
func (s *Service) goNow(ctx context.Context, workspace, id, path string) {
	s.press(id)
	go s.advance(s.ports.After(ctx), workspace, path)
}

// documentOf reads the document that the person has on the screen, which has to be the one of the thread.
func (s *Service) documentOf(ctx context.Context, l *live, p Press) (Text, error) {
	if t := s.snapshot(l); !t.follow(p.Path) {
		return Text{}, refuse(RefuseGone)
	}
	return s.current(ctx, p.Workspace, p.Path)
}

// readAgain looks at the file of a request that is over. It sends nothing.
func (s *Service) readAgain(ctx context.Context, l *live, t *Thread, e Edit) error {
	r := s.result(ctx, t, e)
	if r.err != nil {
		return r.err
	}
	event := evReadSame
	if len(r.own.hunks) > 0 {
		event = evRead
	}
	return s.edit(ctx, l, func(t *Thread) bool {
		e := t.edit(e.ID)
		if e == nil || !e.step(event, "", s.ports.Now().UTC()) {
			return false
		}
		r.keep(t, e)
		return true
	})
}

// replace takes the try before this one out of the queue. It is false when that one is with the author after all: then it goes on, and this one
// leaves. A crash between the two writes leaves this one in the line, and both steps are done again. A try with a change keeps its end, so the
// thread has it again when this one is cancelled.
func (s *Service) replace(ctx context.Context, workspace, id string) (bool, error) {
	_, e, ok := s.find(workspace, id)
	if !ok || e.Replaces == "" {
		return true, nil
	}
	_, old, ok := s.find(workspace, e.Replaces)
	if !ok || old.State == EditCancelled {
		return true, nil
	}
	if retriable(old.State) {
		took, err := s.ports.Turns.Take(ctx, old.Session, old.ID)
		if err != nil && !errors.Is(err, ErrClosed) {
			return false, err
		}
		switch {
		case !took && err == nil:
		case old.State != EditUnsure:
			return true, nil
		case len(old.Own) > 0:
			return true, s.step(ctx, workspace, old.ID, evStopped, "")
		default:
			return true, s.step(ctx, workspace, old.ID, evCancel, "")
		}
	}
	return false, s.step(ctx, workspace, id, evCancel, "")
}

// Replace gives a request whose passage is gone another one, and sends it on.
func (s *Service) Replace(ctx context.Context, p Press, place Place, shown string) error {
	if err := errors.Join(place.check(), checkSum(shown)); err != nil {
		return err
	}
	return s.onEdit(ctx, p, func(l *live, t Thread, e Edit) error {
		switch last := t.newest(); {
		case holdsLine(e.State) && last.Sum == shown && last.Place == place.trimmed().short():
			return nil
		case holdsLine(e.State):
			return refuse(RefuseSent)
		case !has(s.pressFacts(&t, &e, "", ""), ActPlace):
			return refuseMoved()
		}
		to, err := s.recipient(ctx, t.Author.Session)
		if err != nil {
			return err
		}
		now, err := s.documentOf(ctx, l, p)
		if err != nil {
			return err
		}
		if now.Sum == shown {
			if err := s.saveFile(&t, versionFile(now.Sum), now.Text); err != nil {
				return err
			}
		}
		err = s.edit(ctx, l, func(t *Thread) bool {
			e := t.edit(p.Edit)
			if e == nil || !e.step(evAgain, "", s.ports.Now().UTC()) {
				return false
			}
			t.follow(p.Path)
			t.stands(shown, place)
			e.Base, e.Path, e.Session, e.Rival = t.newest().Sum, now.Path, to.Session, ""
			return true
		})
		if err != nil {
			return err
		}
		s.number(p.Workspace, now.Path).Add(1)
		s.goNow(ctx, p.Workspace, e.ID, now.Path)
		return nil
	})
}

// Original is the version in which the passage was found, as a page. A request that lost its passage shows it there.
func (s *Service) Original(ctx context.Context, workspace, by, thread string) (html, sum string, err error) {
	l, err := s.own(ctx, workspace, by, thread)
	if err != nil {
		return "", "", err
	}
	t := s.snapshot(l)
	sum = t.Version.Sum
	if e := t.lastEdit(); e != nil && e.State == EditLost {
		sum = e.Base
	}
	text, err := s.readFile(&t, versionFile(sum))
	if errors.Is(err, os.ErrNotExist) {
		return "", "", &Refusal{Code: RefuseGone, Words: "Clubmate has no copy of that version: the file had changed before the question came."}
	}
	if err != nil {
		return "", "", err
	}
	return docrender.Render([]byte(text), docrender.Options{Closed: true}).HTML, sum, nil
}

// resolve closes the conversation. A change that waits for a look is seen with it. It says if an answer has to stop.
func (t *Thread) resolve(now time.Time) bool {
	stopped := t.stop(now)
	if t.check() {
		t.lastEdit().Accepted = now
	}
	t.State = StateResolved
	t.closeCalls()
	return stopped
}
