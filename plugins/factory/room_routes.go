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

const screenTeamReply = "factory.teamreply"

var roomRoutes = []string{screenTeam, screenCouncil, screenPeople, screenWorkflow, screenAgent, screenDay, screenLink, screenServer, screenHowTo}
var errRoomChanged = pluginsdk.Stale(errors.New("This form has changed. Check the current values before saving."), nil)

type profileVersion struct{}

func (a *app) addRooms(h *pluginsdk.Host) {
	h.Route(screenTeamReply, a.teamReplyScreen)
	for _, route := range roomRoutes {
		h.Route(route, a.roomScreen)
		for _, act := range roomEvents[route] {
			h.On(route, act, a.roomPress)
		}
	}
}

// Only picks travel in the address. Rebuild the base of each form from the
// named record on every read. A submit must match the version first shown.
type roomPicks struct {
	Cursor     string           `json:"cursor,omitempty"`
	Panel      string           `json:"panel,omitempty"`
	Row        string           `json:"row,omitempty"`
	Expanded   bool             `json:"expanded,omitempty"`
	Workers    *[]Address       `json:"workers,omitempty"`
	MoreAgents bool             `json:"agents,omitempty"`
	MoreModels bool             `json:"models,omitempty"`
	Seats      *councilSettings `json:"seats,omitempty"`
	Others     bool             `json:"others,omitempty"`
	Day        *dayDraft        `json:"day,omitempty"`
	Merge      *mergeDraft      `json:"merge,omitempty"`
	Ends       string           `json:"ends,omitempty"`
	Lines      []string         `json:"lines,omitempty"`
}
type roomScene struct {
	*app
	ws, id, route, title, stamp string
	b                           Board
	link                        *watched
}

func roomBoardStamp(b Board) string { return revisionOf(b.ID, b.Edit, b.Roles, b.Steps, b.Pending) }

