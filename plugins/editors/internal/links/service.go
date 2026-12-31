package links

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

const (
	SweepEvery = 5 * time.Second

	pollWait = 20 * time.Second
	idPrefix = "el_"
)

var (
	errUnknownLink = errors.New(contract.UnknownEditorLink)
	errNoInstance  = errors.New("instance is required")
	errNoWorkspace = errors.New("Open this folder in Clubmate first")
	errNoReviewID  = errors.New("review id is required")
	errGone        = errors.New("the editor has disconnected")
	errReplaced    = errors.New("the editor connected again; try once more")
)

type Service struct {
	ports   Ports
	turn    sync.Mutex
	mu      sync.Mutex
	links   map[string]*linked
	changed chan struct{}
	since   time.Time
}

func New(ports Ports) *Service {
	return &Service{ports: ports, links: map[string]*linked{}, changed: make(chan struct{}), since: time.Now()}
}

func (s *Service) Open(ctx context.Context, workspace string, args contract.EditorLinkOpen) (contract.EditorLinkOpened, error) {
	if err := checkProtocol(args.Protocol); err != nil {
		return contract.EditorLinkOpened{}, err
	}
	if args.Instance == "" {
		return contract.EditorLinkOpened{}, errNoInstance
	}
	workspace, err := s.workspaceOf(ctx, workspace, args.Roots)
	if err != nil {
		return contract.EditorLinkOpened{}, err
	}
	now := time.Now()
	l := &linked{
		link: Link{
			ID: idPrefix + rand.Text(), Instance: args.Instance, Workspace: workspace, Session: args.Session,
			Editor: args.Editor, Roots: args.Roots, Capabilities: args.Capabilities, Active: args.Active,
		},
		dirs: dirsOf(args.Roots), reviews: args.Reviews, known: args.Reviews != nil,
		used: now, polled: now, waiting: map[int64]chan reply{}, wake: make(chan struct{}),
	}
	shown := s.add(l)
	s.ports.Changed(ctx)
	if args.Active.Path != shown {
		s.publishFile(ctx, l.link)
	}
	return contract.EditorLinkOpened{Link: l.link.ID, App: s.ports.App, Nrev: s.ports.Nrev}, nil
}

func (s *Service) Next(ctx context.Context, args contract.EditorLinkNext) (contract.EditorLinkRequests, error) {
	over := time.NewTimer(pollWait)
	defer over.Stop()
	s.polled(args.Link)
	for {
		requests, wake, err := s.pending(args)
		if err != nil || len(requests) > 0 {
			return contract.EditorLinkRequests{Requests: requests}, err
		}
		select {
		case <-wake:
		case <-over.C:
			return contract.EditorLinkRequests{Requests: []contract.EditorRequest{}}, nil
		case <-ctx.Done():
			return contract.EditorLinkRequests{}, ctx.Err()
		}
	}
}

func (s *Service) Reply(_ context.Context, args contract.EditorLinkReply) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[args.Link]
	if !ok {
		return errUnknownLink
	}
	answer := reply{result: args.Result}
	if args.Error != nil {
		answer.err = fmt.Errorf("%s: %s", nameOf(l.link), args.Error.Message)
	}
	l.answer(args.ID, answer)
	return nil
}

func (s *Service) Notify(ctx context.Context, args contract.EditorLinkNotify) error {
	switch args.Method {
	case contract.EditorRoots:
		return s.rootsChanged(ctx, args)
	case contract.EditorActiveFile:
		return s.activeChanged(ctx, args)
	case contract.EditorReviewState:
		return s.reviewChanged(args)
	case contract.EditorReviewSend:
		return s.sendAsked(args)
	}
	_, err := s.update(args.Link, func(*linked) {})
	return err
}

func (s *Service) Close(ctx context.Context, args contract.EditorLinkClose) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	s.mu.Lock()
	l, ok := s.links[args.Link]
	if ok {
		s.drop(l, errGone)
	}
	s.mu.Unlock()
	if !ok {
		return errUnknownLink
	}
	s.ports.Events.Gone(l.link.Instance)
	go s.ports.Changed(pluginsdk.After(ctx))
	return nil
}

func (s *Service) Sweep() {
	s.turn.Lock()
	defer s.turn.Unlock()
	s.mu.Lock()
	var lost []string
	for _, l := range s.links {
		if gone(l.polled, time.Now()) {
			s.drop(l, errGone)
			lost = append(lost, l.link.Instance)
		}
	}
	s.mu.Unlock()
	for _, instance := range lost {
		s.ports.Events.Gone(instance)
	}
	if len(lost) > 0 {
		go s.ports.Changed(pluginsdk.Own("tell about an editor that is gone"))
	}
}

func (s *Service) Present(instance string) (open []contract.EditorReview, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.links {
		if l.link.Instance == instance {
			return slices.Clone(l.reviews), l.known
		}
	}
	return nil, false
}

func (s *Service) At(instance string) (Link, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.links {
		if l.link.Instance == instance {
			return l.link, true
		}
	}
	return Link{}, false
}

func (s *Service) workspaceOf(ctx context.Context, id string, roots []string) (string, error) {
	all, err := s.ports.Host.ListWorkspaces(ctx)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(all, func(p pluginsdk.Workspace) bool { return p.ID == id }) {
		return id, nil
	}
	if len(roots) == 0 {
		return "", errNoWorkspace
	}
	for _, p := range all {
		if i, _ := editorroot.Locate(ctx, p, roots[0]); i >= 0 {
			return p.ID, nil
		}
	}
	return "", errNoWorkspace
}

