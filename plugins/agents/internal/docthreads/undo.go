package docthreads

import (
	"context"
	"errors"
	"io/fs"
	"os"

	"clubmate/pkg/texts"
)

// undoTries is for a file that changes between the read and the write.
const undoTries = 2

var errNotText = errors.New("the document is not plain UTF-8 text, so Clubmate does not write it")

// Undo takes back a saved change of one passage: its lines become the old ones, and the rest of the file stays byte for byte. When somebody
// changed one of its places since, nothing is written, and the thread shows both texts. sum is the file with the old lines, and it is empty then.
func (s *Service) Undo(ctx context.Context, p Press) (sum string, err error) {
	if err := s.undo(ctx, p); err != nil {
		return "", err
	}
	if _, e, ok := s.find(p.Workspace, p.Edit); ok && e.State == EditUndone && e.Undo != nil {
		return e.Undo.To, nil
	}
	return "", nil
}

func (s *Service) undo(ctx context.Context, p Press) error {
	return s.onEdit(ctx, p, func(l *live, t Thread, e Edit) error {
		if e.State == EditUndone {
			return nil
		}
		if err := s.mayUndo(ctx, p, &t, &e); err != nil {
			return err
		}
		// The client can go away now. The file and the thread have to agree all the same.
		ctx = s.ports.After(ctx)
		if over, err := s.settleUndo(ctx, l, e); over || err != nil {
			return err
		}
		both, err := s.versionsOf(&t, e)
		if err != nil {
			return err
		}
		for range undoTries {
			if over, err := s.undoOnce(ctx, l, e, both); over || err != nil {
				return err
			}
		}
		return errors.New("the document changes at this moment, and nothing was taken back: try again")
	})
}

func (s *Service) mayUndo(ctx context.Context, p Press, t *Thread, e *Edit) error {
	if !has(s.pressFacts(t, e, "", ""), ActUndo) {
		return refuseMoved()
	}
	// A closed author does not matter: no agent takes part. The right of the person does.
	if err := s.ports.Turns.MayWrite(ctx, e.Session, p.Person); err != nil && !errors.Is(err, ErrClosed) {
		return err
	}
	return nil
}

// versionsOf reads a change whole.
func (s *Service) versionsOf(t *Thread, e Edit) (sides, error) {
	before, err := s.readFile(t, e.Before.File)
	if err != nil {
		return sides{}, err
	}
	after, err := s.readFile(t, e.After.File)
	return sides{before: before, after: after}, err
}

// undoOnce is false without an error when the file changed meanwhile.
func (s *Service) undoOnce(ctx context.Context, l *live, e Edit, both sides) (bool, error) {
	workspace := s.snapshot(l).Workspace
	now, err := s.exact(ctx, workspace, e.Path)
	if err != nil {
		return false, err
	}
	if sumOf(now.Text) != now.Sum {
		return false, errNotText
	}
	text, ok := restoreLines(both.before, both.after, now.Text, hunksOf(e.Own))
	if !ok {
		return true, s.clash(ctx, l, e, now)
	}
	to := sumOf(text)
	if err := s.keepUndo(ctx, l, e.ID, &Undo{From: now.Sum, To: to}); err != nil {
		return false, err
	}
	// A request that was checked before this moment is checked again, and that waits for the lock of the document.
	s.number(workspace, e.Path).Add(1)
	wctx, cancel := context.WithTimeout(ctx, versionLimit)
	restored, _, err := s.ports.Documents.Restore(wctx, workspace, e.Path, now.Sum, text)
	cancel()
	if restored && err == nil {
		return true, s.undone(ctx, l, e, both, text)
	}
	// A call that ran out of time can have written the file.
	over, settled := s.settleUndo(ctx, l, mark(e, now.Sum, to))
	if over || settled != nil {
		return over, settled
	}
	return false, err
}

func mark(e Edit, from, to string) Edit {
	e.Undo = &Undo{From: from, To: to}
	return e
}

// current reads a document as it is now, also when a landing moved it.
func (s *Service) current(ctx context.Context, workspace, path string) (Text, error) {
	ctx, cancel := context.WithTimeout(ctx, versionLimit)
	defer cancel()
	return s.ports.Documents.Version(ctx, workspace, path)
}

// exact reads the file of the change and no other: after a landing the same document can stand elsewhere.
func (s *Service) exact(ctx context.Context, workspace, path string) (Text, error) {
	ctx, cancel := context.WithTimeout(ctx, versionLimit)
	defer cancel()
	now, err := s.ports.Documents.Exact(ctx, workspace, path)
	if err != nil {
		if _, gone := os.Stat(path); errors.Is(gone, fs.ErrNotExist) {
			return Text{}, &Refusal{Code: RefuseGone, Words: "The file of this change is not there any more, so nothing was taken back. Clubmate does not write another copy of the document."}
		}
	}
	return now, err
}

