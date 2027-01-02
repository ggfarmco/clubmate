package docthreads

import (
	"context"
	"slices"
	"time"

	"clubmate/pkg/docext"
)

const authorFresh = 30 * time.Second

// foundAuthor is the author of one document, kept for a while: the log of each session is behind it.
type foundAuthor struct {
	ref AuthorRef
	at  time.Time
}

// authorOf finds the session that stands behind a document: the one that showed it last, or the one that wrote the file last.
func (s *Service) authorOf(ctx context.Context, workspace, path string) (AuthorRef, error) {
	key := AuthorKey(workspace, path)
	s.mu.Lock()
	kept, ok := s.authors[key]
	written := s.authorWrites
	s.mu.Unlock()
	if ok && s.ports.Now().Sub(kept.at) < authorFresh {
		return kept.ref, nil
	}
	ref, err := s.findAuthor(ctx, workspace, path, key)
	if err != nil {
		return AuthorRef{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.authorWrites == written {
		s.authors[key] = foundAuthor{ref: ref, at: s.ports.Now()}
	}
	return ref, nil
}

func (s *Service) findAuthor(ctx context.Context, workspace, path, key string) (AuthorRef, error) {
	var ref AuthorRef
	if _, err := s.ports.Store.StorageGet(ctx, key, &ref); err != nil {
		return AuthorRef{}, err
	}
	if ref.Session != "" {
		if _, ok, err := s.ports.Authors.Facts(ctx, workspace, ref.Session); err != nil || ok {
			return ref, err
		}
	}
	session, err := s.ports.Authors.Writer(ctx, workspace, path)
	if err != nil || session == "" {
		return AuthorRef{}, err
	}
	return AuthorRef{Session: session, How: HowWrote}, nil
}

// Shown keeps the session that showed a document last.
func (s *Service) Shown(ctx context.Context, d Shown) error {
	if docext.Kind(d.Path) != docext.KindMarkdown || d.Session == "" {
		return nil
	}
	return s.setAuthor(ctx, d.Workspace, d.Path, AuthorRef{Session: d.Session, How: HowPresented, At: d.At})
}

// setAuthor never puts an older word over a newer one: the pass over the old logs runs beside the sessions of today.
func (s *Service) setAuthor(ctx context.Context, workspace, path string, ref AuthorRef) error {
	changed, err := s.writeAuthor(ctx, workspace, path, ref)
	if err == nil && changed {
		s.ports.Changed(ctx, workspace, path)
	}
	return err
}

func (s *Service) writeAuthor(ctx context.Context, workspace, path string, ref AuthorRef) (bool, error) {
	s.authorMu.Lock()
	defer s.authorMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, storeLimit)
	defer cancel()
	key := AuthorKey(workspace, path)
	var kept AuthorRef
	if _, err := s.ports.Store.StorageGet(ctx, key, &kept); err != nil {
		return false, err
	}
	if kept.Session != "" && !ref.At.After(kept.At) {
		return false, nil
	}
	if err := s.ports.Store.StorageSet(ctx, key, ref); err != nil {
		return false, err
	}
	s.mu.Lock()
	delete(s.authors, key)
	s.authorWrites++
	s.mu.Unlock()
	return true, nil
}

// Choose gives a document, or one thread of it, to another session. The copy of the author before goes away, and the new one gets the
// conversation in words. A request that stopped because its author is closed goes on to the new session, so that one has to be open.
func (s *Service) Choose(ctx context.Context, p Press, session string) error {
	workspace, path := p.Workspace, p.Path
	ref := AuthorRef{Session: session, How: HowChosen, At: s.ports.Now().UTC()}
	var l *live
	if p.Thread != "" {
		var err error
		if l, err = s.own(ctx, workspace, p.By, p.Thread); err != nil {
			return err
		}
	}
	author, known, err := s.facts(ctx, workspace, ref)
	if err != nil {
		return err
	}
	if !known || !author.Copies {
		return refuse(RefuseUnavailable)
	}
	if l == nil {
		return s.setAuthor(ctx, workspace, path, ref)
	}
	if err := s.mayTakeOver(ctx, s.snapshot(l), p, session); err != nil {
		return err
	}
	before, busy, sends := "", false, Work{}
	err = s.edit(ctx, l, func(t *Thread) bool {
		if _, free := next(t.Answer.State, changeAsk); !free {
			busy = true
			return false
		}
		before = t.Author.Session
		t.give(ref)
		if e := t.lastEdit(); e != nil && t.State == StateOpen && e.State == EditClosed && e.step(evAgain, "", s.ports.Now().UTC()) {
			e.Session, sends = session, e.Work
		}
		return true
	})
	if err != nil {
		return err
	}
	if busy {
		return refuse(RefuseBusy)
	}
	if sends.ID != "" {
		s.goNow(ctx, workspace, sends.ID, sends.Path)
	}
	go s.sweep(s.ports.After(ctx), workspace)
	// The next question about this document would meet the same author.
	if now, err := s.authorOf(ctx, workspace, path); err != nil || now.Session != before {
		return err
	}
	return s.setAuthor(ctx, workspace, path, ref)
}

// mayTakeOver checks a session that gets the last request of a thread with the thread.
func (s *Service) mayTakeOver(ctx context.Context, t Thread, p Press, session string) error {
	e := t.lastEdit()
	if e == nil || t.State != StateOpen {
		return nil
	}
	author, known, err := s.facts(ctx, t.Workspace, t.Author)
	if err != nil {
		return err
	}
	code, _, err := s.fixCode(ctx, factsOf(t, author, known), t.Author.Session, t.edits())
	if err != nil || !has(s.pressFacts(&t, e, "", code), ActChoose) {
		return err
	}
	to, err := s.recipient(ctx, session)
	if err != nil {
		return err
	}
	if to.Closed {
		return &Refusal{Code: RefuseAuthorClosed, Words: "This session is closed, so it cannot change the document. Choose an open one."}
	}
	if e.State != EditClosed {
		return nil
	}
	return s.ports.Turns.MayWrite(ctx, session, p.Person)
}

// give changes the author. The copy of the one before waits for its removal.
func (t *Thread) give(ref AuthorRef) {
	if t.Copy.Thread != "" {
		t.Left = append(slices.Clone(t.Left), t.Copy)
	}
	t.Author, t.Copy = ref, CopyRef{}
	if t.Answer.Choose {
		t.Answer.Choose, t.Answer.Why = false, ""
	}
}
