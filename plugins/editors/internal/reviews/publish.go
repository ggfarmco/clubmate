package reviews

import (
	"cmp"
	"context"
	"reflect"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/editorapi"
)

const toolCards = "tool cards"

type seat struct {
	workspace string
	root      string
}

func (s *Service) changed(id string) {
	s.tells.Go(id, func() { s.publish(s.ports.Host.Own("tell about a changed review"), id) })
	s.tells.Go(toolCards, func() { s.publishToolCards(s.ports.Host.Own("tell about a changed review")) })
	s.events.add(func() { s.tellFronts(nil) })
}

func (s *Service) publish(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(ctx, storeWait)
	defer cancel()
	s.mu.Lock()
	last, told := s.told[id]
	s.mu.Unlock()
	at, ok := s.records.at(id)
	if !ok && !told {
		return
	}
	now := last
	if now.Closed = !ok; ok {
		now = s.payload(at)
	}
	if told && reflect.DeepEqual(last, now) {
		return
	}
	if _, err := s.ports.Host.Publish(ctx, editorapi.TopicReview, now); err != nil {
		logError("publish review", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok {
		s.told[id] = now
	} else {
		delete(s.told, id)
	}
}

func (s *Service) payload(at standing) editorapi.Review {
	rec := at.rec
	list, open := s.sends.comments(rec)
	states := make([]editorapi.CommentState, 0, len(list))
	for _, c := range list {
		states = append(states, editorapi.CommentState{ID: c.ID, Status: c.Status})
	}
	counted := rec.Count != nil
	out := editorapi.Review{
		WorkspaceID: rec.Workspace, ID: rec.ID, Worktree: rec.Worktree, Base: rec.BaseName, Head: rec.Head,
		Opener: rec.Opener, Recipient: rec.Recipient, Open: len(open), Sent: rec.Sent,
		Comments: states, Scope: rec.scopeID(), UsedAt: rec.UsedAt, Counted: &counted,
	}
	if counted {
		out.Reviewed, out.Total = rec.Count.Reviewed, rec.Count.Total
	}
	if at.program.running {
		out.Program = launch.ProgramOf(rec.Command)
	}
	return out
}

func (s *Service) About(ctx context.Context, id string, about About) error {
	at, ok := s.records.at(id)
	if !ok || at.state != shown {
		return nil
	}
	return s.notify(ctx, at.rec, contract.EditorReviewAbout, aboutParams{ID: id, About: about})
}

func (s *Service) inFront(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, front := range s.fronts {
		if front.ID == id {
			return true
		}
	}
	return false
}

func (s *Service) tellFronts(moved *links.Link) {
	s.mu.Lock()
	seats := make([]seat, 0, len(s.fronts)+1)
	for at := range s.fronts {
		seats = append(seats, at)
	}
	s.mu.Unlock()
	if moved != nil {
		for _, root := range moved.Roots {
			seats = append(seats, seat{workspace: moved.Workspace, root: root})
		}
	}
	for _, at := range seats {
		s.tellFront(at)
	}
}

func (s *Service) tellFront(at seat) {
	now := editorapi.CurrentReview{WorkspaceID: at.workspace, Worktree: at.root}
	if link, ok := s.ports.Linked.Serving(at.workspace, at.root, contract.EditorCanReview); ok && link.Active.Review != "" {
		if rec, ok := s.records.ByID(link.Active.Review); ok && rec.Workspace == at.workspace {
			now.ID, now.Open, now.Session = rec.ID, len(s.sends.sendable(rec)), link.Session
		}
	}
	s.mu.Lock()
	last, told := s.fronts[at]
	if !told {
		s.fronts[at] = editorapi.CurrentReview{}
	}
	s.mu.Unlock()
	if told && last == now {
		return
	}
	ctx, cancel := context.WithTimeout(s.ports.Host.Own("tell about a changed review"), storeWait)
	defer cancel()
	if _, err := s.ports.Host.Publish(ctx, editorapi.TopicCurrentReview, now); err != nil {
		logError("publish current review", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fronts[at] = now
}

func (s *Service) Fronts(workspace string) []editorapi.CurrentReview {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []editorapi.CurrentReview{}
	for at, front := range s.fronts {
		if at.workspace == workspace && front.ID != "" {
			out = append(out, front)
		}
	}
	slices.SortFunc(out, func(a, b editorapi.CurrentReview) int { return cmp.Compare(a.Worktree, b.Worktree) })
	return out
}
