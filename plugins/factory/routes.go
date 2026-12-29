package main

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

// The routes of the clients. Params, rights and actions of each are in plugin.json.
const (
	screenBoard    = "factory.board"
	screenJournal  = "factory.journal"
	screenHistory  = "factory.history"
	screenTeam     = "factory.team"
	screenWorkflow = "factory.workflow"
	screenPeople   = "factory.people"
	screenIdea     = "factory.idea"
	screenCouncil  = "factory.council"
	screenCard     = "factory.card"
	screenGate     = "factory.gate"
	screenDoc      = "factory.doc"
	screenNeeds    = "factory.needs"
	screenAgent    = "factory.agent"
	screenDay      = "factory.day"
	screenLink     = "factory.link"
	screenServer   = "factory.server"
	screenHowTo    = "factory.howto"
	screenSession  = "agents.session"
)

const (
	paramBoard  = "board"
	paramCard   = "card"
	paramAgent  = "agent"
	paramEvents = "events"
	paramPeriod = "period"
	paramMore   = "more"
	paramView   = "view"
	paramSaid   = "said"
	paramForm   = "form"

	viewSpend = "spend"

	maxSaid      = 1000
	liveAskLimit = 12 * time.Second
)

var errNoPage = errors.New("invalid_params: this names no page of the Factory")

// livePage is a page of a board on a route of the clients. It draws only from its params and the stored board, so each client has its own.
type livePage struct {
	draw func(s scene, ctx context.Context) sdui.Node
	acts map[string]sceneAct
	due  func(sc scope) bool
}

type sceneAct func(s scene, ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error)

// scene is one live page as a client has it open. Its app is the Mac of the board, or the reader of a board of another person.
type scene struct {
	*app
	ws, id, route string
	b             Board
	params        sdui.Params
}

func livePages() map[string]livePage {
	return map[string]livePage{
		screenBoard:   {draw: scene.boardView, acts: withBoardActs(boardPageActs), due: scope.touchesBoard},
		screenJournal: {draw: scene.journalView, acts: withBoardActs(journalActs), due: scope.touchesJournal},
		screenHistory: {draw: scene.historyView, acts: withBoardActs(historyActs), due: scope.touchesJournal},
	}
}

// liveRoutes are the routes that draw. The other routes of plugin.json still open their old page.
var liveRoutes = []string{screenBoard, screenJournal, screenHistory, screenIdea, screenCard, screenGate, screenNeeds, screenDoc, screenChanges}

func isLive(route string) bool {
	return slices.Contains(liveRoutes, route) || slices.Contains(roomRoutes, route)
}

func (sc scope) touchesBoard() bool   { return sc.all || sc.ofAny(oldPage{}) || len(sc.lines) > 0 }
func (sc scope) touchesJournal() bool { return sc.all || sc.clock || len(sc.boards) > 0 }

func (a *app) addLiveRoutes(h *pluginsdk.Host) {
	a.addCardRoutes(h)
	a.addRooms(h)
	h.Route(routeHome, a.homeScreen)
	h.Route(screenIdea, a.ideaScreen)
	h.On(screenIdea, actionAdd, a.ideaAct)
	h.On(screenIdea, actionTalk, a.ideaAct)
	for route, page := range livePages() {
		h.Route(route, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
			return a.liveScreen(ctx, route, page, r)
		})
		for action, act := range page.acts {
			h.On(route, action, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
				return a.livePress(ctx, route, act, ev)
			})
		}
	}
}

func (a *app) refreshLive(ctx context.Context, ws string, sc scope) {
	if sc.touchesBoard() || sc.clock {
		for _, route := range slices.Concat(cardRoutes, roomRoutes, []string{screenChanges}) {
			logUI("draw "+route, a.uiHost.Invalidate(ctx, ws, route, nil))
		}
	}
	for route, page := range livePages() {
		if page.due(sc) {
			logUI("draw "+route, a.uiHost.Invalidate(ctx, ws, route, nil))
		}
	}
	if sc.touchesBoard() {
		logUI("draw "+screenIdea, a.uiHost.Invalidate(ctx, ws, screenIdea, nil))
	}
}

// sceneOf finds the board of a page. A shared board that this Mac cannot read now gives its link and no app.
func (a *app) sceneOf(ws, route string, params sdui.Params) (scene, *watched, error) {
	board, kind := params[paramBoard], kindJournal
	switch {
	case route == screenBoard:
		kind = kindBoard
	case params[paramView] == viewSpend:
		kind = kindSpend
	}
	s := scene{app: a, ws: ws, id: kind + ":" + board, route: route, params: params}
	w := a.linkOf(ws, s.id)
	if w != nil {
		s.app = w.viewer()
	}
	ok := false
	if s.app != nil && !derivedBoard(board) {
		s.b, ok = s.store.board(ws, board)
	}
	switch {
	case ok:
	case w == nil:
		return scene{}, nil, pluginsdk.ErrGone
	default:
		s.app = nil
	}
	return s, w, nil
}

