package docthreads

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const haltAgain = 5 * time.Second

// Start takes the threads back after a start of the plugin: it ends the answers that were cut, finishes the deletes that did not reach the
// agent, and then looks for the authors of older documents. Nobody waits for it.
func (s *Service) Start(ctx context.Context) {
	workspaces, err := s.workspaces(ctx)
	if err != nil {
		s.ports.Log("list the document threads", err)
	}
	for _, workspace := range workspaces {
		if s.quits() {
			return
		}
		if s.ports.Gone(ctx, workspace) {
			s.ForgetWorkspace(ctx, workspace)
			continue
		}
		if err := s.open(ctx, workspace); err != nil {
			s.ports.Log("read the document threads", err)
			continue
		}
		s.goOn(ctx, workspace)
	}
	if err := s.backfill(ctx); err != nil {
		s.ports.Log("find the authors of older documents", err)
	}
}

func (s *Service) quits() bool {
	select {
	case <-s.ports.Quit:
		return true
	default:
		return false
	}
}

// workspaces are those with a thread, a batch or a read document, with a spend, or with a folder that a crash left.
func (s *Service) workspaces(ctx context.Context) ([]string, error) {
	out, err := s.ports.Spend.Workspaces(ctx)
	if err != nil {
		return nil, err
	}
	for _, prefix := range []string{threadPrefix, batchPrefix, reviewedPrefix} {
		keys, err := s.ports.Store.StorageList(ctx, prefix)
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			workspace, _, _ := strings.Cut(strings.TrimPrefix(key, prefix), "/")
			out = append(out, workspace)
		}
	}
	dirs, err := os.ReadDir(s.ports.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, d := range dirs {
		out = append(out, d.Name())
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// dropStray removes the folders of questions that were never stored. No question comes before the threads are read.
func (s *Service) dropStray(workspace string, threads map[string]*live) {
	dir := filepath.Join(s.ports.Dir, workspace)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if threads[e.Name()] == nil && e.Name() != reviewedDir && e.Name() != heldDir {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				s.ports.Log("remove the folder of a document thread", err)
			}
		}
	}
}

// ForgetWorkspace deletes all threads of a workspace that is gone, with their copies and what those spent, and the authors of its documents.
func (s *Service) ForgetWorkspace(ctx context.Context, workspace string) {
	if err := s.open(ctx, workspace); err != nil {
		s.ports.Log("read the threads of a deleted workspace", err)
		return
	}
	s.mu.Lock()
	var all []*live
	for _, l := range s.spaces[workspace].threads {
		all = append(all, l)
	}
	for key := range s.authors {
		if strings.HasPrefix(key, authorPrefix+workspace+"/") {
			delete(s.authors, key)
		}
	}
	s.mu.Unlock()
	// The questions to people go after the threads, so the last word of each thread about them comes before.
	defer func() {
		for _, l := range all {
			_ = s.calls.Alone(callsKey(s.snapshot(l)), func() error { return nil })
		}
	}()
	for _, l := range all {
		var refused *Refusal
		if err := s.edit(ctx, l, func(t *Thread) bool { t.State = StateDeleted; return true }); err != nil && !errors.As(err, &refused) {
			s.ports.Log("delete a thread of a deleted workspace", err)
		}
	}
	s.sweep(ctx, workspace)
	s.forgetKept(ctx, workspace)
	if err := s.ports.Spend.Forget(ctx, workspace); err != nil {
		s.ports.Log("forget the spend of a deleted workspace", err)
	}
	s.authorMu.Lock()
	defer s.authorMu.Unlock()
	if err := s.ports.Store.StorageDeletePrefix(ctx, authorPrefix+workspace+"/"); err != nil {
		s.ports.Log("forget the authors of a deleted workspace", err)
	}
}

