package links

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/tuihost"
)

var (
	errNoSelection  = errors.New("no selection")
	errRelativeRoot = errors.New("root must be absolute")
)

type rootParams struct {
	Root string `json:"root"`
}

func (s *Service) Find(root, capability, name string) (Link, bool) {
	return pick(s.all(), dirAt(root), capability, name)
}

func (s *Service) Await(ctx context.Context, session, capability string) (Link, error) {
	for {
		s.mu.Lock()
		changed := s.changed
		s.mu.Unlock()
		for _, l := range s.all() {
			if l.link.Session == session && l.link.Can(capability) {
				return l.link, nil
			}
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return Link{}, ctx.Err()
		}
	}
}

func (s *Service) Selection(ctx context.Context, workspace, root string) (editorapi.Selection, error) {
	roots := []string{root}
	if root == "" {
		var err error
		if roots, err = s.ports.Shown(ctx, workspace); err != nil {
			return editorapi.Selection{}, err
		}
	} else if !filepath.IsAbs(root) {
		return editorapi.Selection{}, errRelativeRoot
	}
	dirs := make([]dir, len(roots))
	for i, r := range roots {
		dirs[i] = dirAt(r)
	}
	link, ok := selecting(s.all(), workspace, dirs)
	if !ok {
		return editorapi.Selection{}, errNoSelection
	}
	var selection *editorapi.Selection
	if err := s.Call(ctx, link, contract.EditorSelection, struct{}{}, &selection); err != nil {
		return editorapi.Selection{}, err
	}
	if selection == nil {
		return editorapi.Selection{}, errNoSelection
	}
	return *selection, nil
}

func (s *Service) Reload(ctx context.Context, workspace, root string) error {
	if !filepath.IsAbs(root) {
		return errRelativeRoot
	}
	var errs []error
	for _, link := range around(s.all(), workspace, dirAt(root), contract.EditorCanReload) {
		errs = append(errs, s.Call(ctx, link, contract.EditorReload, rootParams{Root: root}, nil))
	}
	return errors.Join(errs...)
}

func (s *Service) GuardSwitch(ctx context.Context, workspace, root string) error {
	if !filepath.IsAbs(root) {
		return errRelativeRoot
	}
	asked := around(s.all(), workspace, dirAt(root), contract.EditorCanUnsaved)
	errs := make([]error, len(asked))
	var wg sync.WaitGroup
	for i, link := range asked {
		wg.Go(func() { errs[i] = s.guard(ctx, link, root) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (s *Service) all() []candidate {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]candidate, 0, len(s.links))
	for _, l := range s.links {
		out = append(out, candidate{link: l.link, dirs: l.dirs, used: l.used})
	}
	return out
}

func (s *Service) guard(ctx context.Context, link Link, root string) error {
	var unsaved struct {
		Paths []string `json:"paths"`
	}
	if err := s.Call(ctx, link, contract.EditorUnsaved, rootParams{Root: root}, &unsaved); err != nil {
		return fmt.Errorf("%w: %w", tuihost.ErrUnsavedSwitch, err)
	}
	within := dirAt(root)
	var names []string
	for _, path := range unsaved.Paths {
		real := gitrepo.Canonical(path)
		tree, _ := gitrepo.RepoRoot(filepath.Dir(real))
		if holds(within, dir{path: real, tree: tree}) {
			names = append(names, tuihost.Relative(path, []string{root, within.path}))
		}
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("%w in %s: %s", tuihost.ErrUnsavedSwitch, nameOf(link), strings.Join(names, ", "))
}
