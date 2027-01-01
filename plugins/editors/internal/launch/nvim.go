package launch

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/editorapi"
)

const (
	nvimAnswers = 15 * time.Second
	nvimShows   = 3 * time.Second
	nvimBegins  = time.Second
)

type nvimAsk struct {
	workspace  string
	root       string
	capability string
	file       *spot
	show       bool
	bare       bool
}

func (s *Service) Nvim(ctx context.Context, workspace, worktree string, show bool) (links.Link, error) {
	root, err := s.nvimRoot(ctx, workspace, worktree)
	if err != nil {
		return links.Link{}, err
	}
	link, _, err := s.nvimFor(ctx, nvimAsk{workspace: workspace, root: root, capability: contract.EditorCanReview, show: show})
	return link, err
}

func (s *Service) Reveal(ctx context.Context, link links.Link) error {
	id, err := s.TerminalOf(ctx, link)
	if err != nil || id == "" {
		return err
	}
	return s.ports.Terminals.Show(ctx, link.Workspace, id)
}

func (s *Service) TerminalOf(ctx context.Context, link links.Link) (id string, err error) {
	list, err := s.ports.Terminals.Instances(ctx, link.Workspace)
	i := slices.IndexFunc(list, func(t contract.TerminalInstance) bool { return t.Session == link.Session })
	if err != nil || i < 0 {
		return "", err
	}
	return list[i].ID, nil
}

func (s *Service) openNvim(ctx context.Context, in Open, show bool) error {
	at, err := s.spotOf(ctx, in)
	if err != nil {
		return err
	}
	root, err := s.nvimRoot(ctx, in.Workspace, at.File)
	if err != nil {
		return err
	}
	ask := nvimAsk{workspace: in.Workspace, root: root, capability: contract.EditorCanOpen, file: &at, show: show}
	if info, err := os.Stat(at.File); err == nil && info.Size() > nvimByLink {
		ask.file = nil
	}
	link, started, err := s.nvimFor(ctx, ask)
	if err != nil || started != "" {
		return err
	}
	return s.askNvim(ctx, link, show, contract.EditorOpenFile, links.File{Path: at.File, Line: at.Line, Col: at.Col})
}

func (s *Service) nvimLocations(ctx context.Context, in Locations, show bool) error {
	root, err := s.nvimRoot(ctx, in.Workspace, in.Items[0].Path)
	if err != nil {
		return err
	}
	link, _, err := s.nvimFor(ctx, nvimAsk{workspace: in.Workspace, root: root, capability: contract.EditorCanLocations, show: show})
	if err != nil {
		return err
	}
	return s.askNvim(ctx, link, show, contract.EditorLocations, links.List{Title: in.Title, Items: in.Items})
}

func (s *Service) nvimRoot(ctx context.Context, workspace, path string) (string, error) {
	root, err := s.ports.Workspaces.Locate(ctx, workspace, path)
	if err != nil || root != "" {
		return root, err
	}
	return s.Shown(ctx, workspace)
}

func (s *Service) askNvim(ctx context.Context, link links.Link, show bool, method string, params any) error {
	reveal := func() {}
	if show {
		reveal = func() { pluginsdk.LogError("editors", "show Neovim", s.Reveal(ctx, link)) }
	}
	err := links.Revealing(reveal, func() error { return s.ports.Linked.Call(ctx, link, method, params, nil) })
	if errors.Is(err, links.ErrWorking) {
		return nil
	}
	return err
}

// The terminal comes in place of the link when the request does not wait for one.
func (s *Service) nvimFor(ctx context.Context, ask nvimAsk) (link links.Link, terminal string, err error) {
	if link, ok := s.ports.Linked.Nvim(ask.workspace, ask.root, ask.capability); ok {
		return link, "", nil
	}
	err = s.starts.Alone("nvim\x00"+ask.workspace+"\x00"+ask.root, func() error {
		link, terminal, err = s.findNvim(ctx, ask)
		return err
	})
	return link, terminal, err
}