func (a *app) room(ctx context.Context, ws, route string, p sdui.Params) (roomScene, error) {
	if err := a.ensureScreens(ctx, ws); err != nil {
		return roomScene{}, err
	}
	v := &cardVisit{Forms: map[string]pageForm{}, Folds: map[string]bool{}, Cursors: map[string]string{}}
	s := roomScene{app: &app{appState: a.appState, visit: v}, ws: ws, route: route, title: "Factory"}
	var x roomPicks
	if raw := p["picks"]; raw != "" && json.Unmarshal([]byte(raw), &x) != nil {
		return s, errNoPage
	}
	board := p[paramBoard]
	if strings.ContainsAny(board+p[paramAgent]+p["day"], "?:/") {
		return s, pluginsdk.ErrGone
	}
	f := pageForm{Kind: p[paramForm], Step: p["role"], At: p["step"], About: p["subject"], Cursor: x.Row, Lines: x.Lines}
	switch route {
	case screenTeam, screenPeople, screenCouncil:
		s.id = teamPage(board)
	case screenWorkflow:
		s.id = howtoPage(board)
		if f.At != "" {
			s.id = stepPage(board, f.At)
			x.Cursor = rowStep + f.At
		}
	case screenHowTo:
		s.id = howtoPage(boardNew)
	case screenServer:
		s.id = serverPage(board)
		if board == "" || p[paramView] == kindMove {
			s.id = movePage(cmp.Or(board, boardNew))
		}
	case screenAgent:
		s.id = agentPage(p[paramAgent], board)
	case screenLink:
		s.id = pageLink
		f.Kind = formLink
		f.Code = p["link"]
	case screenDay:
		d, ok := a.dayOf(ws, p["day"])
		if !ok {
			return s, pluginsdk.ErrGone
		}
		s.stamp = revisionOf(d)
		switch p[paramView] {
		case "":
			s.id = dayPage(d.ID)
		case kindDayTalk:
			s.id = talkPage(d.ID, p["problem"], p[paramAgent])
		case kindDayTidy:
			s.id = tidyPage(d.ID, p["role"])
		default:
			return s, errNoPage
		}
		f = pageForm{Kind: kindDay}
		if x.Day != nil {
			f.Day = *x.Day
		}
		v.Forms[phoneForm+s.id] = f
	default:
		return s, errNoPage
	}
	if route == screenTeam || route == screenWorkflow || route == screenPeople || route == screenCouncil || board != "" && (route == screenAgent || route == screenServer) {
		if board == "" || derivedBoard(board) {
			return s, pluginsdk.ErrGone
		}
		if w := a.linkOf(ws, s.id); w != nil {
			s.link = w
			reader := w.viewer()
			if reader == nil {
				s.app = &app{appState: a.appState, visit: v}
				return s, nil
			}
			if route == screenServer || route == screenPeople || route == screenCouncil || f.Kind != "" && f.Kind != formRole {
				return s, errWatchOnly
			}
			s.app = &app{appState: reader.appState, visit: v}
		}
		b, ok := s.store.board(ws, board)
		if !ok {
			return s, pluginsdk.ErrGone
		}
		s.b, s.title = b, b.Title
		s.stamp = roomBoardStamp(b)
		if route == screenTeam || route == screenCouncil {
			s.stamp = revisionOf(s.stamp, s.store.agents(ws))
		}
		if route == screenServer || route == screenPeople {
			sh, _ := s.store.share(ws, board)
			s.stamp = revisionOf(s.stamp, sh)
			if route == screenServer {
				s.stamp = revisionOf(s.stamp, s.hostTeams())
			}
		}
	}
	if route == screenAgent {
		ag, ok := s.store.agent(ws, p[paramAgent])
		if !ok {
			return s, pluginsdk.ErrGone
		}
		s.title, s.stamp = ag.Name, revisionOf(ag)
		if f.Kind == formNote && f.Step != "" {
			notes, _ := s.profileNotes(ag)
			i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == f.Step })
			if i < 0 {
				return s, pluginsdk.ErrGone
			}
			s.stamp = revisionOf(ag.ID, notes[i])
		}
	}
	if route == screenTeam || route == screenCouncil || route == screenPeople {
		r, ok := roleOf(s.b, f.Step)
		if f.Step != "" && !ok && f.Kind != formResult {
			return s, pluginsdk.ErrGone
		}
		switch f.Kind {
		case formRole, formFill, formTexts, formExperts, formDecides:
			if !ok {
				return s, pluginsdk.ErrGone
			}
		}
		switch f.Kind {
		case formFill, formNewAgent:
			if ok {
				f.Base = s.workers(ws, r)
				f.Draft = slices.Clone(f.Base)
				if x.Workers != nil {
					f.Draft = *x.Workers
				}
				f.MoreAgents, f.MoreModels = x.MoreAgents, x.MoreModels
			}
		case formTexts:
			f.Texts = s.newTextsForm(s.b, r).Texts
		case formExperts, formDecides:
			step, ok := stepOf(s.b, f.At)
			if !ok || step.Role != f.Step || councilBlocked(step, f.Kind) != "" {
				return s, pluginsdk.ErrGone
			}
			f.Council = newCouncilDraft(step)
			if x.Seats != nil {
				f.Council.Now, f.Council.Others = *x.Seats, x.Others
			}
		}
	}
	if route == screenWorkflow {
		switch f.Kind {
		case formMerge, formRule:
			f.Merge = newMergeForm(s.b).Merge
			if x.Merge != nil {
				f.Merge.Now = x.Merge.Now
				f.Merge.Now.Ends = x.Ends
				f.Merge.Off = x.Merge.Off
				f.Merge.Rule = x.Merge.Rule
			}
		case formBranches:
			f = newBranchesForm(s.b)
		}
	}
	if route == screenDay && p["role"] != "" {
		day, _ := s.dayScene(ws, s.id, strings.TrimPrefix(s.id, kindDayTidy+":"), true)
		if !slices.ContainsFunc(day.tidyPicks(ctx), func(pick tidyPick) bool { return pick.id == p["role"] }) {
			return s, pluginsdk.ErrGone
		}
	}
	if route == screenDay && p[paramView] == kindDayTalk {
		_, ref := pageOf(s.id)
		talk, ok := s.talkScene(ws, s.id, ref, true)
		if !ok || talk.problem != p["problem"] || talk.agent != p[paramAgent] {
			return s, pluginsdk.ErrGone
		}
	}
	if s.stamp == "" {
		s.stamp = revisionOf(route, s.id, f.Code)
	}
	v.seen = cmp.Or(p["seen"], s.stamp)
	v.Cursors[s.id], v.Cursors[s.id+panelSuffix], v.Cursors[s.id+roleCursor] = x.Cursor, x.Panel, x.Row
	v.Folds[s.id] = x.Expanded
	v.Forms[s.id] = f
	return s, nil
}

