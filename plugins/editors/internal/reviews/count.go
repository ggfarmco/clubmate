package reviews

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	countTimeout = 10 * time.Second
	reviewDB     = "review.db"
	gitHead      = "HEAD"
	manyFolders  = 64
)

var errCountedOther = errors.New("the review changed while its files were counted")

type query struct {
	Worktree  string
	Base      string
	Head      string
	Scope     string
	Shown     []string
	Tests     []string
	Generated []string
}

type marks struct {
	count    *editorapi.Progress
	comments []editorapi.ReviewComment
}

type plans struct {
	mu  sync.Mutex
	all map[string]plan
}

type plan struct {
	at    time.Time
	timer *time.Timer
}

func (r Record) query() query {
	return query{Worktree: r.Worktree, Base: r.Base, Head: r.Head, Scope: r.scopeID(), Shown: r.Shown, Tests: r.Tests, Generated: r.Generated}
}

func (p *plans) sooner(key string, at time.Time, work func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if planned, ok := p.all[key]; ok {
		if !at.Before(planned.at) {
			return
		}
		planned.timer.Stop()
	}
	if p.all == nil {
		p.all = map[string]plan{}
	}
	p.all[key] = plan{at: at, timer: time.AfterFunc(time.Until(at), func() {
		p.mu.Lock()
		if planned, ok := p.all[key]; ok && planned.at.Equal(at) {
			delete(p.all, key)
		}
		p.mu.Unlock()
		work()
	})}
}

func (s *Service) FSChanged(ev pluginsdk.FSChange) {
	var records []Record
	for _, r := range s.records.list() {
		if r.rec.Workspace == ev.WorkspaceID {
			records = append(records, r.rec)
		}
	}
	if len(records) == 0 {
		return
	}
	named := func(name string) bool {
		return ev.Overflow || slices.ContainsFunc(ev.Paths, func(p string) bool { return strings.HasPrefix(filepath.Base(p), name) })
	}
	if named(reviewDB) {
		for _, tree := range worktrees(records) {
			s.markedLater(tree)
		}
	}
	trees, all := changedTrees(ev.Paths)
	all = all || named(gitHead)
	for _, rec := range s.countedOf(ev.WorkspaceID) {
		if all || trees[rec.Worktree] {
			s.countLater(rec.ID)
		}
	}
}

// look asks the clients what they show, and counts the files of the reviews whose session a window has just opened.
func (s *Service) look(ctx context.Context) {
	if len(s.records.list()) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, storeWait)
	defer cancel()
	now, err := s.ports.Host.ClientScreens(ctx, "")
	if err != nil {
		logError("read what the clients show", err)
		return
	}
	s.mu.Lock()
	was := s.onScreen
	s.onScreen = now
	s.mu.Unlock()
	for _, ws := range workspacesOf(now) {
		before, sessions := sessionsOf(was, ws), sessionsOf(now, ws)
		if slices.Equal(before, sessions) {
			continue
		}
		for _, rec := range s.countedOf(ws) {
			if !slices.Contains(before, rec.Opener) && !slices.Contains(before, rec.Recipient) {
				s.countLater(rec.ID)
			}
		}
	}
}

func (s *Service) countedOf(workspace string) []Record {
	s.mu.Lock()
	sessions := sessionsOf(s.onScreen, workspace)
	s.mu.Unlock()
	all := slices.DeleteFunc(s.records.list(), func(r standing) bool { return r.rec.Workspace != workspace || r.inTool() })
	return counted(all, sessions)
}

func (s *Service) countLater(id string) {
	s.mu.Lock()
	last := s.countedAt[id]
	s.mu.Unlock()
	s.plans.sooner("files/"+id, filesAt(time.Now(), last), func() { s.countNow(s.ports.Host.Own("count the files of a review"), id) })
}

func (s *Service) countNow(ctx context.Context, id string) {
	<-s.counts.Go(id, func() {
		s.mu.Lock()
		s.countedAt[id] = time.Now()
		s.mu.Unlock()
		if err := s.count(ctx, id); !errors.Is(err, errUnknownReview) {
			logError("count the files of "+id, err)
		}
	})
}

func (s *Service) count(ctx context.Context, id string) error {
	at, ok := s.records.at(id)
	if !ok || at.inTool() {
		return errUnknownReview
	}
	rec := at.rec
	rows, err := s.nrev.Files(ctx, rec.query(), countTimeout)
	if err != nil {
		return err
	}
	now := totals(rows, rec.Shown)
	_, err = s.records.Update(ctx, id, func(r *Record) error {
		if !reflect.DeepEqual(r.query(), rec.query()) || r.Terminal != rec.Terminal {
			return errCountedOther
		}
		r.Count = &now
		return nil
	})
	return err
}

func (s *Service) markedLater(worktree string) {
	s.plans.sooner("marks/"+worktree, time.Now().Add(marksFloor), func() { s.marked(s.ports.Host.Own("read the marks of a review"), worktree) })
}

func (s *Service) marked(ctx context.Context, worktree string) {
	records := s.records.ByWorktree(worktree)
	before := make([]marks, len(records))
	for i, rec := range records {
		before[i] = s.marksOf(rec)
	}
	s.sends.refresh(ctx, worktree)
	for i, was := range records {
		if slices.ContainsFunc(s.countedOf(was.Workspace), func(r Record) bool { return r.ID == was.ID }) {
			s.countNow(ctx, was.ID)
		}
		rec, ok := s.records.ByID(was.ID)
		if !ok || !s.inFront(rec.ID) || reflect.DeepEqual(s.marksOf(rec), before[i]) {
			continue
		}
		_, err := s.records.Update(ctx, rec.ID, func(r *Record) error {
			r.UsedAt = time.Now()
			return nil
		})
		logError("note the use of "+rec.ID, err)
	}
}

func (s *Service) marksOf(rec Record) marks {
	comments, _ := s.sends.comments(rec)
	return marks{count: rec.Count, comments: comments}
}

func sessionsOf(screens []contract.ClientScreen, workspace string) []string {
	var out []string
	for _, at := range screens {
		if at.Workspace == workspace && at.Route == routeSession {
			out = append(out, at.Params[paramSession])
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func workspacesOf(screens []contract.ClientScreen) []string {
	var out []string
	for _, at := range screens {
		out = append(out, at.Workspace)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func worktrees(records []Record) []string {
	var out []string
	for _, r := range records {
		if !slices.Contains(out, r.Worktree) {
			out = append(out, r.Worktree)
		}
	}
	return out
}

func changedTrees(paths []string) (trees map[string]bool, all bool) {
	dirs := map[string]bool{}
	for _, path := range paths {
		if !strings.Contains(path, "/.git/") {
			dirs[filepath.Dir(path)] = true
		}
	}
	if len(dirs) > manyFolders {
		return nil, true
	}
	trees = map[string]bool{}
	for dir := range dirs {
		if tree, ok := gitrepo.RepoRoot(gitrepo.Canonical(dir)); ok {
			trees[tree] = true
		}
	}
	return trees, false
}