func (s *Service) add(l *linked) (shown string) {
	s.turn.Lock()
	defer s.turn.Unlock()
	s.mu.Lock()
	for _, old := range s.links {
		if old.link.Instance == l.link.Instance {
			shown = old.link.Active.Path
			s.drop(old, errReplaced)
		}
	}
	s.links[l.link.ID] = l
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
	s.ports.Events.Listed(l.link, slices.Clone(l.reviews), l.known)
	s.ports.Events.Front(l.link)
	return shown
}

func (s *Service) drop(l *linked, err error) {
	delete(s.links, l.link.ID)
	for id := range l.waiting {
		l.answer(id, reply{err: err})
	}
	close(l.wake)
}

func (s *Service) polled(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.links[id]; ok {
		l.polled = time.Now()
	}
}

func (s *Service) pending(args contract.EditorLinkNext) ([]contract.EditorRequest, <-chan struct{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[args.Link]
	if !ok {
		return nil, nil, errUnknownLink
	}
	l.queue = slices.DeleteFunc(l.queue, func(r contract.EditorRequest) bool { return r.ID <= args.After })
	if len(l.queue) > 0 {
		l.fetched = l.last
	}
	return slices.Clone(l.queue), l.wake, nil
}

func (s *Service) update(id string, change func(l *linked)) (Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[id]
	if !ok {
		return Link{}, errUnknownLink
	}
	change(l)
	return l.link, nil
}

func (s *Service) rootsChanged(ctx context.Context, args contract.EditorLinkNotify) error {
	var params struct {
		Roots []string `json:"roots"`
	}
	if err := decode(args, &params); err != nil {
		return err
	}
	was, err := s.update(args.Link, func(*linked) {})
	if err != nil {
		return err
	}
	workspace := was.Workspace
	if was.Session == "" && len(params.Roots) > 0 {
		if found, err := s.workspaceOf(ctx, "", params.Roots); err == nil {
			workspace = found
		}
	}
	dirs := dirsOf(params.Roots)
	_, err = s.update(args.Link, func(l *linked) { l.link.Roots, l.link.Workspace, l.dirs = params.Roots, workspace, dirs })
	if err == nil {
		s.ports.Changed(ctx)
	}
	return err
}

func (s *Service) activeChanged(ctx context.Context, args contract.EditorLinkNotify) error {
	var active contract.EditorActive
	if err := decode(args, &active); err != nil {
		return err
	}
	link, moved, err := s.setActive(args.Link, active)
	if err == nil && moved {
		s.publishFile(ctx, link)
	}
	return err
}

func (s *Service) setActive(id string, active contract.EditorActive) (link Link, moved bool, err error) {
	s.turn.Lock()
	defer s.turn.Unlock()
	link, err = s.update(id, func(l *linked) {
		moved = active.Path != l.link.Active.Path
		l.link.Active, l.used = active, time.Now()
	})
	if err == nil {
		s.ports.Events.Front(link)
	}
	return link, moved, err
}

func (s *Service) reviewChanged(args contract.EditorLinkNotify) error {
	var r contract.EditorReview
	if err := decode(args, &r); err != nil {
		return err
	}
	if r.ID == "" {
		return errNoReviewID
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	link, err := s.update(args.Link, func(l *linked) { l.reviews = present(l.reviews, r) })
	if err == nil {
		s.ports.Events.State(link, r)
	}
	return err
}

func (s *Service) sendAsked(args contract.EditorLinkNotify) error {
	var asked struct {
		ID string `json:"id"`
	}
	if err := decode(args, &asked); err != nil {
		return err
	}
	if asked.ID == "" {
		return errNoReviewID
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	_, err := s.update(args.Link, func(*linked) {})
	if err == nil {
		s.ports.Events.SendAsked(asked.ID)
	}
	return err
}

func (s *Service) publishFile(ctx context.Context, link Link) {
	if !filepath.IsAbs(link.Active.Path) || len(link.Roots) == 0 {
		return
	}
	file := editorapi.File{Workspace: link.Workspace, Root: rootOf(link.Roots, dirsOf(link.Roots), gitrepo.Canonical(link.Active.Path)), Path: link.Active.Path}
	if _, err := s.ports.Host.Publish(ctx, editorapi.TopicFile, file); err != nil {
		fmt.Fprintln(os.Stderr, "editors: publish file:", err)
	}
}

func (l *linked) answer(id int64, r reply) {
	if waiter, ok := l.waiting[id]; ok {
		delete(l.waiting, id)
		waiter <- r
	}
}

func dirsOf(roots []string) []dir {
	dirs := make([]dir, 0, len(roots))
	for _, root := range roots {
		dirs = append(dirs, dirAt(root))
	}
	return dirs
}

func dirAt(path string) dir {
	if path == "" {
		return dir{}
	}
	real := gitrepo.Canonical(path)
	tree, _ := gitrepo.RepoRoot(real)
	return dir{path: real, tree: tree}
}

func decode(args contract.EditorLinkNotify, params any) error {
	if err := json.Unmarshal(args.Params, params); err != nil {
		return fmt.Errorf("%s: %w", args.Method, err)
	}
	return nil
}
