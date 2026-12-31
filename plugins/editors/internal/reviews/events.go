package reviews

import (
	"encoding/json"
	"reflect"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/editorapi"
)

type line struct {
	mu   sync.Mutex
	jobs []func()
	busy bool
}

func (l *line) add(job func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.jobs = append(l.jobs, job)
	if !l.busy {
		l.busy = true
		go l.run()
	}
}

func (l *line) wait(job func()) {
	done := make(chan struct{})
	l.add(func() {
		defer close(done)
		job()
	})
	<-done
}

func (l *line) run() {
	for {
		l.mu.Lock()
		if len(l.jobs) == 0 {
			l.busy = false
			l.mu.Unlock()
			return
		}
		job := l.jobs[0]
		l.jobs = l.jobs[1:]
		l.mu.Unlock()
		job()
	}
}

func (s *Service) Listed(link links.Link, open []contract.EditorReview, known bool) {
	s.events.add(func() {
		for _, r := range open {
			s.reported(link, r)
		}
		for _, r := range s.records.list() {
			if what := reconcile(r.rec.ID, open, known); what == unlisted {
				logError("list of reviews", s.finish(s.ports.Host.Own("follow the reviews of the editors"), r.rec.ID, happening{what: what, by: link.Instance}))
			}
		}
	})
}

func (s *Service) State(link links.Link, r contract.EditorReview) {
	s.events.add(func() {
		if r.State == contract.EditorReviewClosed {
			logError("close "+r.ID, s.finish(s.ports.Host.Own("follow the reviews of the editors"), r.ID, happening{what: closed, by: link.Instance}))
			return
		}
		s.reported(link, r)
	})
}

func (s *Service) Gone(instance string) {
	s.events.add(func() {
		for _, r := range s.records.list() {
			if r.rec.ShownBy == instance {
				logError("keep "+r.rec.ID, s.finish(s.ports.Host.Own("follow the reviews of the editors"), r.rec.ID, happening{what: unlinked, by: instance}))
				s.records.edit(r.rec.ID, func(r *standing) { r.lost = time.Now() })
			}
		}
		s.tellFronts(nil)
	})
}

func (s *Service) SendAsked(id string) {
	s.events.add(func() {
		go func() {
			logError("review send", s.sends.open(s.ports.Host.Own("follow the reviews of the editors"), id, contract.TargetLocal))
		}()
	})
}

func (s *Service) Front(link links.Link) {
	s.events.add(func() { s.tellFronts(&link) })
}

func (s *Service) reported(link links.Link, r contract.EditorReview) {
	ctx := s.ports.Host.Own("follow the reviews of the editors")
	scope := scopeOf(r.Scope)
	at := place{Worktree: r.Worktree, BaseName: r.BaseName, Base: r.Base, Head: r.Head}
	if held, known := s.records.at(r.ID); !known && at.id(scope.ID) != r.ID || known && links.Old(link) && held.rec.ShownBy != link.Instance {
		return
	}
	was, now, err := s.records.meet(ctx, r.ID, happening{what: opened, by: link.Instance}, func(rec *Record) error {
		if rec.Worktree == "" {
			rec.Workspace, rec.Worktree, rec.BaseName, rec.Base, rec.Head = link.Workspace, at.Worktree, at.BaseName, at.Base, at.Head
			if rec.Scope == nil && scope.ID != "" {
				rec.Scope = &scope
			}
			rec.label("")
		}
		rec.Shown, rec.Tests, rec.Generated = r.Shown, r.Tests, r.Generated
		return nil
	})
	if err != nil {
		logError("review "+r.ID, err)
		return
	}
	if was.state != shown {
		s.Follow(now.rec.Workspace)
		if now.showing == 0 {
			go s.sends.shown(ctx, r.ID)
		}
	}
	if was.state != shown || !reflect.DeepEqual(was.rec.query(), now.rec.query()) {
		go s.countNow(ctx, r.ID)
		return
	}
	s.markedLater(now.rec.Worktree)
}

func (r *Record) label(left string) {
	r.Left, r.Right = left, ""
	if r.Scope != nil {
		r.Left, r.Right = r.Scope.Left, r.Scope.Right
	}
}

func scopeOf(raw json.RawMessage) editorapi.Scope {
	var scope editorapi.Scope
	if len(raw) > 0 {
		logError("scope of a review", json.Unmarshal(raw, &scope))
	}
	return scope
}
