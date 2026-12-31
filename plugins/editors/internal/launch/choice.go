package launch

import (
	"context"
	"errors"
	"reflect"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
)

const (
	CheckEvery = 30 * time.Second

	choicePrefix = "choice/"
	draftPrefix  = "draft/"
	readsKey     = "settings"
	storeWait    = 5 * time.Second
)

var errNoCommand = errors.New("choose a command first")

// Drawn is the settings of the last Refresh, for a page that must not wait for the search of editors.
func (s *Service) Drawn(ctx context.Context) (Settings, error) {
	if s.drawn.Load() == nil {
		if err := s.Refresh(ctx); err != nil {
			return Settings{}, err
		}
	}
	return *s.drawn.Load(), nil
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	nvim, err := s.nvimNow(ctx)
	if err != nil {
		return Settings{}, err
	}
	files, filesAt, err := s.setting(ctx, ForFiles, nvim)
	if err != nil {
		return Settings{}, err
	}
	reviews, reviewsAt, err := s.setting(ctx, ForReviews, nvim)
	if err != nil {
		return Settings{}, err
	}
	return Settings{Files: files, Reviews: reviews, State: stateOf(filesAt, reviewsAt, s.listed(filesAt, nvim.lists(filesAt, reviewsAt)))}, nil
}

func (s *Service) Refresh(ctx context.Context) error {
	return s.turns.Alone(readsKey, func() error {
		for _, what := range []string{ForFiles, ForReviews} {
			if err := s.change(ctx, what, func(c choosing) (choosing, error) { return c, nil }); err != nil {
				return err
			}
		}
		now, err := s.Settings(ctx)
		was := s.drawn.Load()
		if err != nil || was != nil && reflect.DeepEqual(*was, now) {
			return err
		}
		// Stored first, since the page draws again during the call; a failed call is made again at the next refresh.
		s.drawn.Store(&now)
		if err := s.ports.Changed(ctx); err != nil {
			s.drawn.Store(was)
			return err
		}
		return nil
	})
}

func (s *Service) Pick(ctx context.Context, what, id string) error {
	return s.changed(ctx, what, func(c choosing) (choosing, error) {
		if id != CommandID && !isNeovim(id) {
			if what == ForReviews {
				return c, neovimOnly()
			}
			if _, ok := knownBy(id); !ok {
				return c, unknownEditor(id)
			}
		}
		return c.pick(id), nil
	})
}

func (s *Service) Type(ctx context.Context, what, text string) error {
	return s.changed(ctx, what, func(c choosing) (choosing, error) { return c.typed(text), nil })
}

func (s *Service) RunsIn(ctx context.Context, terminal bool) error {
	return s.changed(ctx, ForFiles, func(c choosing) (choosing, error) {
		if !c.Draft.Open && c.Choice.Command == "" {
			return c, errNoCommand
		}
		return c.runsIn(terminal), nil
	})
}

func (s *Service) changed(ctx context.Context, what string, change func(c choosing) (choosing, error)) error {
	if err := s.change(ctx, what, change); err != nil {
		return err
	}
	return s.Refresh(ctx)
}

func (s *Service) change(ctx context.Context, what string, change func(c choosing) (choosing, error)) error {
	return s.turns.Alone(what, func() error {
		ctx, cancel := context.WithTimeout(ctx, storeWait)
		defer cancel()
		return s.store(ctx, what, change)
	})
}

func (s *Service) store(ctx context.Context, what string, change func(c choosing) (choosing, error)) error {
	was, err := s.stored(ctx, what)
	if err != nil {
		return err
	}
	now, err := change(was)
	if err != nil {
		return err
	}
	if now.Draft.Open {
		if _, _, refused := s.check(what, now.Draft.Command); refused == nil {
			now = now.settled()
		}
	}
	if now.Choice != was.Choice {
		if err := s.ports.Store.StorageSet(ctx, choicePrefix+what, now.Choice); err != nil {
			return err
		}
	}
	if reflect.DeepEqual(now.Draft, was.Draft) {
		return nil
	}
	return s.ports.Store.StorageSet(ctx, draftPrefix+what, now.Draft)
}