func (s roomScene) place(p sdui.Params, mac bool) place {
	v, id := s.visit, s.id
	f := v.Forms[id]
	x := roomPicks{Cursor: v.Cursors[id], Panel: v.Cursors[id+panelSuffix], Row: cmp.Or(f.Cursor, v.Cursors[id+roleCursor]), Expanded: v.Folds[id], Lines: f.Lines}
	route := s.route
	if route == screenTeam || route == screenPeople || route == screenCouncil {
		route = screenTeam
		if isPeopleForm(f.Kind) {
			route = screenPeople
		} else if isCouncilForm(f.Kind) {
			route = screenCouncil
		}
	}
	params := sdui.Params{paramBoard: p[paramBoard], paramAgent: p[paramAgent], paramView: p[paramView], paramForm: f.Kind, "role": f.Step, "step": f.At, "subject": f.About}
	switch f.Kind {
	case formFill, formNewAgent:
		draft := append([]Address{}, f.Draft...)
		x.Workers = &draft
		x.MoreAgents, x.MoreModels = f.MoreAgents, f.MoreModels
	case formExperts, formDecides:
		x.Seats = &f.Council.Now
		x.Others = f.Council.Others
	case formMerge, formRule:
		x.Merge = &mergeDraft{Now: f.Merge.Now, Rule: f.Merge.Rule, Off: f.Merge.Off}
		x.Ends = f.Merge.Now.Ends
	}
	switch route {
	case screenDay:
		params = maps.Clone(p)
		if params == nil {
			params = sdui.Params{}
		}
		if !mac {
			f = v.Forms[phoneForm+id]
		}
		x.Day = &f.Day
	case screenLink:
		params = sdui.Params{"link": f.Code}
	}
	sameWorkers := (f.Kind == formFill || f.Kind == formNewAgent) && (p[paramForm] == formFill || p[paramForm] == formNewAgent) && f.Step == p["role"]
	sameMerge := merging(f) && (p[paramForm] == formMerge || p[paramForm] == formRule)
	if f.Kind != "" && route != screenDay && route != screenLink && route == s.route && (f.Kind == p[paramForm] || sameWorkers || sameMerge) {
		params["seen"] = v.seen
	}
	if raw, _ := json.Marshal(x); string(raw) != "{}" {
		params["picks"] = string(raw)
	}
	return place{route, params}.trim()
}

func (s roomScene) draw(ctx context.Context, mac bool) sdui.Node {
	kind, ref := pageOf(s.id)
	switch kind {
	case kindTeam:
		return s.teamView(s.ws, s.id, ref, mac)
	case kindAgent:
		return s.profileView(s.ws, s.id, ref, mac)
	case kindHowto:
		return s.howtoView(s.ws, s.id, ref, mac)
	case kindDay:
		return s.dayView(ctx, s.ws, s.id, ref, mac)
	case kindDayTalk:
		return s.dayTalkView(ctx, s.ws, s.id, ref, mac)
	case kindDayTidy:
		return s.dayTidyView(ctx, s.ws, s.id, ref, mac)
	case kindServer:
		return s.serverView(s.ws, s.id, ref)
	case kindMove:
		return s.moveView(s.ws, s.id, ref, mac)
	case pageLink:
		return s.linkView(ctx, s.ws, s.id, mac)
	}
	return sdui.Empty(textGone)
}

