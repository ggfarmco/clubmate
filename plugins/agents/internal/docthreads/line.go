package docthreads

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
)

// A document has one line of requests, from all threads and all people: the author changes one passage at a time. Nothing stores the line. It
// is read from the threads and the batches.

func docKey(workspace, path string) string { return workspace + "\x00" + path }

// IsBatch tells a batch of notes from an edit.
func IsBatch(id string) bool { return strings.HasPrefix(id, "b_") }

// works are the requests of a workspace that keep says yes to, the oldest first.
func (s *Service) works(workspace string, keep func(Work) bool) []Work {
	var out []Work
	s.mu.Lock()
	if sp := s.spaces[workspace]; sp != nil {
		for _, l := range sp.threads {
			if l.thread.State == StateDeleted {
				continue
			}
			for i := range l.thread.Edits {
				if w := l.thread.Edits[i].Work; keep(w) {
					out = append(out, w)
				}
			}
		}
	}
	s.mu.Unlock()
	for _, w := range s.batches(workspace) {
		if keep(w) {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, func(a, b Work) int { return cmp.Or(a.At.Compare(b.At), strings.Compare(a.ID, b.ID)) })
	return out
}

func (s *Service) line(workspace, path string) []Work {
	return s.works(workspace, func(w Work) bool { return w.Path == path && holdsLine(w.State) })
}

// press remembers that a person pressed a button of this request, until advance gives that to the first request of the line.
func (s *Service) press(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pressed[id] = true
}

func (s *Service) pressedIn(line []Work) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(line, func(w Work) bool { return s.pressed[w.ID] })
}

func (s *Service) unpress(line []Work) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range line {
		delete(s.pressed, w.ID)
	}
}

// advance gives the first request of a document to its author. A press on a later one also starts the queue of the first. It takes the lock of
// the document, so a caller that has it runs advance in the background.
func (s *Service) advance(ctx context.Context, workspace, path string) {
	err := s.docs.Alone(docKey(workspace, path), func() error {
		for {
			line := s.line(workspace, path)
			if len(line) == 0 {
				return nil
			}
			if line[0].State == EditWorking {
				// The author is at work, so a press has nothing to start. It must not start the queue after a later stop.
				s.unpress(line)
				return nil
			}
			given, err := s.hand(ctx, workspace, line[0], s.pressedIn(line))
			if given {
				s.unpress(line)
			}
			if given || err != nil {
				return err
			}
			// The request left the line, and the next one is the first now.
		}
	})
	if err != nil {
		s.ports.Log("give a request to the author of a document", err)
	}
}

// hand is false without an error when the request left the line.
func (s *Service) hand(ctx context.Context, workspace string, w Work, pressed bool) (bool, error) {
	anew := w.State == EditWaiting
	if anew {
		if goes, err := s.replace(ctx, workspace, w.ID); err != nil || !goes {
			return false, err
		}
		if err := s.step(ctx, workspace, w.ID, evHand, ""); err != nil {
			return false, err
		}
		if !s.checked(ctx, workspace, w.ID).OK {
			return false, s.mustLeave(workspace, w.ID)
		}
	}
	r, ok := s.requestOf(workspace, w.ID)
	if !ok {
		return false, s.step(ctx, workspace, w.ID, evRemoved, "")
	}
	r.Pressed, r.Anew = pressed, anew
	err := s.ports.Turns.Give(ctx, w.Session, r)
	e := evRefused
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrClosed):
		e = evClosed
	case errors.Is(err, ErrNoRight):
		e = evNoRight
	}
	if err := s.step(ctx, workspace, w.ID, e, firstLine(err.Error())); err != nil {
		return false, err
	}
	return false, s.mustLeave(workspace, w.ID)
}

// mustLeave ends the loop of advance when a request stays first although it was refused: its new state could not be stored.
func (s *Service) mustLeave(workspace, id string) error {
	if w := s.works(workspace, func(w Work) bool { return w.ID == id }); len(w) == 0 || !holdsLine(w[0].State) {
		return nil
	}
	return errors.New("the request " + id + " keeps its place in the line")
}

// number is the count of changes of one document that went through this module.
func (s *Service) number(workspace, path string) *atomic.Uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := docKey(workspace, path)
	if s.numbers[key] == nil {
		s.numbers[key] = &atomic.Uint64{}
	}
	return s.numbers[key]
}

// goOn takes the requests of a workspace up again after a start of the plugin.
func (s *Service) goOn(ctx context.Context, workspace string) {
	s.settleUndos(ctx, workspace)
	var sessions, paths []string
	for _, w := range s.works(workspace, func(w Work) bool { return holdsLine(w.State) || watched(w.State) }) {
		sessions, paths = append(sessions, w.Session), append(paths, w.Path)
	}
	for _, session := range unique(sessions) {
		s.look(ctx, session)
	}
	for _, path := range unique(paths) {
		s.advance(ctx, workspace, path)
	}
}

func unique(all []string) []string {
	slices.Sort(all)
	return slices.Compact(all)
}