func (s *Service) stored(ctx context.Context, what string) (choosing, error) {
	var c choosing
	if _, err := s.ports.Store.StorageGet(ctx, choicePrefix+what, &c.Choice); err != nil {
		return choosing{}, err
	}
	_, err := s.ports.Store.StorageGet(ctx, draftPrefix+what, &c.Draft)
	return c, err
}

func (s *Service) check(what, text string) (command, string, *Refusal) {
	c, refused := parseCommand(what, text)
	if refused != nil {
		return command{}, "", refused
	}
	at, ok := s.ports.Programs.Find(c.prog())
	if !ok {
		return c, "", notFoundRefusal(programName(c.prog()))
	}
	return c, at, nil
}

func (s *Service) target(ctx context.Context, what string) (target, error) {
	nvim, err := s.nvimNow(ctx)
	if err != nil {
		return target{}, err
	}
	return s.targetWith(ctx, what, nvim)
}

func (s *Service) targets(ctx context.Context) (files, reviews target, nvim nvimState, err error) {
	if nvim, err = s.nvimNow(ctx); err != nil {
		return target{}, target{}, nvim, err
	}
	if files, err = s.targetWith(ctx, ForFiles, nvim); err != nil {
		return target{}, target{}, nvim, err
	}
	reviews, err = s.targetWith(ctx, ForReviews, nvim)
	return files, reviews, nvim, err
}

func (s *Service) targetWith(ctx context.Context, what string, nvim nvimState) (target, error) {
	c, err := s.stored(ctx, what)
	if err != nil {
		return target{}, err
	}
	return s.targetOf(what, c.Choice, nvim), nil
}

func (s *Service) targetOf(what string, c Choice, nvim nvimState) target {
	var f found
	if c.Command != "" {
		var refused *Refusal
		if f.command, f.at, refused = s.check(what, c.Command); refused != nil {
			f.command = asStored(c.Command)
		}
	} else if k, ok := knownBy(c.Editor); ok {
		f.at = s.findKnown(k)
	}
	return targetOf(what, c, nvim, f)
}

func (s *Service) setting(ctx context.Context, what string, nvim nvimState) (Setting, target, error) {
	c, err := s.stored(ctx, what)
	if err != nil {
		return Setting{}, target{}, err
	}
	t := s.targetOf(what, c.Choice, nvim)
	out := Setting{Picked: t.ID, Name: t.Name, Gone: t.Gone, Linked: s.guards(t), Editors: s.choices(what, nvim.found, t)}
	if t.Neovim && t.Gone {
		out.Picked = ""
	}
	if c.Draft.Open {
		_, _, refused := s.check(what, c.Draft.Command)
		out.Picked = CommandID
		out.Field = &Field{Command: c.Draft.Command, Draft: true, Refusal: refused, Terminal: c.Draft.inTerminal()}
	} else if t.ID == CommandID {
		out.Field = &Field{Command: c.Choice.Command, Terminal: t.Terminal, NeedsTerminal: t.needsTerminal(), ComparesItself: what == ForReviews && t.command.comparesItself()}
		if t.Gone {
			out.Field.Refusal = notFoundRefusal(t.Program)
		}
	}
	return out, t, nil
}

func (s *Service) choices(what string, nvimOn bool, t target) []Editor {
	var out []Editor
	if nvimOn {
		out = append(out, Editor{ID: editorapi.NeovimID, Name: editorapi.NeovimName})
	}
	if what == ForReviews {
		return out
	}
	for _, k := range editors {
		if k.id == t.ID || s.findKnown(k) != "" {
			out = append(out, Editor{ID: k.id, Name: k.name})
		}
	}
	return out
}

func (s *Service) guards(t target) bool {
	for _, name := range t.known.names() {
		if _, ok := s.ports.Linked.Find("", contract.EditorCanUnsaved, name); ok {
			return true
		}
	}
	return false
}