func (a *app) roomScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	s, err := a.room(ctx, r.WorkspaceID, r.Route, r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	if s.link == nil {
		s.warm()
	}
	draw := func(mac bool) sdui.Node {
		var n sdui.Node
		if s.link != nil {
			if s.b.ID == "" {
				n = a.linkedView(s.ws, s.id, s.link.status())
			} else {
				n = a.watchedTree(s.ws, s.id, s.link, s.app, func() sdui.Node { return s.draw(ctx, mac) })
			}
		} else {
			n = s.withOwnerStatus(s.ws, s.id, s.draw(ctx, mac))
		}
		n = goesDirect(n, s.b.ID)
		n = s.buttons(n)
		if ticket := r.Params["reply"]; ticket != "" {
			n = sdui.VStack(n, sdui.Embed(s.id+"/reply", screenTeamReply, sdui.Params{"reply": ticket}, sdui.MutedText("Waiting for the server…")))
		}
		return cardNodesFor(n, !mac, "")
	}
	tree := draw(true)
	if r.Route != screenServer {
		tree = sdui.VStack(forInput(tree, "pointer"), forInput(sdui.VStack(draw(false)), "touch"))
	}
	return sdui.Screen{Tree: tree, State: s.visit.state, Meta: sdui.ScreenMeta{Title: s.title}}, nil
}

func roomSubmit(action string) bool {
	switch action {
	case actionApply, actionMake, actionSave, actionNoteSave, actionTextsApply, actionLinkText, actionLinkGo, actionChangeSend, actionSwitchOn, actionDayRun, actionDayUndo, actionLessonBack, actionMoveBoard, actionMoveStop, actionTakeBack, actionTakeAlone, actionReplace, actionJoinLet, actionJoinRefuse, actionPersonRemove, actionInviteMake, actionInviteCancel, actionRuleAdd:
		return true
	}
	return false
}

