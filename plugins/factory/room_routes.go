package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

var roomRoutes = []string{screenTeam, screenCouncil, screenWorkflow, screenAgent, screenDay, screenHowTo}

var errRoomChanged = pluginsdk.Stale(errors.New("This form has changed. Check the current values before saving."), nil)

type profileVersion struct{}

// room is one route of the settings of a board and its agents. Each route has its own type, whose fields are the picks that travel in its address.
// Only picks travel there. open builds the base of each form from the named record on every read, and a submit must match the version first shown.
type room interface {
	// open finds the record of the route, sets the page and its version, and shows the form of the address.
	open(ctx context.Context, s *roomScene, p sdui.Params) error
	draw(ctx context.Context, s roomScene, mac bool) sdui.Node
	// place is the address of the page as it is now, and the picks in it.
	place(s roomScene, p sdui.Params, mac bool) (place, room)
	// send adds to a submit button what the form holds outside its fields.
	send(s roomScene, n sdui.Node, action string, value map[string]any)
	// submit checks the values of a send and puts them into the form. The version is checked before it.
	submit(s roomScene, ev pluginsdk.UIEvent) error
	act(ctx context.Context, s roomScene, ev pluginsdk.UIEvent, mac bool) (any, error)
}

// roomPicks are the picks that every room has: the cursors and the open part of its lists.
type roomPicks struct {
	Cursor   string   `json:"cursor,omitempty"`
	Panel    string   `json:"panel,omitempty"`
	Row      string   `json:"row,omitempty"`
	Expanded bool     `json:"expanded,omitempty"`
	Lines    []string `json:"lines,omitempty"`
}

func roomOf(route string) room {
	switch route {
	case screenTeam, screenCouncil:
		return &teamRoom{}
	case screenWorkflow:
		return &workflowRoom{}
	case screenAgent:
		return &agentRoom{}
	case screenDay:
		return &dayRoom{}
	case screenHowTo:
		return &howtoRoom{}
	}
	return nil
}

func (a *app) addRooms(h *pluginsdk.Host) {
	for _, route := range roomRoutes {
		h.Route(route, a.roomScreen)
		for _, act := range roomEvents[route] {
			h.On(route, act, a.roomPress)
		}
	}
}

type roomScene struct {
	*app
	ws, id, route, title, stamp string
	b                           Board
	room                        room
}

func roomBoardStamp(b Board) string { return revisionOf(b.ID, b.Edit, b.Roles, b.Steps, b.Pending) }

func (a *app) room(ctx context.Context, ws, route string, p sdui.Params, person string) (roomScene, error) {
	if err := a.ensureScreens(ctx, ws); err != nil {
		return roomScene{}, err
	}
	a = a.seenBy(ctx, ws, person).here(p[paramBoard])
	v := &cardVisit{Forms: map[string]pageForm{}, Folds: map[string]bool{}, Cursors: map[string]string{}}
	s := roomScene{app: &app{appState: a.appState, visit: v, me: a.me}, ws: ws, route: route, title: "Factory", room: roomOf(route)}
	if s.room == nil {
		return s, errNoPage
	}
	if raw := p["picks"]; raw != "" && json.Unmarshal([]byte(raw), s.room) != nil {
		return s, errNoPage
	}
	if strings.ContainsAny(p[paramBoard]+p[paramAgent]+p["day"], "?:/") {
		return s, pluginsdk.ErrGone
	}
	if err := s.room.open(ctx, &s, p); err != nil {
		return s, err
	}
	v.seen = cmp.Or(p["seen"], s.stamp)
	return s, nil
}

func (s *roomScene) openBoard(board string) error {
	if board == "" || derivedBoard(board) {
		return pluginsdk.ErrGone
	}
	b, ok := s.store.board(s.ws, board)
	if !ok {
		return pluginsdk.ErrGone
	}
	s.b, s.title, s.stamp = b, b.Title, roomBoardStamp(b)
	return nil
}

func (x roomPicks) form(p sdui.Params) pageForm {
	return pageForm{Kind: p[paramForm], Step: p["role"], At: p["step"], Cursor: x.Row, Lines: x.Lines}
}

// show hands the form and the cursors to the views, which read them by the id of the page.
func (s roomScene) show(f pageForm, x roomPicks) {
	v := s.visit
	v.Forms[s.id], v.Folds[s.id] = f, x.Expanded
	v.Cursors[s.id], v.Cursors[s.id+panelSuffix], v.Cursors[s.id+roleCursor] = x.Cursor, x.Panel, x.Row
}

