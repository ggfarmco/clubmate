package reviews

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	SweepEvery = 30 * time.Second

	layoutInline = "inline"
	layoutSplit  = "split"
	actionLayout = "layout"
)

var (
	errUserOnly      = errors.New("command is user-only")
	errBadLayout     = errors.New("layout must be inline or split")
	errUnknownAction = errors.New("unknown action")
)

type Service struct {
	ports   Ports
	records *records
	sends   *sends
	nrev    nrev
	events  line
	plans   plans
	shows   coalesce.Keyed
	counts  coalesce.Keyed
	tells   coalesce.Keyed
	watches coalesce.Keyed
	tools   coalesce.Keyed

	mu        sync.Mutex
	onScreen  map[string][]string
	countedAt map[string]time.Time
	layouts   map[string]string
	told      map[string]editorapi.Review
	fronts    map[seat]editorapi.CurrentReview
	toldCards []string
}

func New() *Service {
	return &Service{
		onScreen:  map[string][]string{},
		countedAt: map[string]time.Time{},
		layouts:   map[string]string{},
		told:      map[string]editorapi.Review{},
		fronts:    map[seat]editorapi.CurrentReview{},
	}
}

func (s *Service) Connect(ports Ports) {
	s.ports, s.nrev = ports, nrev(ports.Nrev)
	s.records = newRecords(ports.Host, time.Now, s.changed)
	s.sends = newSends(sendPorts{
		Records: s.records, Editor: s, Comments: s.nrev, Agents: commands{host: ports.Host}, Factory: commands{host: ports.Host},
		Store: ports.Host, Screen: ports.Host, Branch: gitrepo.BranchAt, Now: time.Now, Nrev: ports.Nrev,
	})
}

func (s *Service) Start(ctx context.Context) (since int64, err error) {
	if err := s.records.load(ctx); err != nil {
		return 0, err
	}
	if err := s.loadLayouts(ctx); err != nil {
		return 0, err
	}
	ready := editorapi.ReviewsReady{Reviews: []string{}}
	var records []Record
	for _, r := range s.records.list() {
		ready.Reviews = append(ready.Reviews, r.rec.ID)
		records = append(records, r.rec)
	}
	told, err := s.ports.Host.Publish(ctx, editorapi.TopicReady, ready)
	if err != nil {
		return 0, err
	}
	go func() {
		for _, tree := range worktrees(records) {
			s.sends.refresh(ctx, tree)
		}
		for _, rec := range records {
			s.changed(rec.ID)
			s.Follow(rec.Workspace)
		}
		s.CheckTools()
		s.sends.prune(ctx)
	}()
	return told.Seq, nil
}