func (s roomScene) warm() {
	switch s.route {
	case screenServer:
		s.countPapers(s.ws, s.b.ID, false)
		return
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
		ctx, cancel := context.WithTimeout(context.Background(), runtimeTimeout+time.Second)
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
	if n.Type == "button" || n.Type == "form" {
		if roomSubmit(action) {
			if len(n.On) == 0 {
				n = withSeen(n, action, s.visit.seen)
				for _, act := range n.On {
					value := act.Value.(map[string]any)
					f := s.visit.Forms[s.id]
					if action == actionApply || action == actionMake {
						value["workers"] = f.Draft
						if isCouncilForm(f.Kind) {
							value["council"] = f.Council.Now
							value["others"] = f.Council.Others
						}
					}
					if action == actionSave && f.Kind == formEdit {
						_, ref := pageOf(s.id)
						agent, _ := pageQuery(ref)
						if ag, ok := s.store.agent(s.ws, agent); ok && len(s.cardsChoiceOf(s.ws, ag).Boards) < 2 {
							value[s.id+"/form/per"] = cmp.Or(f.Per, ag.CardsPer, cardsPerAll)
						}
					}
					if action == actionMoveBoard {
						if hosts := s.hostTeams(); len(hosts) == 1 {
							value[s.id+"/form/server"] = hosts[0].URL
						}
					}
					if action == actionLinkGo {
						value["link"] = f.Code
					}
				}
			}
		}
	}
	for i, c := range n.Children {
		n.Children[i] = s.buttons(c)
	}
	return n
}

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
	f := s.visit.Forms[s.id]
	fields := fieldsValue(ev.Value)
	if ev.Action == actionMake || ev.Action == actionSave && f.Kind == formEdit {
		initial := f.Runtime
		if ev.Action == actionSave {
			ag, _ := s.store.agent(s.ws, ev.Params[paramAgent])
			initial = ag.Runtime
		}
		suffix := runtimeFieldSuffix(initial, fields[s.id+"/form/runtime"])
		keys := []string{"name", "roles", "runtime", "model" + suffix, "effort" + suffix, "instructions", "steps", "knowledge"}
		if ev.Action == actionSave {
			keys = append(keys, "cards", "per")
		}
		for _, key := range keys {
			if _, ok := fields[s.id+"/form/"+key]; !ok {
				return errNoPage
			}
		}
	}
	switch ev.Action {
	case actionApply, actionMake:
		var val struct {
			Workers []Address
			Council *councilSettings
			Others  bool
		}
		if json.Unmarshal(ev.Value, &val) != nil {
			return errNoPage
		}
		if isCouncilForm(f.Kind) && ev.Action == actionApply {
			if val.Council == nil {
				return errNoPage
			}
			f.Council.Now, f.Council.Others = *val.Council, val.Others
		} else {
			if ev.Action == actionMake && f.Kind != formNewAgent || ev.Action == actionApply && f.Kind != formFill {
				return errNoPage
			}
			var keys map[string]json.RawMessage
			_ = json.Unmarshal(ev.Value, &keys)
			if keys["workers"] == nil {
				return errNoPage
			}
			f.Draft = val.Workers
		}
	case actionSave:
		if f.Kind != formEdit && f.Kind != formTakeover {
			return errNoPage
		}
		if f.Kind == formTakeover {
			for _, key := range []string{takeLimit, takeQuestion} {
				if _, ok := fields[s.id+key]; !ok {
					return errNoPage
				}
			}
		}
	case actionNoteSave:
		if _, ok := fields[s.id+"/form/text"]; !ok || f.Kind != formNote {
			return errNoPage
		}
	case actionTextsApply:
		for _, step := range roleSteps(s.b, Role{ID: f.Step}) {
			if step.Instructions != "" {
				if _, ok := fields[f.Texts.field(s.id, keyOfStep+step.ID)]; !ok {
					return errNoPage
				}
			}
		}
		if _, ok := fields[f.Texts.field(s.id, keyOfRole)]; !ok || f.Kind != formTexts {
			return errNoPage
		}
	case actionLinkGo:
		if fields["link"] != f.Code {
			return errNoPage
		}
	case actionMoveBoard:
		if !slices.ContainsFunc(s.hostTeams(), func(t teamServer) bool { return t.URL == fields[s.id+"/form/server"] }) {
			return errNoPage
		}
	}
	s.visit.Forms[s.id] = f
	return nil
}

