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
// conversation in words.
func (s *Service) Choose(ctx context.Context, workspace, by, path, thread, session string) error {
	ref := AuthorRef{Session: session, How: HowChosen, At: s.ports.Now().UTC()}
	var l *live
	if thread != "" {
		var err error
		if l, err = s.own(ctx, workspace, by, thread); err != nil {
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
	before, busy := "", false
	err = s.edit(ctx, l, func(t *Thread) bool {
		if _, free := next(t.Answer.State, changeAsk); !free {
			busy = true
			return false
		}
		before = t.Author.Session
		t.give(ref)
		return true
	})
	if err != nil {
		return err
	}
	if busy {
		return refuse(RefuseBusy)
	}
	go s.sweep(s.ports.After(ctx), workspace)
	// The next question about this document would meet the same author.
	if now, err := s.authorOf(ctx, workspace, path); err != nil || now.Session != before {
		return err
	}
	return s.setAuthor(ctx, workspace, path, ref)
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