func (s roomScene) shown() (pageForm, roomPicks) {
	v := s.visit
	f := v.Forms[s.id]
	return f, roomPicks{Cursor: v.Cursors[s.id], Panel: v.Cursors[s.id+panelSuffix], Row: cmp.Or(f.Cursor, v.Cursors[s.id+roleCursor]), Expanded: v.Folds[s.id], Lines: f.Lines}
}

// address is the place of a form. While the same form stays open it keeps the version that was first shown.
func (s roomScene) address(route string, p sdui.Params, f pageForm, stays bool) place {
	params := sdui.Params{paramBoard: p[paramBoard], paramAgent: p[paramAgent], paramView: p[paramView], paramForm: f.Kind, "role": f.Step, "step": f.At}
	if f.Kind != "" && route == s.route && (stays || f.Kind == p[paramForm]) {
		params["seen"] = s.visit.seen
	}
	return place{route, params}
}

func (s roomScene) place(p sdui.Params, mac bool) place {
	at, picks := s.room.place(s, p, mac)
	if raw, _ := json.Marshal(picks); string(raw) != "{}" {
		at.Params["picks"] = string(raw)
	}
	return at.trim()
}

func (a *app) roomScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	s, err := a.room(ctx, r.WorkspaceID, r.Route, r.Params, r.Person)
	if err != nil {
		return sdui.Screen{}, err
	}
	s.warm()
	draw := func(mac bool) sdui.Node {
		n := goesDirect(s.forReader(r.Route, s.id, s.room.draw(ctx, s, mac)), s.b.ID)
		return cardNodesFor(s.buttons(n), !mac, "")
	}
	tree := sdui.VStack(forInput(draw(true), "pointer"), forInput(sdui.VStack(draw(false)), "touch"))
	return sdui.Screen{Tree: tree, State: s.visit.state, Meta: sdui.ScreenMeta{Title: s.title}}, nil
}

func roomSubmit(action string) bool {
	switch action {
	case actionApply, actionMake, actionSave, actionNoteSave, actionTextsApply, actionChangeSend, actionSwitchOn, actionDayRun, actionDayUndo, actionLessonBack, actionRuleAdd:
		return true
	}
	return false
}

func (s roomScene) warm() {
	switch s.route {
	case screenWorkflow:
		if s.visit.Forms[s.id].Kind == formBranches {
			s.warmIdea(s.ws)
		}
	case screenAgent, screenTeam, screenCouncil:
	default:
		return
	}
	if s.ui == nil || s.uiHost == nil || s.exec == nil {
		return
	}
	s.ui.warms.Go("rooms/"+s.ws, func() {
		ctx, cancel := context.WithTimeout(ownContext("the list of models is the same for all"), runtimeTimeout+time.Second)
		defer cancel()
		was := s.cachedRuntimes(s.ws)
		s.warmRuntimes(ctx, s.ws)
		if !reflect.DeepEqual(was, s.cachedRuntimes(s.ws)) {
			s.touch(s.ws, "", "")
		}
	})
}

func (s roomScene) buttons(n sdui.Node) sdui.Node {
	action, _ := n.Props["action"].(string)
	if (n.Type == "button" || n.Type == "form") && roomSubmit(action) && len(n.On) == 0 {
		n = withSeen(n, action, s.visit.seen)
		for _, act := range n.On {
			s.room.send(s, n, action, act.Value.(map[string]any))
		}
	}
	for i, c := range n.Children {
		n.Children[i] = s.buttons(c)
	}
	return n
}

// submit refuses a send from a page that is not the current one. The form of the branches of a board carries the values it was made from and checks them itself.
func (s roomScene) submit(ev pluginsdk.UIEvent) error {
	if ev.Action == actionApply && s.route == screenWorkflow {
		if ev.Params[paramForm] == formMerge && s.visit.seen != s.stamp {
			return errRoomChanged
		}
		return nil
	}
	if !roomSubmit(ev.Action) {
		return nil
	}
	if ev.Seen != s.stamp || s.visit.seen != s.stamp {
		return errRoomChanged
	}
	return s.room.submit(s, ev)
}

func hasFields(fields map[string]string, ids ...string) bool {
	for _, id := range ids {
		if _, ok := fields[id]; !ok {
			return false
		}
	}
	return true
}