func (a *app) roomPress(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	ctx = withAction(ctx)
	s, err := a.room(ctx, ev.WorkspaceID, ev.Route, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	kind, ref := pageOf(s.id)
	touch := cleanTouch(&ev)
	if !teamUser(ev) {
		return sdui.Result{}, errUserOnlyTeam
	}
	if s.link != nil && ev.Action == actionLeave {
		nav, err := a.leaveBoard(ctx, ev, s.link.status())
		return sdui.Result{Nav: nav}, err
	}
	if s.link != nil && (s.b.ID == "" || !watchedPress(kind, ev)) || s.link == nil && s.onlyReads(s.ws, s.id, ev) {
		return sdui.Result{}, errWatchOnly
	}
	if ev.Action == actionKey {
		combo, _ := stringValue(ev.Value)
		if target := viewKeyTarget(combo, s.b.ID); s.b.ID != "" && target != "" {
			at, ok := s.routeOf(s.ws, target)
			if !ok {
				return sdui.Result{}, errNoPage
			}
			return sdui.Result{Nav: navInstead(at)}, nil
		}
	}
	if ev.Action == actionBack {
		return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
	}
	if ev.Action == actionOpenSession || ev.Action == actionRevealSession {
		run, err := stringValue(ev.Value)
		if err != nil {
			return sdui.Result{}, err
		}
		return sdui.Result{Nav: navTo(place{screenSession, sdui.Params{"session": run}})}, nil
	}
	if err = s.submit(ev); err != nil {
		return sdui.Result{}, err
	}
	if ev.Action == actionSave {
		ctx = context.WithValue(ctx, profileVersion{}, s.stamp)
	}
	ctx = context.WithValue(ctx, originKey{}, s.id)
	mac := !touch
	before := s.place(ev.Params, mac)
	var out any
	if act := withBoardActs(nil)[ev.Action]; act != nil && s.b.ID != "" && !(ev.Action == actionOpen && kind == kindHowto) {
		nav, err := act(scene{app: s.app, ws: s.ws, id: s.id, route: s.route, b: s.b, params: ev.Params}, ctx, ev)
		return sdui.Result{Nav: nav}, err
	}
	switch {
	case ev.Action == actionOpenCard || ev.Action == actionFolder || ev.Action == actionOpenDoc || ev.Action == actionOpen && kind != kindHowto:
		out, err = s.act(ctx, ev, s.id, mac)
	case kind == kindTeam:
		out, err = s.teamAct(ctx, ev, s.id, ref, mac)
	case kind == kindAgent:
		out, err = s.profileAct(ctx, ev, s.id, ref, mac)
	case kind == kindHowto:
		out, err = s.howtoAct(ctx, ev, s.id, ref, mac)
	case kind == kindDay:
		out, err = s.dayAct(ctx, ev, s.id, ref, mac)
	case kind == kindDayTalk:
		out, err = s.dayTalkAct(ctx, ev, s.id, ref, mac)
	case kind == kindDayTidy:
		out, err = s.dayTidyAct(ctx, ev, s.id, ref, mac)
	case kind == kindServer || kind == kindMove:
		out, err = s.shareAct(ctx, ev, s.id, ref, mac)
	case kind == pageLink:
		out, err = s.linkAct(ctx, ev, s.id, mac)
	default:
		err = errNoPage
	}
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

var roomEvents = func() map[string][]string {
	common := []string{actionKey, actionBack, actionOpen, actionOpenCard, actionOpenSession, actionRevealSession}
	board := slices.Concat(common, []string{actionView, actionAutomation, actionTrial, actionExport, actionSwitchOff, actionTake, actionForget, actionLeave})
	team := slices.Concat(board, []string{actionTeamRow, actionNewAgent, actionNewRole, actionMake, actionAdd, actionTeamBack, actionRoleChange, actionCloseForm, actionChoose, actionApply, actionTextsApply, actionTextsCompare, actionVoteRule, actionVoters, actionConnect})
	return map[string][]string{
		screenTeam: team, screenCouncil: team,
		screenPeople:   slices.Concat(team, []string{actionInviteMake, actionInviteCancel, actionJoinLet, actionJoinRefuse, actionPersonRemove}),
		screenWorkflow: slices.Concat(board, []string{actionChangeSend, actionChangeForm, actionSwitchOn, actionChoose, actionMergeWho, actionMergeAfter, actionRuleAdd, actionCloseForm, actionEntry, actionSelect, actionApply}),
		screenAgent:    slices.Concat(common, []string{actionProfileRow, actionProfileBack, actionEditOpen, actionNoteOpen, actionNoteEdit, actionNoteSave, actionNoteUndo, actionNoteAccept, actionNotesAccept, actionNoteRemove, actionNoteTranscript, actionNoteDay, actionRetro, actionCloseForm, actionSave}),
		screenDay:      slices.Concat(common, []string{actionDayRun, actionDayUndo, actionDayTalk, actionDayRow, actionDayPick, actionDayTidy, actionDaySession, actionPickAgent, actionPickProblem, actionPickRole, actionLessonBack, actionSort, actionSelect}),
		screenLink:     {actionKey, actionBack, actionLinkGo, actionLinkClear, actionLinkText, actionForget, actionCancel},
		screenServer:   {actionKey, actionBack, actionOpen, actionMoveBoard, actionMoveStop, actionReplace, actionOpenTeam, actionOpenBoard, actionTakeBack, actionTakeAlone, actionFolder, actionConnect, actionCancel, actionInvite, actionOpenDoc, actionTake, actionForget},
		screenHowTo:    {actionKey, actionBack, actionChangeSend, actionCloseForm},
	}
}()