func (s *Service) UIEvent(ctx context.Context, ev pluginsdk.UIEvent) error {
	if ok, err := s.sends.act(ctx, ev); ok {
		return err
	}
	if ev.Action == actionLayout {
		return s.setLayout(ctx, ev)
	}
	return fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

func (s *Service) OpenSend(ctx context.Context, workspace, root string, who launch.Who) error {
	if forAgent(who) {
		return errUserOnly
	}
	return s.sends.openFront(ctx, workspace, root)
}

func (s *Service) End(ctx context.Context, in End) error {
	if forAgent(in.Who) {
		return errUserOnly
	}
	at, ok := s.records.at(in.ID)
	if !ok || at.rec.Workspace != in.Workspace {
		return errUnknownReview
	}
	if at.rec.Terminal != "" {
		if err := s.ports.Tools.CloseReview(ctx, in.Workspace, at.rec.Terminal); err != nil {
			return err
		}
	}
	if link, linked := s.ports.Linked.At(at.rec.ShownBy); linked && at.state == shown {
		if err := s.ports.Linked.Call(ctx, link, contract.EditorReviewClose, idParams{ID: in.ID}, nil); err != nil {
			return err
		}
	}
	var err error
	s.events.wait(func() { err = s.finish(ctx, in.ID, happening{what: dropped}) })
	return err
}

func (s *Service) Sweep(ctx context.Context) {
	s.CheckTools()
	now := time.Now()
	for _, r := range s.records.list() {
		_, linked := s.ports.Linked.At(r.rec.ShownBy)
		s.records.edit(r.rec.ID, func(r *standing) {
			switch {
			case linked:
				r.lost = time.Time{}
			case r.lost.IsZero():
				r.lost = now
			}
		})
		logError("check "+r.rec.ID, s.finish(ctx, r.rec.ID, happening{what: checked, noTree: worktreeGone(r.rec.Worktree)}))
	}
}

func (s *Service) WorkspaceGone(ctx context.Context, workspace string) {
	for _, r := range s.records.list() {
		if r.rec.Workspace == workspace {
			logError("drop "+r.rec.ID, s.finish(ctx, r.rec.ID, happening{what: dropped}))
		}
	}
}

func (s *Service) finish(ctx context.Context, id string, h happening) error {
	was, now, err := s.records.meet(ctx, id, h, func(r *Record) error {
		if h.what == left && r.Terminal == h.by {
			r.Terminal, r.Command, r.Tree = "", "", ""
		}
		return nil
	})
	if err != nil || now.state != ended || was.state == ended {
		return err
	}
	if link, ok := s.ports.Linked.At(was.rec.ShownBy); ok && was.state == shown && h.what == checked {
		go func() {
			logError("close "+id, s.ports.Linked.Call(ctx, link, contract.EditorReviewClose, idParams{ID: id}, nil))
		}()
	}
	go s.sends.ended(context.WithoutCancel(ctx), was.rec)
	s.mu.Lock()
	delete(s.countedAt, id)
	s.mu.Unlock()
	s.Follow(was.rec.Workspace)
	return nil
}

func (s *Service) Follow(workspace string) {
	s.watches.Go(workspace, func() {
		ctx, cancel := context.WithTimeout(context.Background(), storeWait)
		defer cancel()
		watch := s.ports.Watch.Drop
		if slices.ContainsFunc(s.records.list(), func(r standing) bool { return r.rec.Workspace == workspace }) {
			watch = s.ports.Watch.Follow
		}
		logError("watch "+workspace, watch(ctx, workspace))
	})
}

func (s *Service) loadLayouts(ctx context.Context) error {
	keys, err := s.ports.Host.StorageList(ctx, layoutPrefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		var layout string
		if _, err := s.ports.Host.StorageGet(ctx, key, &layout); err != nil {
			return err
		}
		s.layouts[strings.TrimPrefix(key, layoutPrefix)] = layout
	}
	return nil
}

func (s *Service) setLayout(ctx context.Context, ev pluginsdk.UIEvent) error {
	var layout string
	if err := json.Unmarshal(ev.Value, &layout); err != nil || layout != layoutInline && layout != layoutSplit {
		return errBadLayout
	}
	if err := s.ports.Host.StorageSet(ctx, layoutPrefix+ev.WorkspaceID, layout); err != nil {
		return err
	}
	s.mu.Lock()
	s.layouts[ev.WorkspaceID] = layout
	s.mu.Unlock()
	var errs []error
	for _, r := range s.records.list() {
		if r.rec.Workspace == ev.WorkspaceID && r.state == shown {
			errs = append(errs, s.notify(ctx, r.rec, contract.EditorReviewLayout, layoutParams{ID: r.rec.ID, Layout: layout}))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) notify(ctx context.Context, rec Record, method string, params any) error {
	link, ok := s.ports.Linked.At(rec.ShownBy)
	if !ok {
		return nil
	}
	return s.ports.Linked.Call(ctx, link, method, params, nil)
}

func forAgent(who launch.Who) bool {
	return who.Agent || who.Caller != ""
}

var _ links.Events = (*Service)(nil)
