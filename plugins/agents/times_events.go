package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/turntimes"
)

const (
	actTimes        = "times"
	actTimesBack    = "timesBack"
	actTimesPick    = "timesPick"
	actTimesAll     = "timesAll"
	actTimesHelp    = "timesHelp"
	actTimesLongest = "timesLongest"

	timesSoon = 700 * time.Millisecond
)

var (
	errCallGone    = errors.New("This call is no longer in the chat")
	errTimesPage   = errors.New("unknown page of times")
	errTimesPick   = errors.New("unknown filter of times")
	errTimesColumn = errors.New("unknown column of times")

	timesColumns = []string{colTool, colCalls, colTotal, colMedian, colWas, colP95, colLongest, colFailed, colTokens}
)

type timesPlace struct {
	page  string
	phone bool
}

type timesOpenArgs struct {
	Session string `json:"session"`
	Turn    int    `json:"turn"`
}

type openEntry struct {
	Open openEntryTarget `json:"open"`
}

type openEntryTarget struct {
	Session string `json:"session"`
	Entry   string `json:"entry"`
}

func (a *app) timesOpenCommand(ctx context.Context, cmd pluginsdk.CommandRun, args timesOpenArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	page := timesPageID
	switch {
	case args.Turn < 0:
		return nil, errTimesTurnNo
	case args.Session != "":
		if s := a.session(args.Session); s != nil && s.snapshot().Workspace != cmd.WorkspaceID {
			return nil, fmt.Errorf("%w: %s", errNoSession, args.Session)
		}
		page = timesPrefix + args.Session
		a.setTimes(cmd.WorkspaceID, timesPlace{page: page}, func(st *timesState) { st.Turn = args.Turn })
	case args.Turn > 0:
		return nil, errTimesTurn
	}
	return nil, a.open(ctx, cmd.WorkspaceID, page)
}

func (a *app) timesEvent(ctx context.Context, ev pluginsdk.UIEvent, place timesPlace) (any, error) {
	if ev.Agent || a.session(ev.Caller) != nil {
		return nil, errUserAction
	}
	page, name, ok := splitTimesNode(ev.NodeID)
	if ok {
		place.page = page
	}
	var change func(*timesState)
	switch ev.Action {
	case actTimesBack:
		return nil, a.open(ctx, ev.WorkspaceID, strings.TrimPrefix(place.page, timesPrefix))
	case actTimesLongest:
		row, err := itemID(ev)
		if err != nil {
			return nil, err
		}
		return a.openLongest(ctx, ev.WorkspaceID, place, row)
	case actTimesStop:
		id, err := itemID(ev)
		if err != nil {
			return nil, err
		}
		return a.openStop(ctx, ev.WorkspaceID, place, id)
	case actTimesPick:
		value, err := itemID(ev)
		if err != nil {
			return nil, err
		}
		if change, err = timesPick(place.page, name, value); err != nil {
			return nil, err
		}
	case actTimesAll:
		change = func(st *timesState) { st.Filter = turntimes.Filter{Days: st.Filter.Days} }
	case actTimesHelp:
		change = func(st *timesState) { st.Open[timesHelp] = !st.Open[timesHelp] }
	case "sort":
		var by sdui.Sort
		if err := json.Unmarshal(ev.Value, &by); err != nil || !slices.Contains(timesColumns, by.Column) {
			return nil, errTimesColumn
		}
		change = func(st *timesState) { st.Sort = by }
	case "expand", "collapse":
		id, err := itemID(ev)
		if err != nil || !strings.HasPrefix(id, timesGroupRow) && !strings.HasPrefix(id, timesStopRow) {
			return nil, err
		}
		change = func(st *timesState) { st.Open[id] = ev.Action == "expand" }
	default:
		return nil, nil
	}
	key := timesKeyOf(ev.WorkspaceID, place.page, a.setTimes(ev.WorkspaceID, place, change))
	if _, ready := a.times.report(key); !ready {
		soon, cancel := context.WithTimeout(ctx, timesSoon)
		defer cancel()
		_, _ = a.times.want(soon, key)
	}
	a.kick(ev.WorkspaceID)
	return nil, nil
}

func (a *app) timesSidebarEvent(ev pluginsdk.UIEvent) (any, error) {
	if ev.Agent || a.session(ev.Caller) != nil {
		return nil, errUserAction
	}
	if ev.Action != actSelect {
		return nil, nil
	}
	id, err := itemID(ev)
	if err != nil {
		return nil, err
	}
	if !timesPageOf(id) {
		return nil, fmt.Errorf("%w: %s", errTimesPage, id)
	}
	p := a.workspaceState(ev.WorkspaceID)
	a.uiMu.Lock()
	p.timesPage = id
	a.uiMu.Unlock()
	a.kick(ev.WorkspaceID)
	return nil, nil
}