func (s *Service) findNvim(ctx context.Context, ask nvimAsk) (link links.Link, terminal string, err error) {
	looked := ""
	older := map[string]bool{}
	for {
		// Read before the search: a link that comes later is found by the next turn, not taken for one of another root.
		linked := s.ports.Linked.Linked(ask.workspace).Links
		if link, ok := s.ports.Linked.Nvim(ask.workspace, ask.root, ask.capability); ok {
			return link, "", nil
		}
		list, err := s.ports.Terminals.Instances(ctx, ask.workspace)
		if err != nil {
			return links.Link{}, "", err
		}
		unsettled := s.ports.Linked.Unsettled(time.Now())
		move, t := decideNvim(nvimScene{
			terminals: list, looked: looked, unsettled: unsettled,
			here:   func(root string) bool { return links.Same(root, ask.root) },
			linked: func(id string) bool { return older[id] || hasLink(linked, id) },
		})
		switch move {
		case nvimAwait:
			if ask.bare {
				return links.Link{}, t.ID, s.ports.Terminals.Show(ctx, ask.workspace, t.ID)
			}
			link, err := s.awaitNvim(ctx, ask, t.ID, t.Session)
			return link, "", err
		case nvimLook:
			looked = t.ID
			if !pluginsdk.Sleep(ctx, nvimBegins) {
				return links.Link{}, "", ctx.Err()
			}
		case nvimReplace:
			if err := s.ports.Terminals.Close(ctx, ask.workspace, t.ID); err != nil {
				return links.Link{}, "", err
			}
		case nvimSettle:
			link, err := s.await(ctx, t.Session, ask.capability, unsettled)
			if ctx.Err() != nil {
				return links.Link{}, "", err
			}
			// A Neovim from before the update connects, but takes no files.
			older[t.Session] = err == nil && links.Old(link)
		case nvimStart:
			return s.startNvim(ctx, ask, titles(list))
		}
	}
}

func (s *Service) awaitNvim(ctx context.Context, ask nvimAsk, id, session string) (links.Link, error) {
	link, err := s.await(ctx, session, ask.capability, nvimAnswers)
	if err == nil {
		return link, nil
	}
	if ask.show {
		// The wait can have used up the time of the request.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), nvimShows)
		defer cancel()
		pluginsdk.LogError("editors", "show Neovim", s.ports.Terminals.Show(ctx, ask.workspace, id))
	}
	return links.Link{}, errors.New(editorapi.NeovimSilent)
}

func (s *Service) await(ctx context.Context, session, capability string, wait time.Duration) (links.Link, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return s.ports.Linked.Await(ctx, session, capability)
}

func (s *Service) startNvim(ctx context.Context, ask nvimAsk, taken []string) (link links.Link, terminal string, err error) {
	if s.closed(ask.root) {
		return links.Link{}, "", errRemoving
	}
	nvim, err := s.nvimProgram(ctx)
	if err != nil {
		return links.Link{}, "", err
	}
	if err := s.terminalsOn(ctx, ForFiles, target{Name: editorapi.NeovimName}); err != nil {
		return links.Link{}, "", err
	}
	argv, err := s.held(nvimArgv(nvim, s.ports.Client, ask.file))
	if err != nil {
		return links.Link{}, "", err
	}
	id, err := s.ports.Terminals.New(ctx, Terminal{
		Workspace: ask.workspace, Command: argv, Title: nvimTitleAt(ctx, ask.root, taken), Root: ask.root, Quiet: !ask.show, Once: true, Editor: true,
	})
	if err == nil && s.closed(ask.root) {
		return links.Link{}, "", errors.Join(errRemoving, s.ports.Terminals.Close(ctx, ask.workspace, id))
	}
	if err != nil || ask.file != nil || ask.bare {
		return links.Link{}, id, err
	}
	link, err = s.awaitNvim(ctx, ask, id, id)
	return link, "", err
}

func (s *Service) nvimProgram(ctx context.Context) (string, error) {
	path, ok := s.ports.Programs.Find(nvimProgram)
	if !ok {
		return "", errors.New(editorapi.NeovimMissing)
	}
	version, err := s.versions.of(ctx, path, s.ports.Programs.Version)
	pluginsdk.LogError("editors", "read the version of nvim", err)
	if oldNvim(version) {
		return "", errors.New(editorapi.NeovimOld)
	}
	return path, nil
}
