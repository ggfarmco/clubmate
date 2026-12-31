package links

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

const noName = "[No Name]"

var errUnsavedSwitch = errors.New("Save or discard unsaved changes first")

// Unsaved is what is lost when the editors go away. Unknown: at least one of them did not say.
type Unsaved struct {
	Files   []string `json:"files"`
	Unknown bool     `json:"unknown"`

	guests []string
}

// AtRisk names the terminals whose program would end, with all of its files, and the folder whose files every other editor is asked for.
type AtRisk struct {
	Workspace string
	Root      string
	Terminals []AtRiskTerminal
}

// AtRiskTerminal with Nvim runs a Neovim: when it has no link, its files are not known.
type AtRiskTerminal struct {
	Session string
	Nvim    bool
}

type rootParams struct {
	Root string `json:"root,omitempty"`
}

func (u Unsaved) Any() bool {
	return u.Unknown || len(u.Files) > 0
}

func (s *Service) GuardSwitch(ctx context.Context, risk AtRisk) error {
	if !filepath.IsAbs(risk.Root) {
		return errRelativeRoot
	}
	held := s.Unsaved(ctx, risk)
	in := ""
	if len(held.guests) > 0 {
		in = " in " + strings.Join(held.guests, ", ")
	}
	switch {
	case len(held.Files) > 0:
		return fmt.Errorf("%w%s: %s", errUnsavedSwitch, in, strings.Join(held.Files, ", "))
	case held.Unknown:
		return errors.New(strings.TrimSuffix(editorapi.UnsavedUnknown, ".") + in + ". The branch was not switched.")
	}
	return nil
}

func (s *Service) Unsaved(ctx context.Context, risk AtRisk) Unsaved {
	asks, unknown := questions(s.all(), risk, dirAt(risk.Root))
	answers := make([]Unsaved, len(asks))
	var wg sync.WaitGroup
	for i, a := range asks {
		wg.Go(func() { answers[i] = s.ask(ctx, a.link, a.root) })
	}
	wg.Wait()
	out := Unsaved{Files: []string{}, Unknown: unknown}
	for i, a := range answers {
		out.Unknown = out.Unknown || a.Unknown
		for _, f := range a.Files {
			if !slices.Contains(out.Files, f) {
				out.Files = append(out.Files, f)
			}
		}
		if name := nameOf(asks[i].link); a.Any() && name != editorapi.NeovimName && !slices.Contains(out.guests, name) {
			out.guests = append(out.guests, name)
		}
	}
	return out
}

func (s *Service) ask(ctx context.Context, link Link, root string) Unsaved {
	var unsaved struct {
		Paths []string `json:"paths"`
	}
	if err := s.Call(ctx, link, contract.EditorUnsaved, rootParams{Root: root}, &unsaved); err != nil {
		return Unsaved{Unknown: true}
	}
	var out Unsaved
	if root == "" {
		folders := slices.Clone(link.Roots)
		for _, r := range link.Roots {
			folders = append(folders, gitrepo.Canonical(r))
		}
		out.Files = relativeNames(unsaved.Paths, folders)
		return out
	}
	within := dirAt(root)
	for _, path := range unsaved.Paths {
		if path == "" {
			continue
		}
		real := gitrepo.Canonical(path)
		tree, _ := gitrepo.RepoRoot(filepath.Dir(real))
		if holds(within, dir{path: real, tree: tree}) {
			out.Files = append(out.Files, relative(path, []string{root, within.path}))
		}
	}
	return out
}

func relativeNames(names, folders []string) []string {
	shown := make([]string, 0, len(names))
	for _, n := range names {
		shown = append(shown, relative(cmp.Or(n, noName), folders))
	}
	return shown
}

func relative(file string, folders []string) string {
	best := ""
	for _, folder := range folders {
		if strings.HasPrefix(file, folder+string(filepath.Separator)) && len(folder) > len(best) {
			best = folder
		}
	}
	if best == "" {
		return file
	}
	return file[len(best)+1:]
}