// forgetKept deletes what a workspace keeps beside its threads: the notes that were sent, what a person read, and the versions under open fields.
func (s *Service) forgetKept(ctx context.Context, workspace string) {
	for _, prefix := range []string{batchPrefix, reviewedPrefix} {
		if err := s.ports.Store.StorageDeletePrefix(ctx, prefix+workspace+"/"); err != nil {
			s.ports.Log("forget the notes of a deleted workspace", err)
		}
	}
	for _, dir := range []string{reviewedDir, heldDir} {
		if err := os.RemoveAll(filepath.Join(s.ports.Dir, workspace, dir)); err != nil {
			s.ports.Log("remove the "+dir+" files of a deleted workspace", err)
		}
	}
}

// sweep lets the agent delete the copies that no thread uses. What fails stays stored, for the next start of the reader or of the plugin.
func (s *Service) sweep(ctx context.Context, workspace string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sp := s.spaces[workspace]
	if sp == nil {
		return
	}
	for _, l := range sp.threads {
		if l.unused() && !l.clearing {
			l.clearing = true
			go s.clear(ctx, l)
		}
	}
}

// unused needs Service.mu.
func (l *live) unused() bool { return l.thread.State == StateDeleted || len(l.thread.Left) > 0 }

// clear goes on until nothing is left: a delete can come while it works on an older copy.
func (s *Service) clear(ctx context.Context, l *live) {
	for {
		t := s.snapshot(l)
		gone := t.State == StateDeleted
		err := error(nil)
		if gone {
			err = s.remove(ctx, l)
		} else {
			err = s.dropLeft(ctx, l, t)
		}
		if err != nil {
			s.ports.Log("delete a copy of a document thread", err)
		}
		s.mu.Lock()
		if over := gone || err != nil || !l.unused(); over {
			l.clearing = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

func (s *Service) dropLeft(ctx context.Context, l *live, t Thread) error {
	for _, c := range t.Left {
		if err := s.ports.Reader.Forget(ctx, t.Workspace, c.Agent, c.Thread); err != nil {
			return err
		}
	}
	err := s.edit(ctx, l, func(now *Thread) bool {
		now.Left = slices.DeleteFunc(slices.Clone(now.Left), func(c CopyRef) bool { return slices.Contains(t.Left, c) })
		return true
	})
	var refused *Refusal
	if errors.As(err, &refused) {
		// Somebody deleted the thread, and the next round forgets all.
		return nil
	}
	return err
}

func (s *Service) remove(ctx context.Context, l *live) error {
	s.endRuns(ctx, l)
	deleted := s.snapshot(l)
	for _, e := range deleted.Edits {
		// A look at the file of a request writes into the folder of the thread. None begins after the delete, and this waits for the last one.
		_ = s.docs.Alone(docKey(deleted.Workspace, e.Path), func() error { return nil })
	}
	if err := s.calls.Alone(callsKey(deleted), func() error { return s.syncCalls(ctx, l) }); err != nil && !s.ports.Gone(ctx, deleted.Workspace) {
		return err
	}
	// A copy that opened in the meantime is stored by now.
	t := s.snapshot(l)
	for _, c := range append(slices.Clone(t.Left), t.Copy) {
		if c.Thread == "" {
			continue
		}
		if err := s.ports.Reader.Forget(ctx, t.Workspace, c.Agent, c.Thread); err != nil {
			return err
		}
	}
	if err := s.erase(ctx, t); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sp := s.spaces[t.Workspace]; sp != nil {
		delete(sp.threads, t.ID)
		for _, e := range t.Edits {
			delete(sp.where, e.ID)
		}
	}
	return nil
}

// endRuns waits for the tries of a thread. A prompt that went out just after the stop gets another one.
func (s *Service) endRuns(ctx context.Context, l *live) {
	s.mu.Lock()
	runs := []*run{l.run, l.last}
	s.mu.Unlock()
	for _, r := range runs {
		for over := r == nil; !over; {
			s.halt(ctx, s.snapshot(l).Copy.Thread)
			select {
			case <-r.done:
				over = true
			case <-time.After(haltAgain):
			}
		}
	}
}