// settleUndo finds out how an undo ended that has no end yet: after a crash, or after a call with no answer. It is true when the file has the
// old text.
func (s *Service) settleUndo(ctx context.Context, l *live, e Edit) (bool, error) {
	if e.Undo == nil || e.Undo.Done {
		return false, nil
	}
	t := s.snapshot(l)
	now, err := s.exact(ctx, t.Workspace, e.Path)
	if err != nil {
		return false, err
	}
	if now.Sum != e.Undo.To {
		return false, s.keepUndo(ctx, l, e.ID, nil)
	}
	both, err := s.versionsOf(&t, e)
	if err != nil {
		return false, err
	}
	return true, s.undone(ctx, l, e, both, now.Text)
}

// settleUndos ends the undos that a stop of the plugin cut.
func (s *Service) settleUndos(ctx context.Context, workspace string) {
	for _, w := range s.works(workspace, func(w Work) bool { return w.State == EditSaved }) {
		l, e, ok := s.find(workspace, w.ID)
		if !ok || e.Undo == nil || e.Undo.Done {
			continue
		}
		err := s.docs.Alone(docKey(workspace, e.Path), func() error {
			_, err := s.settleUndo(ctx, l, e)
			return err
		})
		if err != nil {
			s.ports.Log("find out how an undo in a document ended", err)
		}
	}
}

func (s *Service) keepUndo(ctx context.Context, l *live, id string, u *Undo) error {
	return s.edit(ctx, l, func(t *Thread) bool {
		e := t.edit(id)
		if e == nil {
			return false
		}
		e.Undo = u
		return true
	})
}

// clash keeps the file that the undo met, so the thread can show what stands there now.
func (s *Service) clash(ctx context.Context, l *live, e Edit, now Text) error {
	t := s.snapshot(l)
	v := Version{Sum: now.Sum, File: versionFile(now.Sum)}
	if err := s.saveFile(&t, v.File, now.Text); err != nil {
		return err
	}
	return s.edit(ctx, l, func(t *Thread) bool {
		e := t.edit(e.ID)
		if e == nil {
			return false
		}
		e.Clash, e.Undo = v, nil
		return true
	})
}

// undone keeps the end of an undo. text is the file with the old lines.
func (s *Service) undone(ctx context.Context, l *live, e Edit, both sides, text string) error {
	t := s.snapshot(l)
	e = e.inBefore()
	s.takeFromBefore(ctx, t.Workspace, e, both)
	sum := sumOf(text)
	if err := s.saveFile(&t, versionFile(sum), text); err != nil {
		return err
	}
	at, found := s.locate(&t, e, both.before)
	if found {
		at, found = placeIn(both.before, text, at)
	}
	_, place := t.placeFor(e.Base)
	return s.edit(ctx, l, func(t *Thread) bool {
		e := t.edit(e.ID)
		if e == nil || !e.step(evUndone, "", s.ports.Now().UTC()) {
			return false
		}
		from := ""
		if e.Undo != nil {
			from = e.Undo.From
		}
		e.Undo, e.Clash = &Undo{From: from, To: sum, Done: true}, Version{}
		if found {
			t.stands(sum, placeOf(text, at, place.Kind))
		}
		return true
	})
}

// takeFromBefore does the undo also in the Before of each request whose end nobody saw yet. Else the undo would count as a change of its author.
func (s *Service) takeFromBefore(ctx context.Context, workspace string, e Edit, both sides) {
	for _, o := range s.editsOf(workspace, e.Path) {
		if o.edit.ID == e.ID || o.edit.Before.File == "" || o.edit.After.File != "" || o.edit.State != EditUnread && !watched(o.edit.State) {
			continue
		}
		before, err := s.readFile(&o.thread, o.edit.Before.File)
		if err != nil {
			s.ports.Log("read the version before a request", err)
			continue
		}
		text, ok := restoreLines(both.before, both.after, before, hunksOf(e.Own))
		if !ok {
			continue
		}
		v := Version{Sum: sumOf(text), File: versionFile(sumOf(text))}
		if err = s.saveFile(&o.thread, v.File, text); err == nil {
			err = s.updateEdit(ctx, workspace, o.edit.ID, func(e *Edit) bool { e.Before = v; return true })
		}
		if err != nil {
			s.ports.Log("keep the version before a request after an undo", err)
		}
	}
}

func hunksOf(own []Lines) []texts.Hunk {
	out := make([]texts.Hunk, 0, len(own))
	for _, h := range own {
		out = append(out, texts.Hunk(h))
	}
	return out
}
