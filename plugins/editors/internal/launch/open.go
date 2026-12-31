package launch

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/links"
)

var (
	errNoPath     = errors.New("path is required")
	errNoRoot     = errors.New("invalid_params: path must be absolute, or pass root")
	errPathOnLine = errors.New("path must not contain line breaks")
	errNotLinked  = errors.New("the editor is not connected")
)

func (s *Service) Open(ctx context.Context, in Open) (Reply, error) {
	if in.Path == "" {
		return Reply{}, errNoPath
	}
	if strings.ContainsAny(in.Path, "\n\r") {
		return Reply{}, errPathOnLine
	}
	if in.Root != "" {
		root, err := s.ports.Workspaces.Given(ctx, in.Workspace, in.Root)
		if err != nil {
			return Reply{}, err
		}
		in.Root = root
		if !filepath.IsAbs(in.Path) {
			in.Path = filepath.Join(root, in.Path)
		}
	}
	t, err := s.target(ctx, ForFiles)
	if err != nil {
		return Reply{}, err
	}
	if t.ID == "" {
		return Reply{}, errors.New(t.Problem)
	}
	may := mayLaunch(in.Who, in.From, t.Terminal)
	switch {
	case may != offer && !filepath.IsAbs(in.Path):
		return Reply{}, errNoRoot
	case t.Neovim && may != offer:
		return Reply{}, s.openNvim(ctx, in, may == start)
	case may == refuse:
		return Reply{}, errors.New(onTheMac(in.Path, t.Name))
	case t.Gone:
		return Reply{}, errors.New(t.gone())
	case may == offer:
		return s.offerOpen(ctx, in)
	}
	at, err := s.spotOf(ctx, in)
	if err != nil {
		return Reply{}, err
	}
	if t.Terminal {
		return Reply{}, s.openTerminal(ctx, in.Workspace, t, at, may == startQuietly)
	}
	if note, ok := s.openLinked(ctx, t, at); ok {
		return Reply{Note: note}, nil
	}
	return Reply{}, s.openProgram(ctx, t, at)
}

func (s *Service) spotOf(ctx context.Context, in Open) (spot, error) {
	at := spot{File: filepath.Clean(in.Path), Root: in.Root, Line: max(in.Line, 0), Col: max(in.Col, 0)}
	if at.Root != "" {
		return at, nil
	}
	var err error
	at.Root, err = s.ports.Workspaces.Locate(ctx, in.Workspace, at.File)
	return at, err
}

func (s *Service) openLinked(ctx context.Context, t target, at spot) (note string, ok bool) {
	root := cmp.Or(at.Root, filepath.Dir(at.File))
	file := links.File{Path: at.File, Line: at.Line, Col: at.Col}
	err := s.callLinked(ctx, t, root, contract.EditorCanOpen, contract.EditorOpenFile, file)
	if errors.Is(err, links.ErrWorking) {
		return t.Name + " is still opening the file.", true
	}
	return "", err == nil
}

func (s *Service) callLinked(ctx context.Context, t target, root, capability, method string, params any) error {
	link, ok := s.linkOf(t, root, capability)
	if !ok {
		return errNotLinked
	}
	return s.ports.Linked.Call(ctx, link, method, params, nil)
}

func (s *Service) linkOf(t target, root, capability string) (links.Link, bool) {
	for _, name := range t.known.names() {
		if link, ok := s.ports.Linked.Find(root, capability, name); ok {
			return link, true
		}
	}
	return links.Link{}, false
}

func (s *Service) openProgram(ctx context.Context, t target, at spot) error {
	dir := at.Root
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir = home
	}
	return s.run(ctx, t, Run{Dir: dir, Argv: t.argv(at.inRunes()), StopLate: t.needsTerminal() != ""})
}

func (s *Service) run(ctx context.Context, t target, r Run) error {
	ended, err := s.ports.Programs.Start(ctx, r)
	if err != nil {
		return fmt.Errorf("%s didn’t start: %w", t.Name, err)
	}
	if failed := startFailed(t, ended); failed != "" {
		return errors.New(failed)
	}
	return nil
}

func (p spot) inRunes() spot {
	if p.Line > 0 && p.Col > 1 {
		p.Col = column(lineOf(p.File, p.Line), p.Col)
	}
	return p
}

func lineOf(path string, line int) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for n := 1; ; n++ {
		text, err := r.ReadString('\n')
		if n == line {
			return strings.TrimRight(text, "\r\n")
		}
		if err != nil {
			return ""
		}
	}
}
