package launch

import (
	"context"
	"errors"
	"slices"
	"strings"
)

const terminalPrefix = "terminal/"

var errNoHold = errors.New("Clubmate’s own command line tool was not found. Install Clubmate again.")

func (s *Service) openTerminal(ctx context.Context, workspace string, t target, at spot, quiet bool) error {
	own := ownTerminal{Workspace: workspace, File: at.File, Program: t.Program}
	return s.starts.Alone(workspace+"\x00"+at.File, func() error {
		if err := s.terminalsOn(ctx, ForFiles, t); err != nil {
			return err
		}
		id, err := s.running(ctx, own)
		if err != nil {
			return err
		}
		if id != "" {
			if quiet {
				return nil
			}
			return s.ports.Terminals.Show(ctx, workspace, id)
		}
		argv, err := s.held(t.argv(at.inRunes()))
		if err != nil {
			return err
		}
		id, err = s.ports.Terminals.New(ctx, Terminal{
			Workspace: workspace, Command: argv, Title: terminalTitle(t.Name, at.File), Root: at.Root, Quiet: quiet, Once: true,
		})
		if err != nil {
			return err
		}
		return s.ports.Store.StorageSet(ctx, terminalPrefix+id, own)
	})
}

func (s *Service) terminalsOn(ctx context.Context, what string, t target) error {
	on, err := s.ports.Terminals.On(ctx)
	if err == nil && !on {
		err = errors.New(terminalsOff(what, t.Name))
	}
	return err
}

func (s *Service) held(argv []string, options ...string) ([]string, error) {
	hold, ok := s.ports.Terminals.Hold()
	if !ok {
		return nil, errNoHold
	}
	return slices.Concat([]string{hold, "hold"}, options, []string{"--"}, argv), nil
}

func (s *Service) running(ctx context.Context, want ownTerminal) (string, error) {
	keys, err := s.ports.Store.StorageList(ctx, terminalPrefix)
	if err != nil || len(keys) == 0 {
		return "", err
	}
	list, err := s.ports.Terminals.Instances(ctx, want.Workspace)
	if err != nil {
		return "", err
	}
	found := ""
	for _, key := range keys {
		var own ownTerminal
		if _, err := s.ports.Store.StorageGet(ctx, key, &own); err != nil {
			return "", err
		}
		id := strings.TrimPrefix(key, terminalPrefix)
		switch {
		case own.Workspace != want.Workspace:
		case !OwnTerminal(list, id):
			if err := s.ports.Store.StorageDelete(ctx, key); err != nil {
				return "", err
			}
		case own == want:
			found = id
		}
	}
	return found, nil
}