func (a *app) liveScreen(ctx context.Context, route string, page livePage, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := a.ensureScreens(ctx, r.WorkspaceID); err != nil {
		return sdui.Screen{}, err
	}
	s, w, err := a.sceneOf(r.WorkspaceID, route, r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	out := sdui.Screen{Meta: sdui.ScreenMeta{Title: s.b.Title}}
	if w == nil {
		out.Tree = a.withOwnerStatus(s.ws, s.id, page.draw(s, ctx))
	} else {
		out.Tree = a.watchedTree(s.ws, s.id, w, s.app, func() sdui.Node { return page.draw(s, ctx) })
		out.Meta.Title = cmp.Or(w.status().Title, nameBoard)
	}
	out.Tree = goesDirect(out.Tree, r.Params[paramBoard])
	return out, nil
}

func (a *app) livePress(ctx context.Context, route string, act sceneAct, ev pluginsdk.UIEvent) (sdui.Result, error) {
	ctx = withAction(ctx)
	if err := a.ensureScreens(ctx, ev.WorkspaceID); err != nil {
		return sdui.Result{}, err
	}
	s, w, err := a.sceneOf(ev.WorkspaceID, route, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	kind, _ := pageOf(s.id)
	switch {
	case w != nil && ev.Action == actionLeave:
		nav, err := a.leaveBoard(ctx, ev, w.status())
		return sdui.Result{Nav: nav}, err
	case w != nil && (s.app == nil || !watchedPress(kind, ev)):
		return sdui.Result{}, errWatchOnly
	case w == nil && a.onlyReads(s.ws, s.id, ev):
		return sdui.Result{}, a.store.mayWrite(ctx, s.ws, s.b.ID)
	}
	nav, err := act(s, ctx, ev)
	return sdui.Result{Nav: nav}, err
}

func navTo(at place) *sdui.Nav {
	return &sdui.Nav{Push: &sdui.NavTarget{Route: at.Route, Params: at.Params}}
}

func navInstead(at place) *sdui.Nav {
	return &sdui.Nav{Replace: &sdui.NavTarget{Route: at.Route, Params: at.Params}}
}

// goTo opens the page of an old address over this one.
func (s scene) goTo(page string) (*sdui.Nav, error) {
	at, ok := s.routeOf(s.ws, page)
	if !ok {
		return nil, errNoPage
	}
	return navTo(at), nil
}

func withBoardActs(own map[string]sceneAct) map[string]sceneAct {
	acts := map[string]sceneAct{
		actionView: scene.pickView, actionOpen: scene.openPage, actionLeave: scene.notHere,
		actionAutomation: scene.setAutomation, actionTrial: scene.checkBoard, actionExport: scene.export, actionSwitchOff: scene.switchOff,
		actionTake: scene.takeEngine, actionForget: scene.forgetBoard,
	}
	maps.Copy(acts, own)
	return acts
}

func (s scene) notHere(context.Context, pluginsdk.UIEvent) (*sdui.Nav, error) { return nil, errNoPage }

func (s scene) pickView(_ context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	page, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	return s.viewNav(page)
}

func (s scene) viewNav(page string) (*sdui.Nav, error) {
	at, ok := s.routeOf(s.ws, page)
	if !ok || viewBoard(page) != s.b.ID {
		return nil, errNoPage
	}
	return navInstead(at), nil
}

// openPage opens a line of History: its value is the old address of the card or of its gate.
func (s scene) openPage(_ context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	page, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	if !s.pageExists(s.ws, page) {
		return nil, pluginsdk.ErrGone
	}
	return s.goTo(page)
}

func (s scene) setAutomation(ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	on, err := automationAsked(ev)
	if err == nil {
		_, err = s.run(ctx, ev, cmdid.FactoryAutomation, automationArgs{Board: s.b.ID, On: &on})
	}
	return nil, err
}

func (s scene) checkBoard(ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	out, err := s.run(ctx, ev, cmdid.FactoryTrial, boardArgs{Board: s.b.ID})
	if err != nil {
		return nil, err
	}
	return s.say(checkLabel, trialLines(s.b, out)...), nil
}

func (s scene) export(ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	out, err := s.run(ctx, ev, cmdid.FactoryExport, exportArgs{Board: s.b.ID, Path: exportName(s.b.Title)})
	if err != nil {
		return nil, err
	}
	return s.say("Export", exportLine(out)), nil
}

func (s scene) switchOff(ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	if _, err := s.run(ctx, ev, cmdid.FactoryBoardOff, boardArgs{Board: s.b.ID}); err != nil {
		return nil, err
	}
	return s.say("Switched off", switchedOffText), nil
}

func (s scene) takeEngine(ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	return nil, s.tellServer(ctx, ev, cmdid.FactoryEngineTake, boardArgs{Board: s.b.ID})
}

func (s scene) forgetBoard(ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	return nil, s.tellServer(ctx, ev, cmdid.FactoryBoardForget, forgetArgs{Board: s.b.ID, Undo: s.forgotten(s.ws, s.b.ID)})
}

func (s scene) tellServer(ctx context.Context, ev pluginsdk.UIEvent, command string, args any) error {
	if ev.Agent || ev.Caller != "" {
		return errUserOnlyTeam
	}
	sh, ok := s.store.share(s.ws, s.b.ID)
	if !ok {
		return errNotShared
	}
	return s.tellTeam(ctx, ev, serverTitle(sh.Server), command, args)
}

func (a *app) tellTeam(ctx context.Context, ev pluginsdk.UIEvent, server, command string, args any) error {
	ctx, cancel := context.WithTimeout(ctx, liveAskLimit)
	defer cancel()
	if _, err := a.run(ctx, ev, command, args); err != nil {
		return errors.New(askWords(err, server))
	}
	return nil
}

func teamUser(ev pluginsdk.UIEvent) bool {
	return !ev.Agent && ev.Caller == "" && (ev.Via == "" || ev.Via == pluginsdk.ViaCore || ev.Via == pluginsdk.ViaRemote)
}

func (a *app) leaveBoard(ctx context.Context, ev pluginsdk.UIEvent, st linkStatus) (*sdui.Nav, error) {
	if !teamUser(ev) {
		return nil, errUserOnlyTeam
	}
	if st.Board == "" || st.Workspace != ev.WorkspaceID || ev.Route != routePage && ev.Route != "" && ev.Params[paramBoard] != st.Board {
		return nil, pluginsdk.ErrGone
	}
	if err := a.tellTeam(ctx, ev, hostOf(st.Server), cmdid.FactoryTeamLeave, forgetArgs{Board: st.Board}); err != nil {
		return nil, err
	}
	return navInstead(place{Route: screenNeeds}), nil
}

// say shows what a press brought at the top of the board. The words are a param of the page, so they stay with the client that pressed.
func (s scene) say(title string, lines ...string) *sdui.Nav {
	return navInstead(place{screenBoard, sdui.Params{paramBoard: s.b.ID, paramSaid: pressText(title, lines)}})
}

func (s scene) said() []sdui.Node {
	title, rest, _ := strings.Cut(s.params[paramSaid], "\n")
	if title == "" {
		return nil
	}
	nodes := []sdui.Node{sdui.StrongText(title)}
	for line := range strings.SplitSeq(rest, "\n") {
		nodes = append(nodes, sdui.Text(line))
	}
	shut := onTap(sdui.Button(s.id+"/said/close", titleCase(labelClose), ""), sdui.Action{Do: sdui.DoReplace, Route: screenBoard, Params: map[string]any{paramBoard: s.b.ID}})
	return []sdui.Node{sdui.WithInset(sdui.VStack(sdui.Card("", "info.circle", append(nodes, shut)...)), sdui.InsetPage)}
}

// pressText is what fits in a param of the page.
func pressText(title string, lines []string) string {
	text := title
	for i, line := range lines {
		more := "\nand " + strconv.Itoa(len(lines)-i) + " more"
		if len(text)+1+len(line)+len(more) > maxSaid {
			return text + more
		}
		text += "\n" + line
	}
	return text
}

func onTap(button sdui.Node, act sdui.Action) sdui.Node {
	button.Props = maps.Clone(button.Props)
	delete(button.Props, "action")
	button.On = map[string]sdui.Action{sdui.OnTap: act}
	return button
}

func goes(do, route string, params map[string]any) sdui.Action {
	return sdui.Action{Do: do, Route: route, Params: params}
}

// goesDirect gives each button that only opens a page its place, so a client opens it without a question to this Mac.
func goesDirect(n sdui.Node, board string) sdui.Node {
	form := func(do, route, kind string) sdui.Action {
		return goes(do, route, map[string]any{paramBoard: board, paramForm: kind})
	}
	places := map[string]sdui.Action{
		actionNewCard:      goes(sdui.DoPresent, screenIdea, map[string]any{paramBoard: board}),
		actionServer:       goes(sdui.DoPresent, screenServer, map[string]any{paramBoard: board}),
		actionChange:       form(sdui.DoPush, screenWorkflow, formChange),
		actionMergeOpen:    form(sdui.DoPush, screenWorkflow, formMerge),
		actionBranchesOpen: form(sdui.DoPush, screenWorkflow, formBranches),
		actionInvite:       form(sdui.DoPush, screenPeople, formInvite),
	}
	var walk func(n sdui.Node) sdui.Node
	walk = func(n sdui.Node) sdui.Node {
		action, _ := n.Props["action"].(string)
		if act, ok := places[action]; ok && n.Type == "button" {
			return onTap(n, act)
		}
		n.Children = slices.Clone(n.Children)
		for i, c := range n.Children {
			n.Children[i] = walk(c)
		}
		return n
	}
	return walk(n)
}

// bothInputs draws a piece twice, for a pointer and for touch. The ids differ, and a client gets only its own.
func bothInputs(id string, draw func(id string, touch bool) sdui.Node) []sdui.Node {
	return []sdui.Node{forInput(draw(id, false), "pointer"), forInput(draw(id+"/touch", true), "touch")}
}

func forInput(n sdui.Node, input string) sdui.Node {
	n.When = &sdui.When{Input: input}
	return n
}
