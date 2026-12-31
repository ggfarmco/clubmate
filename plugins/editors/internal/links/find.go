package links

import (
	"context"
	"errors"
	"path/filepath"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
)

var (
	errNoSelection  = errors.New("no selection")
	errRelativeRoot = errors.New("root must be absolute")
)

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

// Selection asks the editor of root, or without one the editor that was used last in the workspace.
func (s *Service) Selection(ctx context.Context, workspace, root string) (editorapi.Selection, error) {
	link, ok := latest(s.all(), workspace, contract.EditorCanSelection)
	if root != "" {
		if !filepath.IsAbs(root) {
			return editorapi.Selection{}, errRelativeRoot
		}
		link, ok = s.Find(root, contract.EditorCanSelection, "")
	}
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

func (s *Service) all() []candidate {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]candidate, 0, len(s.links))
	for _, l := range s.links {
		out = append(out, candidate{link: l.link, dirs: l.dirs, used: l.used})
	}
	return out
}
