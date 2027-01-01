package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/internal/access"
	"clubmate/internal/sdui"
	"clubmate/internal/workspace"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	pubsdui "clubmate/pkg/sdui"
)

const boardsWait = 2 * time.Second

// demand is what plugin.json asks of the person behind a call. Doing is the gerund that begins the text about the team key.
// Own is what the plugin does for itself, for the log of a refusal.
type demand struct {
	what  string
	doing string
	right string
	needs []string
	on    *contract.On
	from  []string
	own   string
}

// site is where a call acts. A call of the whole computer has app set: a right in one workspace does not count for it.
type site struct {
	workspace string
	app       bool
	ids       func(param string) []string
}

type teamKeyError struct {
	doing string
}

func (e teamKeyError) Error() string { return contract.TeamKeyRefusal(e.doing) }

func (teamKeyError) Is(target error) bool { return target == ErrDenied }

func inParams(p pubsdui.Params) func(string) []string {
	return func(param string) []string {
		if p[param] == "" {
			return nil
		}
		return []string{p[param]}
	}
}

// inArgs reads the ids of an argument: one text or a list of them. A key that differs only in case names nothing,
// since a plugin would decode it into the same field and act on an object that was not weighed.
func inArgs(args json.RawMessage) func(string) []string {
	return func(param string) []string {
		var fields map[string]json.RawMessage
		if json.Unmarshal(args, &fields) != nil {
			return nil
		}
		for key := range fields {
			if key != param && strings.EqualFold(key, param) {
				return nil
			}
		}
		var id string
		if json.Unmarshal(fields[param], &id) == nil && id != "" {
			return []string{id}
		}
		var ids []string
		if json.Unmarshal(fields[param], &ids) != nil {
			return nil
		}
		return ids
	}
}

func (s *Server) grantsOf(person string) []contract.Grant {
	if person == contract.PersonOwner || s.grants == nil {
		return nil
	}
	return s.grants(person)
}

func (s *Server) rightsIn(person, workspaceID string) []string {
	rights, _ := access.At(s.grantsOf(person), person, access.Place{Workspace: workspaceID})
	return rights
}

// seesWorkspace is the one answer to whether a person knows of a workspace: for a call, a list, an event and the catalog.
func (s *Server) seesWorkspace(person, workspaceID string) bool {
	return workspaceID != "" && slices.Contains(s.rightsIn(person, workspaceID), contract.RightMember)
}

// weigh gives the person the rights that count at the place. The rights that a plugin or a client sent are never read.
func (s *Server) weigh(by contract.Subject, at access.Place) contract.Subject {
	by.Rights, by.Boards = access.At(s.grantsOf(by.Person), by.Person, at)
	return by
}

func (s *Server) placeOf(ctx context.Context, by contract.Subject, at site, on *contract.On) (access.Place, error) {
	place := access.Place{Workspace: at.workspace, On: on}
	if at.app {
		place.Workspace = ""
	}
	if by.Person == contract.PersonOwner || on == nil || !on.Named() || !s.seesWorkspace(by.Person, place.Workspace) {
		return place, nil
	}
	var err error
	place.Boards, err = s.boardsOf(ctx, place.Workspace, on.Kind, at.ids(on.Param))
	return place, err
}

// boardsOf asks the Factory about each id on its own: one that it does not know must close the call, also beside known ones.
// The answer waits on a plugin, so no caller holds a lock. No answer is no refusal: the client keeps its page and tries again.
func (s *Server) boardsOf(ctx context.Context, workspaceID, kind string, ids []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(withLine(ctx, nil), boardsWait)
	defer cancel()
	var boards []string
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	for _, id := range ids {
		var got contract.AccessBoardsResult
		if err := s.pluginCommand(ctx, workspaceID, cmdid.FactoryAccessBoards, contract.AccessBoards{Kind: kind, IDs: []string{id}}, &got); err != nil {
			s.logger.Warn("ask for the boards of an object", "kind", kind, "err", err)
			return nil, fmt.Errorf("%w: the plugin that knows the boards did not answer; try again", ErrPluginUnavailable)
		}
		if len(got.Boards) == 0 {
			return nil, nil
		}
		boards = append(boards, got.Boards...)
	}
	return boards, nil
}

// mayRun checks a call and gives the subject with its rights at the place: a plugin gets that one.
// A call that a plugin makes for a person is checked by the right of the person, and not by "needs": ["local"], which is of the line of an app.
func (s *Server) mayRun(ctx context.Context, by contract.Subject, through string, at site, d demand) (contract.Subject, error) {
	who, err := s.weighCall(ctx, by, through, at, d)
	if err != nil && through != "" {
		s.logger.Warn("refused a call of a plugin", "plugin", through, "call", d.what, "own", d.own, "err", err)
	}
	return who, err
}

func (s *Server) weighCall(ctx context.Context, by contract.Subject, through string, at site, d demand) (contract.Subject, error) {
	needs := d.needs
	switch {
	case by.Person == "":
		return by, fmt.Errorf("%w: the call of %s names no person and no work of the plugin", ErrDenied, d.what)
	case len(d.from) > 0 && !slices.Contains(d.from, through):
		return by, fmt.Errorf("%w: only the plugins %v call %s", ErrDenied, d.from, d.what)
	case len(d.from) > 0:
		return s.weigh(by, access.Place{Workspace: at.workspace}), nil
	case through != "":
		needs = slices.DeleteFunc(slices.Clone(needs), func(need string) bool { return need == contract.NeedsLocal })
	case d.right == "" && fromFar(ctx):
		return by, fmt.Errorf("%w: %s is not open to another device", ErrDenied, d.what)
	}
	if at.workspace != "" && !s.seesWorkspace(by.Person, at.workspace) {
		return by, noRight(d)
	}
	place, err := s.placeOf(ctx, by, at, d.on)
	if err != nil {
		return by, err
	}
	by = s.weigh(by, place)
	err = access.Check(by, d.right, needs, place)
	switch {
	case errors.Is(err, access.ErrLocal):
		return by, needsError{computer: s.computer.Get().Name, what: d.what}
	case errors.Is(err, access.ErrTeamKey):
		return by, teamKeyError{doing: d.doing}
	case err != nil:
		return by, noRight(d)
	}
	return by, nil
}

func noRight(d demand) error {
	return fmt.Errorf("%w: %s needs the right %s", ErrDenied, d.what, d.right)
}

// offers reports whether the catalog of a workspace shows an entry. One on a card or a board is shown when the right counts on some board.
func (s *Server) offers(by contract.Subject, workspaceID, scope, right string, on *contract.On) bool {
	if by.Person == contract.PersonOwner {
		return true
	}
	if scope == sdui.ScopeApp {
		workspaceID = ""
	}
	if on != nil && on.Named() {
		on = &contract.On{Kind: contract.OnFilter}
	}
	place := access.Place{Workspace: workspaceID, On: on}
	return access.Check(s.weigh(by, place), right, nil, place) == nil
}

// workspaceFor gives a workspace as the person may know it: the folders are paths of the computer and need work.see.
func (s *Server) workspaceFor(person string, ws workspace.Workspace) (workspace.Workspace, bool) {
	if !s.seesWorkspace(person, ws.ID) {
		return workspace.Workspace{}, false
	}
	if !slices.Contains(s.rightsIn(person, ws.ID), contract.RightWorkSee) {
		ws.Folders = []workspace.Folder{}
	}
	return ws, true
}
