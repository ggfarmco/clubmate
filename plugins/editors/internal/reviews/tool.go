package reviews

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/internal/editorapi"
)

const (
	ToolEvery = 2 * time.Second

	toolWait = 5 * time.Second
)

var errReviewClosed = errors.New("the review was closed")

func (s *Service) startTool(ctx context.Context, id string, p press) error {
	at, err := resolveBase(ctx, p.place.Worktree, p.place.BaseName, p.place.Head)
	if err != nil {
		return err
	}
	was, _ := s.records.at(id)
	started, err := s.ports.Tools.StartReview(ctx, launch.ReviewStart{
		Workspace: p.workspace, ID: id, Worktree: at.Worktree, Base: at.Base, Head: at.Head, Subject: subject(p),
		From: p.from, Who: p.who, Reopen: p.reopen, Was: was.rec.started(),
	})
	if err != nil {
		return err
	}
	rec, err := s.note(ctx, id, p, at, ran, func(r *Record) {
		r.Count = nil
		r.ran(started)
	})
	if err != nil {
		if started.Terminal != was.rec.Terminal {
			logError("close the terminal of "+id, s.ports.Tools.CloseReview(ctx, p.workspace, started.Terminal))
		}
		return err
	}
	if started.Terminal != was.rec.Terminal {
		s.runs(id, startedNow)
	}
	go s.sends.refresh(context.WithoutCancel(ctx), rec.Worktree)
	return nil
}

func (s *Service) Argv(ctx context.Context, workspace string, in contract.EditorReviewArgv, who launch.Who) (contract.EditorReviewCommand, error) {
	if forAgent(who) {
		return contract.EditorReviewCommand{}, errUserOnly
	}
	rec, ok := s.records.ByID(in.ID)
	if !ok || rec.Workspace != workspace || rec.Terminal == "" {
		return contract.EditorReviewCommand{}, errReviewClosed
	}
	at, err := resolveBase(ctx, rec.Worktree, rec.BaseName, rec.Head)
	if err != nil {
		return contract.EditorReviewCommand{}, err
	}
	argv, now, err := s.ports.Tools.ReviewArgv(ctx, launch.ReviewStart{ID: rec.ID, Worktree: at.Worktree, Base: at.Base, Head: at.Head, Command: rec.Command})
	if err != nil {
		return contract.EditorReviewCommand{}, err
	}
	if in.Terminal == rec.Terminal {
		now.Terminal = rec.Terminal
		_, err = s.records.Update(ctx, rec.ID, func(r *Record) error {
			if r.Terminal == now.Terminal {
				r.ran(now)
				r.UsedAt = time.Now()
			}
			return nil
		})
		s.runs(rec.ID, startedNow)
	}
	return contract.EditorReviewCommand{Argv: argv}, err
}

func (s *Service) CheckRunning() {
	s.checkTools(func(r standing) bool { return r.program.running })
}

func (s *Service) CheckTools() {
	s.checkTools(func(standing) bool { return true })
}

func (s *Service) checkTools(asks func(standing) bool) {
	var asked []string
	for _, r := range s.records.list() {
		if ws := r.rec.Workspace; r.rec.Terminal != "" && asks(r) && !slices.Contains(asked, ws) {
			asked = append(asked, ws)
			s.tools.Go(ws, func() { s.readTools(ws) })
		}
	}
}

func (s *Service) readTools(workspace string) {
	ctx, cancel := context.WithTimeout(s.ports.Host.Own("read the terminals of the reviews"), toolWait)
	defer cancel()
	records := s.records.list()
	runs, err := s.ports.Tools.ReviewTerminals(ctx, workspace)
	logError("read the terminals of "+workspace, err)
	for _, r := range records {
		if r.rec.Workspace != workspace || r.rec.Terminal == "" {
			continue
		}
		running, open := runs[r.rec.Terminal]
		if open || err != nil {
			s.runs(r.rec.ID, func(p program) program { return p.seen(running, time.Now()) })
			continue
		}
		s.leave(ctx, r.rec)
	}
}

func (s *Service) leave(ctx context.Context, rec Record) {
	if err := s.finish(ctx, rec.ID, happening{what: left, by: rec.Terminal}); err != nil {
		logError("end "+rec.ID, err)
		return
	}
	if at, ok := s.records.at(rec.ID); !ok || at.rec.Terminal != "" {
		return
	}
	s.records.edit(rec.ID, func(r *standing) { r.lost = time.Now() })
	s.runs(rec.ID, func(program) program { return program{} })
	go s.countNow(context.WithoutCancel(ctx), rec.ID)
}

func (s *Service) runs(id string, change func(program) program) {
	changed := false
	s.records.edit(id, func(r *standing) {
		was := r.program
		r.program = change(was)
		changed = was.running != r.program.running
	})
	if changed {
		s.changed(id)
	}
}

func startedNow(program) program {
	return program{running: true, since: time.Now()}
}

func (s *Service) ToolCards() []string {
	var cards []string
	for _, r := range s.records.list() {
		if r.inTool() && r.rec.Card != nil && r.rec.Scope == nil {
			cards = append(cards, r.rec.Card.ID)
		}
	}
	slices.Sort(cards)
	return slices.Compact(cards)
}

func (s *Service) publishToolCards(ctx context.Context) {
	now := s.ToolCards()
	s.mu.Lock()
	same := slices.Equal(s.toldCards, now)
	s.mu.Unlock()
	if same {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, storeWait)
	defer cancel()
	if _, err := s.ports.Host.Publish(ctx, editorapi.TopicChanged, struct{}{}); err != nil {
		logError("publish the cards in a tool", err)
		return
	}
	s.mu.Lock()
	s.toldCards = now
	s.mu.Unlock()
}

func (r Record) started() launch.Started {
	return launch.Started{Terminal: r.Terminal, Command: r.Command, Base: r.Base, Tree: r.Tree}
}

func (r *Record) ran(now launch.Started) {
	r.Terminal, r.Command, r.Base, r.Tree = now.Terminal, now.Command, now.Base, now.Tree
}

func subject(p press) string {
	if p.scope != nil {
		return p.scope.Tab
	}
	what, ok := strings.CutPrefix(p.left, beforeMark)
	if !ok {
		return ""
	}
	return what
}