func (a *app) roomPress(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	s, err := a.room(ctx, ev.WorkspaceID, ev.Route, ev.Params, "")
	if err != nil {
		return sdui.Result{}, err
	}
	kind, _ := pageOf(s.id)
	mac := !cleanTouch(&ev)
	if !pressedByUser(ev) {
		return sdui.Result{}, errUserOnly
	}
	if err := s.mayKey(kind, ev); err != nil {
		return sdui.Result{}, err
	}
	if nav, done, err := s.leave(ev); done || err != nil {
		return sdui.Result{Nav: nav}, err
	}
	if err = s.submit(ev); err != nil {
		return sdui.Result{}, err
	}
	if ev.Action == actionSave {
		ctx = context.WithValue(ctx, profileVersion{}, s.stamp)
	}
	ctx = context.WithValue(ctx, originKey{}, s.id)
	if act := s.boardAct(ev.Action); act != nil {
		nav, err := act(scene{app: s.app, ws: s.ws, id: s.id, route: s.route, b: s.b, params: ev.Params}, ctx, ev)
		return sdui.Result{Nav: nav}, err
	}
	before := s.place(ev.Params, mac)
	out, err := s.press(ctx, ev, mac)
	if err != nil {
		return sdui.Result{}, err
	}
	v := s.visit
	if err = v.follow(s.app, s.ws, out); err != nil {
		return sdui.Result{}, err
	}
	if v.nav == nil {
		after := s.place(ev.Params, mac)
		if !maps.Equal(before.Params, after.Params) || before.Route != after.Route {
			v.nav = navInstead(after)
		}
	}
	return sdui.Result{Nav: v.nav}, nil
}

// leave answers the presses that only go to another page and need nothing of this one.
func (s roomScene) leave(ev pluginsdk.UIEvent) (nav *sdui.Nav, done bool, err error) {
	switch ev.Action {
	case actionKey:
		combo, _ := stringValue(ev.Value)
		target := viewKeyTarget(combo, s.b.ID)
		if s.b.ID == "" || target == "" {
			return nil, false, nil
		}
		at, ok := s.routeOf(s.ws, target)
		if !ok {
			return nil, true, errNoPage
		}
		return navInstead(at), true, nil
	case actionBack:
		return &sdui.Nav{Pop: true}, true, nil
	case actionOpenSession, actionRevealSession:
		run, err := stringValue(ev.Value)
		if err != nil {
			return nil, true, err
		}
		return navTo(place{screenSession, sdui.Params{"session": run}}), true, nil
	}
	return nil, false, nil
}

// ownsOpen says that the rows of the page are its own steps and rules, not pages to open.
func (s roomScene) ownsOpen() bool { return s.route == screenWorkflow || s.route == screenHowTo }

func (s roomScene) boardAct(action string) sceneAct {
	if s.b.ID == "" || action == actionOpen && s.ownsOpen() {
		return nil
	}
	return withBoardActs(nil)[action]
}

func (s roomScene) press(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	if ev.Action == actionOpenCard || ev.Action == actionOpenDoc || ev.Action == actionOpen && !s.ownsOpen() {
		return s.act(ctx, ev, s.id, mac)
	}
	return s.room.act(ctx, s, ev, mac)
}

var roomEvents = func() map[string][]string {
	common := []string{actionKey, actionBack, actionOpen, actionOpenCard, actionOpenSession, actionRevealSession}
	board := slices.Concat(common, []string{actionView, actionAutomation, actionTrial, actionExport, actionSwitchOff})
	team := slices.Concat(board, []string{actionTeamRow, actionNewAgent, actionNewRole, actionMake, actionAdd, actionTeamBack, actionRoleChange, actionCloseForm, actionChoose, actionApply, actionTextsApply, actionTextsCompare, actionVoteRule, actionVoters})
	return map[string][]string{
		screenTeam: team, screenCouncil: team,
		screenWorkflow: slices.Concat(board, []string{actionChangeSend, actionChangeForm, actionSwitchOn, actionChoose, actionMergeWho, actionMergeAfter, actionRuleAdd, actionCloseForm, actionEntry, actionSelect, actionApply}),
		screenAgent:    slices.Concat(common, []string{actionProfileRow, actionProfileBack, actionEditOpen, actionNoteOpen, actionNoteEdit, actionNoteSave, actionNoteUndo, actionNoteAccept, actionNotesAccept, actionNoteRemove, actionNoteTranscript, actionNoteDay, actionRetro, actionCloseForm, actionSave}),
		screenDay:      slices.Concat(common, []string{actionDayRun, actionDayUndo, actionDayTalk, actionDayRow, actionDayPick, actionDayTidy, actionDaySession, actionPickAgent, actionPickProblem, actionPickRole, actionLessonBack, actionSort, actionSelect}),
		screenHowTo:    {actionKey, actionBack, actionChangeSend, actionCloseForm},
	}
}()
