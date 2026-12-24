package launch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

const (
	placesShow  = "Show %d %s"
	placesNamed = 2
)

type place struct {
	workspace contract.Workspace
	worktree  string
}

func (s *Service) offerOpen(ctx context.Context, in Open) (Reply, error) {
	from, err := s.placeOf(ctx, in.Workspace, in.Who.Caller)
	if err != nil {
		return Reply{}, err
	}
	path := in.Path
	if !filepath.IsAbs(path) {
		base, err := from.base()
		if err != nil {
			return Reply{}, err
		}
		path = filepath.Join(base, path)
	}
	root, err := from.root(ctx, path)
	if err != nil {
		return Reply{}, err
	}
	what := within(root, path)
	if in.Line > 0 {
		what += ":" + strconv.Itoa(in.Line)
	}
	_, err = os.Stat(path)
	return s.offer(ctx, in.Workspace, contract.OfferRequest{
		Session: in.Who.Caller, Tool: contract.OfferOpen, Label: "Open " + what, Detail: cmp.Or(gitrepo.BranchAt(ctx, root), filepath.Base(root)),
		Args: contract.OfferArgs{Root: root, Path: path, Line: in.Line, Col: in.Col, Exists: !errors.Is(err, fs.ErrNotExist)},
	})
}

func (s *Service) offerLocations(ctx context.Context, in Locations) (Reply, error) {
	from, err := s.placeOf(ctx, in.Workspace, in.Who.Caller)
	if err != nil {
		return Reply{}, err
	}
	root, err := from.root(ctx, in.Items[0].Path)
	if err != nil {
		return Reply{}, err
	}
	title, items := capFiles(in.Title, in.Items)
	raw, err := json.Marshal(items)
	if err != nil {
		return Reply{}, err
	}
	noun := "places"
	if len(in.Items) == 1 {
		noun = "place"
	}
	var files []string
	for _, it := range items {
		if f := within(root, it.Path); len(files) < placesNamed && !slices.Contains(files, f) {
			files = append(files, f)
		}
	}
	return s.offer(ctx, in.Workspace, contract.OfferRequest{
		Session: in.Who.Caller, Tool: contract.OfferQuickfix, Label: fmt.Sprintf(placesShow, len(in.Items), noun),
		Detail: strings.Join(files, ", "),
		Args:   contract.OfferArgs{Root: root, Title: title, Items: raw},
	})
}

func (s *Service) offer(ctx context.Context, workspace string, r contract.OfferRequest) (Reply, error) {
	if err := s.ports.Offers.Post(ctx, workspace, r); err != nil {
		return Reply{}, err
	}
	return Reply{Offered: true}, nil
}

func (s *Service) placeOf(ctx context.Context, workspace, session string) (place, error) {
	folders, err := s.ports.Workspaces.Folders(ctx, workspace)
	if err != nil {
		return place{}, err
	}
	at := place{workspace: contract.Workspace{ID: workspace}}
	for _, folder := range folders {
		at.workspace.Folders = append(at.workspace.Folders, contract.Folder{Path: folder})
	}
	at.worktree, err = s.ports.Workspaces.AgentWorktree(ctx, workspace, session)
	return at, err
}

func (p place) base() (string, error) {
	if p.worktree != "" {
		return p.worktree, nil
	}
	return editorroot.Home(p.workspace, "")
}

func (p place) root(ctx context.Context, path string) (string, error) {
	if _, root := editorroot.Locate(ctx, p.workspace, path); root != "" {
		return root, nil
	}
	return p.base()
}

func within(root, path string) string {
	for _, base := range []string{root, gitrepo.Canonical(root)} {
		if rel, err := filepath.Rel(base, path); err == nil && filepath.IsLocal(rel) {
			return rel
		}
	}
	return path
}
