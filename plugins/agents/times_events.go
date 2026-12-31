package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	actTimes        = "times"
	actTimesBack    = "timesBack"
	actTimesPick    = "timesPick"
	actTimesAll     = "timesAll"
	actTimesHelp    = "timesHelp"
	actTimesLongest = "timesLongest"
)

var (
	errCallGone    = errors.New("This call is no longer in the chat")
	errTimesPick   = errors.New("unknown filter of times")
	errTimesColumn = errors.New("unknown column of times")

	timesColumns = []string{colTool, colCalls, colTotal, colMedian, colWas, colP95, colLongest, colFailed, colTokens}
)

type timesOpenArgs struct {
	Session string `json:"session"`
	Turn    int    `json:"turn"`
}

func (a *app) timesOpenCommand(ctx context.Context, cmd pluginsdk.CommandRun, args timesOpenArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	params := sdui.Params{}
	if args.Turn < 0 {
		return nil, errTimesTurnNo
	}
	if args.Session != "" {
		if _, err := a.lookup(cmd.WorkspaceID, args.Session); err != nil {
			return nil, pluginsdk.ErrGone
		}
		params["session"] = args.Session
		if args.Turn > 0 {
			params["turn"] = strconv.Itoa(args.Turn)
		}
	} else if args.Turn > 0 {
		return nil, errTimesTurn
	}
	return nil, a.host.ShowPlace(ctx, cmd.WorkspaceID, routeTimesPage, params)
}

func (a *app) anchorCall(workspace string, s *session, call string) error {
	en, err := s.shownCall(call)
	if err != nil {
		return err
	}
	a.anchorEntry(workspace, s, en)
	return nil
}

func (s *session) shownCall(call string) (*entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	en := s.toolEntryLocked("", call)
	if en == nil {
		en = s.innerCallLocked(call)
	}
	if en == nil || en.Hidden {
		return nil, errCallGone
	}
	return &entry{Kind: en.Kind, ID: en.ID}, nil
}

func (s *session) innerCallLocked(call string) *entry {
	for agent, sub := range s.subagents {
		if s.toolEntryLocked(agent, call) == nil {
			continue
		}
		return sub.row()
	}
	return nil
}

func (a *app) timesLinked(workspace string) func(string) bool {
	known := map[string]bool{}
	return func(id string) bool {
		linked, seen := known[id]
		if seen {
			return linked
		}
		if s := a.session(id); s != nil {
			rec := s.snapshot()
			linked = rec.Workspace == workspace && !rec.isAside()
		}
		known[id] = linked
		return linked
	}
}

func (a *app) timesNamed(workspace string) func(string) (string, bool) {
	return func(id string) (string, bool) {
		s := a.session(id)
		if s == nil {
			return "", false
		}
		rec := s.snapshot()
		return cmp.Or(texts.FirstLine(rec.Title), newSessionLabel), rec.Workspace == workspace
	}
}

func timesKeyOf(workspace, page string, st timesState) reportKey {
	if sid, ok := strings.CutPrefix(page, timesPrefix); ok {
		return reportKey{Workspace: workspace, Session: sid, Turn: st.Turn}
	}
	return reportKey{Workspace: workspace, Filter: st.Filter}
}

func timesPick(page, name, value string) (func(*timesState), error) {
	number, err := strconv.Atoi(value)
	switch {
	case page != timesPageID && name == timesTurnNode && err == nil && number >= 0:
		return func(st *timesState) { st.Turn = number }, nil
	case page != timesPageID:
	case name == timesDaysNode && (number == timesDays || number == timesDaysLong):
		return func(st *timesState) { st.Filter.Days = number }, nil
	case name == timesAgentNode:
		return func(st *timesState) { st.Filter.Agent = value }, nil
	case name == timesModelNode:
		return func(st *timesState) { st.Filter.Model = value }, nil
	}
	return nil, fmt.Errorf("%w: %s %s", errTimesPick, name, value)
}

func splitTimesNode(id string) (page, name string, ok bool) {
	page, name, ok = strings.Cut(id, "/")
	return page, name, ok && timesPageOf(page)
}