func (a *app) openLongest(ctx context.Context, workspace string, place timesPlace, row string) (any, error) {
	report, _ := a.times.report(timesKeyOf(workspace, place.page, a.timesOf(workspace, place)))
	tools, name := report.Tools, strings.TrimPrefix(row, timesToolRow)
	if inner, ok := strings.CutPrefix(row, timesInnerRow); ok {
		tools, name = report.Inner, inner
	}
	i := slices.IndexFunc(tools, func(t turntimes.ToolStat) bool { return t.Name == name })
	if i < 0 || tools[i].Longest == nil || !a.timesLinked(workspace)(tools[i].Longest.Session) {
		return nil, errCallGone
	}
	longest := tools[i].Longest
	s, err := a.lookup(workspace, longest.Session)
	if err != nil {
		return nil, errCallGone
	}
	if place.phone {
		en, err := s.shownCall(longest.Call)
		if err != nil {
			return nil, err
		}
		return openEntry{Open: openEntryTarget{Session: longest.Session, Entry: en.ID}}, nil
	}
	if err := a.anchorCall(workspace, s, longest.Call); err != nil {
		return nil, err
	}
	return nil, a.reveal(ctx, workspace, longest.Session, a.openSession)
}

func (a *app) anchorCall(workspace string, s *session, call string) error {
	en, err := s.shownCall(call)
	if err != nil {
		return err
	}
	sid := s.snapshot().ID
	s.showTranscript(true, true)
	st := a.sessionState(workspace, sid)
	current := s.currentTurn()
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st.anchor, st.anchorTurn, st.anchorBy = sid+"/tool/"+en.ID, current, anchoredByJump
	st.anchorRev++
	st.window.reveal = entryKey(en)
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
		for sub.parent != nil {
			sub = sub.parent
		}
		return sub.entry
	}
	return nil
}

func (a *app) renderTimes(ctx context.Context, p *workspaceUI, w pluginsdk.Workspace, slots []string) error {
	if !slices.Contains(slots, timesSidebarSlot) && !slices.Contains(slots, timesMainSlot) {
		return nil
	}
	page := a.phoneTimesPage(w.ID)
	title := timesTitle
	if s := a.session(strings.TrimPrefix(page, timesPrefix)); s != nil {
		title = cmp.Or(texts.FirstLine(s.snapshot().Title), newSessionLabel)
	}
	if err := a.push(ctx, p, w.ID, timesSidebarSlot, timesSidebar(page, title)); err != nil {
		return err
	}
	return a.push(ctx, p, w.ID, timesMainSlot, a.timesNode(w, timesPlace{page: page, phone: true}))
}

func (a *app) phoneTimesPage(workspace string) string {
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return cmp.Or(p.timesPage, timesPageID)
}

func (a *app) timesNode(w pluginsdk.Workspace, place timesPlace) sdui.Node {
	sc := timesScreen{Page: place.page, Phone: place.phone, State: a.timesOf(w.ID, place), Workspace: w.Name, Linked: a.timesLinked(w.ID), Named: a.timesNamed(w.ID), Loc: time.Local}
	if sid, ok := strings.CutPrefix(place.page, timesPrefix); ok {
		if s := a.session(sid); s != nil {
			rec := s.snapshot()
			if rec.Workspace != w.ID {
				return sdui.Empty(errNoSession.Error())
			}
			sc.Session = &rec
		}
	}
	sc.Report, sc.Ready = a.times.report(timesKeyOf(w.ID, place.page, sc.State))
	sc.Reading.Read, sc.Reading.Of = a.times.progress()
	return timesPage(sc)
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

func (a *app) timesOf(workspace string, place timesPlace) timesState {
	return a.setTimes(workspace, place, func(*timesState) {})
}

func (a *app) setTimes(workspace string, place timesPlace, change func(*timesState)) timesState {
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st, ok := p.times[place]
	if !ok {
		st = newTimesState()
	}
	st.Open = maps.Clone(st.Open)
	change(&st)
	if p.times == nil {
		p.times = map[timesPlace]timesState{}
	}
	p.times[place] = st
	return st
}

func (a *app) timesShown(key reportKey) bool {
	p := a.workspaceState(key.Workspace)
	for _, slot := range a.shownSlots(key.Workspace) {
		place := timesPlace{}
		switch kind, id, _ := parseViewSlot(slot); {
		case kind != "":
			place.page = id
		case slot == timesMainSlot:
			place = timesPlace{page: a.phoneTimesPage(key.Workspace), phone: true}
		case slot == mainSlot:
			a.uiMu.Lock()
			place.page = p.selected
			a.uiMu.Unlock()
		}
		if timesPageOf(place.page) && timesKeyOf(key.Workspace, place.page, a.timesOf(key.Workspace, place)) == key {
			return true
		}
	}
	return false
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

func timesButton(sid string) sdui.Node {
	return sdui.WithOverflow(sdui.WithShortcut(sdui.WithAction(sdui.Button(sid+"/"+actTimes, timesTitle, timesIcon), actTimes), timesKey))
}
