package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/claudectx"
	"clubmate/plugins/agents/internal/imaging"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
)

const (
	paramSession = "session"
	paramStep    = "step"
	paramItem    = "item"
	paramCard    = "card"

	actTook = sdui.OnTook

	blobRef = "blob:"

	routeDoc  = "docs.doc"
	routeTask = "backlog.task"

	attachImage     = "image"
	attachFileKind  = "file"
	attachSelection = "selection"
)

var (
	errBadAttachment = errors.New("an attachment is a file or an image with a ref or a path, or a selection with its text")

	// chatActions are the presses of the chat that go through the table of the families. plugin.json has the right of each.
	chatActions = slices.Concat([]string{
		actStop, actReviewed, actOpenReview, actCloseReviews, actHeldReview, actLandReview, actSibling, actMode, actConfig, actOpenSlotHolder, actReview,
		actStopSubagent, actRetry, actLimitCancel, actRewind, actRestore, actContinue, actOpenHandoff, actUnqueue, actSendQueued, actSendNow, actSendAgain,
		actOpenLocation, actOpenOutput, actPermission, actConnectAnswer, actLandAnswer, actSignIn, actSignInCancel, actPhoneNotNow, actOpenGraphs,
		actElicitation, actElicitPick, actElicitDecline, actElicitOpen, actElicitDoc, actElicitAskDoc, actElicitAskAgain, actElicitAnswerHere,
		actOpenSend, actOpenLater, actOpenBacklog, actOpenNoAll, actOpenConvert, actOpenSession, actOpenReveal, actOpenKey, actOpenLaterDoc,
		actRepoFix, actRepoSession, actRepoCode, actRepoLeave, actFolderRemove,
		actAsk, actAskOpen, actAskOp, actAskReopen,
		actAsideAsk, actAsidePick, actAsideQuote, actAsideFull, actAsideBeside, actAsideParent, actAsideNext, actAsideKeep, actAsideClose, actAsideHide,
		actSendBackOpen, actSendBackDraft, actSendBackFrom, actSendBackSend, actSendBackCancel, actSendBackKey,
		actDiscussWay, actTalkWay, actTalkStep, actDiscussBoard, actDiscussTask, actTalkSteps, actTalkSend, actTalkReview, actTalkWhole, actTalkCard, actTalkKey,
		actHandoff, actTimes, actBackToCard, actShowSession, actNoReply, actNoReplyBack, actNotifyAll, actNotifyNeeds, actNotifyMuted, actClose, actArchive, actDelete,
	}, folderMenuActions)
	codeActions = []string{actOpenLocation, actOpenOutput, actReview, actStopSubagent, actOpenSlotHolder}
)

// chatCore is what the routes of a chat need of the plugin.
type chatCore interface {
	openReport(context.Context, string, string, string) bool
	lookup(workspaceID, sid string) (*session, error)
	session(sid string) *session
	refs(workspaceID string) []*record
	gateRunOpen(run string) bool
	chatFacts(ctx context.Context, workspaceID string, s *session, children string) screen
	objectFacts(m menuSources, row sessionRow) *objectFacts
	repoCrumb(s *session) *repoCrumb
	reviewCrumb(ctx context.Context, workspaceID string, rec record, h *reviewHead) string
	rowTools(w pluginsdk.Workspace) rowTools
	spaceFolders(ctx context.Context, w pluginsdk.Workspace) spaceFolders
	columnChips(workspaceID string, p sdui.Params, rec record) []contextChip
	press(ctx context.Context, ev pluginsdk.UIEvent) (reply any, mine bool, err error)
	send(ctx context.Context, workspaceID string, s *session, m sentMessage) error
	infos(workspaceID string, owner bool) []sessionInfo
	discussRoute(context.Context, pluginsdk.UIEvent, *session) (sdui.Result, error)
	asideFormAction(context.Context, pluginsdk.UIEvent, *session) (sdui.Result, error)
	writeOutput(s *session, tool string) (string, error)
	refreshResult(ctx context.Context, s *session)
	kick(workspaceID string)
}

// chatRoutes draws agents.session, agents.context and agents.code. A draw reads the session, its caller and chatFrame; what
// needs the disk or git comes from refresh.
type chatRoutes struct {
	core     chatCore
	host     *pluginsdk.Host
	ui       *uiState
	loaded   <-chan struct{}
	stateDir string
	frames   map[string]*chatFrame // under ui.uiMu, by workspace
}

// chatFrame is what the open chats of a workspace share. It goes with the last of them.
type chatFrame struct {
	workspace pluginsdk.Workspace
	rev, read int
	children  map[string]string
	menus     menuSources
	sides     map[string]chatSide
	open      map[int64]*chatWatch
}

// chatSide is what refresh finds on the disk for one session.
type chatSide struct {
	folder []sdui.MenuEntry
	place  string
	linked bool
	badge  *sdui.HeaderBadge
}

// chatWatch is what one opening of a chat keeps between two draws.
type chatWatch struct {
	route   string
	params  sdui.Params
	session string
	branch  string
	drawn   bool
	shown   bool // a client has it on screen, not only read it
	folded  int
	rows    []rowRef
}

type liveChat struct {
	body []sdui.Node
}

type navKey struct{}

type navTo struct {
	nav *sdui.Nav
}

// goesTo sends the client that pressed to another place, when the press came from a route. The old panes move on the server.
func goesTo(ctx context.Context, route string, params sdui.Params) bool {
	n, ok := ctx.Value(navKey{}).(*navTo)
	if ok {
		n.nav = &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: params}}
	}
	return ok
}

func goesToPage(ctx context.Context, id string) bool {
	route, params := linkPlace(id)
	return goesTo(ctx, route, params)
}

func (c *chatRoutes) add(h *pluginsdk.Host) {
	c.host = h
	h.Route(routeSession, c.chat)
	h.Route(routeContext, c.context)
	h.Route(routeCode, c.code)
	h.Rows(routeSession, c.rows)
	h.Blob(routeSession, c.blob)
	h.Blob(routeCode, c.blob)
	h.OnClose(routeSession, c.closed)
	h.OnOpen(routeSession, c.opened)
	c.registerChat(h, routeSession, func(fn pluginsdk.ActionFunc) pluginsdk.ActionFunc { return fn })
	for _, action := range codeActions {
		h.On(routeCode, action, c.act)
	}
	h.On(routeCode, actShowAll, c.pressed(c.showAll))
	h.On(routeCode, actOpenDoc, c.pressed(c.openDoc))
}

func (c *chatRoutes) registerChat(h *pluginsdk.Host, route string, wrap func(pluginsdk.ActionFunc) pluginsdk.ActionFunc) {
	for _, action := range chatActions {
		h.On(route, action, wrap(c.act))
	}
	for action, fn := range map[string]chatPress{
		actSend: c.send, actAttachSelection: c.selection, actTook: c.took, actShowAll: c.showAll, actContext: c.toContext, actOpenDoc: c.openDoc,
	} {
		h.On(route, action, wrap(c.pressed(fn)))
	}
}

// ready waits for the sessions to come from the disk: before that each of them seems to be gone.
func (c *chatRoutes) ready(ctx context.Context) error {
	select {
	case <-c.loaded:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *chatRoutes) find(ctx context.Context, workspaceID string, params sdui.Params) (*session, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	s, err := c.core.lookup(workspaceID, params[paramSession])
	if err != nil {
		return nil, pluginsdk.WithReason(contract.ReasonGone, err)
	}
	return s, nil
}

// watch gives what this opening keeps. A column that goes on with the successor of its session starts anew, on the same screen.
func (f *chatFrame) watch(r pluginsdk.ScreenRequest, sid string) *chatWatch {
	w := f.open[r.Gen]
	switch {
	case w == nil:
		return &chatWatch{session: sid, route: r.Route, params: r.Params}
	case w.session != sid:
		return &chatWatch{session: sid, route: w.route, params: w.params, shown: w.shown}
	}
	return w
}

// frame reads the sessions of the workspace once for all its chats, until the next change of a session.
func (c *chatRoutes) frame(ctx context.Context, r pluginsdk.ScreenRequest, sid string) (chatFrame, *chatWatch, error) {
	c.ui.uiMu.Lock()
	f := c.frames[r.WorkspaceID]
	if f == nil {
		f = &chatFrame{sides: map[string]chatSide{}, open: map[int64]*chatWatch{}}
	}
	w := f.watch(r, sid)
	out, rev := *f, f.rev
	out.sides = maps.Clone(f.sides)
	c.ui.uiMu.Unlock()
	if out.workspace.ID == "" {
		var err error
		if out.workspace, err = c.host.GetWorkspace(ctx, r.WorkspaceID); err != nil {
			return out, w, err
		}
	}
	if out.children == nil || out.read != out.rev {
		recs := c.core.refs(r.WorkspaceID)
		out.children, out.menus = childStatuses(recs, c.core.gateRunOpen), menuSourcesOf(recs, rowTools{}, spaceFolders{})
	}
	if r.Gen == 0 {
		return out, w, nil
	}
	c.ui.uiMu.Lock()
	defer c.ui.uiMu.Unlock()
	if c.frames[r.WorkspaceID] == nil {
		c.frames[r.WorkspaceID] = f
	}
	w = f.watch(r, sid)
	f.workspace, f.children, f.menus, f.read, f.open[r.Gen] = out.workspace, out.children, out.menus, rev, w
	return out, w, nil
}

func (c *chatRoutes) screen(ctx context.Context, r pluginsdk.ScreenRequest) (screen, *chatWatch, error) {
	s, err := c.find(ctx, r.WorkspaceID, r.Params)
	if err != nil {
		return screen{}, nil, err
	}
	return c.screenAt(ctx, r, s, r.Params[paramSession])
}

func (c *chatRoutes) screenAt(ctx context.Context, r pluginsdk.ScreenRequest, s *session, sid string) (screen, *chatWatch, error) {
	f, w, err := c.frame(ctx, r, sid)
	if err != nil {
		return screen{}, nil, err
	}
	sc := c.core.chatFacts(ctx, r.WorkspaceID, s, f.children[sid])
	rec := sc.View.Session
	side := f.sides[sid]
	menus := f.menus
	menus.tools.built = map[string][]sdui.MenuEntry{rec.Worktree: nil}
	sc.Row.Menu = c.core.objectFacts(menus, sc.Row)
	sc.Row.Menu.Folder, sc.Row.Menu.Place, sc.Row.Menu.ContextOpen = side.folder, side.place, false
	sc.Workspace, sc.Folders, sc.Linked, sc.Place = f.workspace.Name, f.workspace, side.linked, side.badge
	sc.Composer, sc.Fold, sc.Live = sid+"/composer", true, &liveChat{}
	sc.Crumb = c.core.repoCrumb(s)
	sc.Back = c.core.reviewCrumb(ctx, r.WorkspaceID, rec, sc.GateReview)
	if r.Route == routeSession {
		// The transcript strips start metadata. Only expose the navigation target.
		sc.ReportLink = c.reportLink(r.WorkspaceID, s.snapshot())
	}
	w.branch = sc.Row.Branch
	return sc, w, nil
}

func (c *chatRoutes) chat(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	sc, w, err := c.screen(ctx, r)
	if err != nil {
		return sdui.Screen{}, err
	}
	return c.drawChat(r, sc, w)
}

func (c *chatRoutes) drawChat(r pluginsdk.ScreenRequest, sc screen, w *chatWatch) (sdui.Screen, error) {
	rec := sc.View.Session
	meta := sdui.ScreenMeta{Title: rec.Title}
	step := sc
	step.Code = &codePanel{}
	if unstartedStep(step) {
		return sdui.Screen{Tree: withEvents(sdui.VStack(header(sc), stepView(sc, c.core.refs(r.WorkspaceID)), stepComposer(sc))), Meta: meta}, nil
	}
	l := logOf(sc)
	if newest, ok := sc.Result.newest(); ok && !w.drawn && sc.Result.Foldable {
		w.folded = newest.Turn
	}
	body, first := l.body()
	sc.Live.body = body
	c.moved(r, w, l, first)
	return sdui.Screen{Tree: withEvents(mainView(sc)), State: l.state(w.folded), Meta: meta}, nil
}

// moved tells the clients of the rows over the last ones that changed since the draw before. The SDK draws a screen in one
// goroutine at a time, so nothing else touches w.
func (c *chatRoutes) moved(r pluginsdk.ScreenRequest, w *chatWatch, l chatLog, first int) {
	if r.Gen == 0 {
		return
	}
	opened := !w.drawn
	now := l.refs(w.rows)
	changed, gone := movedRows(w.rows, now, first)
	w.rows, w.drawn = now, true
	if len(changed)+len(gone) > 0 {
		go c.host.RowsChanged(c.host.Own("show the changes of a chat"), r.WorkspaceID, r.Route, r.Params, chatList(w.session), changed, gone)
	}
	if opened {
		go c.refresh(c.host.Own("show the changes of a chat"), r.WorkspaceID)
		if s := c.core.session(w.session); s != nil {
			go c.core.refreshResult(c.host.Own("show the changes of a chat"), s)
		}
	}
}

func (c *chatRoutes) rows(ctx context.Context, r pluginsdk.RowsRequest) (pluginsdk.Rows, error) {
	if r.List != chatList(r.Params[paramSession]) {
		return pluginsdk.Rows{}, nil
	}
	sc, _, err := c.screen(ctx, r.ScreenRequest)
	if err != nil {
		return pluginsdk.Rows{}, err
	}
	return logOf(sc).page(r.RowsAsk), nil
}

// opened marks the chat that a client shows. The Mac, a phone and a tablet each keep a chat open only while it is on their screen.
func (c *chatRoutes) opened(_ context.Context, r pluginsdk.ScreenRequest) {
	c.ui.uiMu.Lock()
	var w *chatWatch
	if f := c.frames[r.WorkspaceID]; f != nil {
		w = f.open[r.Gen]
	}
	if w == nil {
		c.ui.uiMu.Unlock()
		return
	}
	w.shown = true
	sid := w.session
	c.ui.uiMu.Unlock()
	if s := c.core.session(sid); s != nil {
		go s.wordsRead()
	}
}

func (c *chatRoutes) onScreen(workspaceID, sid string) bool {
	c.ui.uiMu.Lock()
	defer c.ui.uiMu.Unlock()
	f := c.frames[workspaceID]
	if f == nil {
		return false
	}
	for _, w := range f.open {
		if w.shown && w.session == sid {
			return true
		}
	}
	return false
}

func (c *chatRoutes) closed(_ context.Context, r pluginsdk.ScreenRequest) {
	c.ui.uiMu.Lock()
	defer c.ui.uiMu.Unlock()
	f := c.frames[r.WorkspaceID]
	if f == nil || f.open[r.Gen] == nil {
		return
	}
	delete(f.open, r.Gen)
	if len(f.open) == 0 {
		delete(c.frames, r.WorkspaceID)
	}
}

// changed draws the chats again. With no session, all of the workspace: one of them can show what another is.
func (c *chatRoutes) changed(ctx context.Context, workspaceID, sid string) {
	c.ui.uiMu.Lock()
	f := c.frames[workspaceID]
	var columns []*chatWatch
	if f != nil {
		if sid == "" {
			f.rev++
		} else {
			for _, w := range f.open {
				if w.session == sid && (w.route == routeAside || w.route == routeBeside) {
					columns = append(columns, w)
				}
			}
		}
	}
	c.ui.uiMu.Unlock()
	for _, w := range columns {
		logError("draw chat column", c.host.Invalidate(ctx, workspaceID, w.route, w.params))
	}
	if sid == "" {
		for _, route := range []string{routeAside, routeBeside, routeAskDoc, routeDiscuss, routeMaterials} {
			logError("draw session details", c.host.Invalidate(ctx, workspaceID, route, nil))
		}
	}
	if f == nil {
		return
	}
	var params sdui.Params
	if sid != "" {
		params = sdui.Params{paramSession: sid}
	}
	logError("draw the chat", c.host.Invalidate(ctx, workspaceID, routeSession, params))
	if sid == "" {
		logError("draw the tool call", c.host.Invalidate(ctx, workspaceID, routeCode, nil))
	}
}

// refresh reads what the chats show of the disk and git, away from the draw.
func (c *chatRoutes) refresh(ctx context.Context, workspaceID string) {
	c.ui.uiMu.Lock()
	f := c.frames[workspaceID]
	branches := map[string]string{}
	if f != nil {
		for _, w := range f.open {
			branches[w.session] = w.branch
		}
	}
	c.ui.uiMu.Unlock()
	if len(branches) == 0 {
		return
	}
	workspace, err := c.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		logError("read the workspace of the chat", err)
		return
	}
	menus := menuSourcesOf(nil, c.core.rowTools(workspace), c.core.spaceFolders(ctx, workspace))
	sides := map[string]chatSide{}
	for sid, branch := range branches {
		s := c.core.session(sid)
		if s == nil {
			continue
		}
		tree := s.snapshot().Worktree
		side := chatSide{linked: linkedWorktree(tree), badge: worktreeBadge(workspace, tree, branch), folder: menus.tools.sessionMenu(tree)}
		if len(side.folder) > 0 {
			side.place = menus.place(tree, branch)
		}
		sides[sid] = side
	}
	c.ui.uiMu.Lock()
	same := reflect.DeepEqual(f.sides, sides) && reflect.DeepEqual(f.workspace, workspace)
	f.sides, f.workspace = sides, workspace
	c.ui.uiMu.Unlock()
	if !same {
		logError("draw the chat", c.host.Invalidate(ctx, workspaceID, routeSession, nil))
	}
}

func (c *chatRoutes) context(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	sc, _, err := c.screen(ctx, unopened(r))
	if err != nil {
		return sdui.Screen{}, err
	}
	rec := sc.View.Session
	view := contextScreen{Selected: r.Params[paramItem], Worktree: rec.Worktree, Whole: true}
	path, err := claudectx.Find(claudecli.ConfigDir(), rec.AgentSessionID)
	if err == nil {
		view.Data, err = claudectx.NewReader(path).Read()
	}
	if err != nil {
		view.Problem = problemText(err)
	}
	sc.Context = &view
	return sdui.Screen{Tree: contextView(sc), Meta: sdui.ScreenMeta{Title: contextLabel}}, nil
}

func (c *chatRoutes) code(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	sc, _, err := c.screen(ctx, unopened(r))
	if err != nil {
		return sdui.Screen{}, err
	}
	l := logOf(sc)
	nodes := l.pick([]string{l.sid() + "/tool/" + r.Params[paramStep]})
	if len(nodes) == 0 {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	card := nodes[0]
	card.Props = maps.Clone(card.Props)
	delete(card.Props, "group")
	delete(card.Props, "groupSummary")
	title, _ := card.Props["title"].(string)
	return sdui.Screen{Tree: sdui.Scroll(sdui.VStack(withEvents(card))), Meta: sdui.ScreenMeta{Title: title}}, nil
}

// unopened reads the chat for another route, which keeps nothing of it.
func unopened(r pluginsdk.ScreenRequest) pluginsdk.ScreenRequest {
	r.Gen = 0
	return r
}

// blob finds a file that the chat names: the whole output of a tool call, or an image by its path.
func (c *chatRoutes) blob(ctx context.Context, r pluginsdk.ScreenRequest, ref string) (pluginsdk.Blob, error) {
	s, err := c.find(ctx, r.WorkspaceID, r.Params)
	if err != nil {
		return pluginsdk.Blob{}, err
	}
	name := strings.TrimPrefix(ref, blobRef)
	if filepath.IsAbs(name) {
		if !ownsShot(shotsPath(c.stateDir, r.Params[paramSession]), name) && !s.namesImage(name) {
			return pluginsdk.Blob{}, pluginsdk.ErrGone
		}
		return pluginsdk.Blob{Path: name}, nil
	}
	path, err := c.core.writeOutput(s, name)
	if errors.Is(err, errNoOutput) {
		return pluginsdk.Blob{}, pluginsdk.ErrGone
	}
	return pluginsdk.Blob{Path: path, Type: "text/plain"}, err
}

// chatAct is a press on a chat with the session it names.
type chatAct struct {
	pluginsdk.UIEvent
	s *session
}

type chatPress func(ctx context.Context, ev chatAct) (sdui.Result, error)

func (c *chatRoutes) pressed(fn chatPress) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		s, err := c.find(ctx, ev.WorkspaceID, ev.Params)
		if err != nil {
			return sdui.Result{}, err
		}
		if refusedPress(ev, c.core.session(ev.Caller) != nil) {
			return sdui.Result{}, errUserAction
		}
		to := &navTo{}
		res, err := fn(context.WithValue(ctx, navKey{}, to), chatAct{UIEvent: ev, s: s})
		if errors.Is(err, errNoSession) {
			err = pluginsdk.WithReason(contract.ReasonGone, err)
		}
		if to.nav != nil && res.Nav == nil && !samePlace(ev, to.nav.Push) {
			res.Nav = to.nav
		}
		c.changed(ctx, ev.WorkspaceID, ev.Params[paramSession])
		return res, err
	}
}

func samePlace(ev pluginsdk.UIEvent, to *sdui.NavTarget) bool {
	return to.Route == ev.Route && sdui.ParamsKey(to.Params) == sdui.ParamsKey(ev.Params)
}

// act gives a press to the area that owns it, as the old panes do.
func (c *chatRoutes) act(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	return c.pressed(func(ctx context.Context, press chatAct) (sdui.Result, error) {
		ev := press.UIEvent
		if slices.Contains(discussActions, ev.Action) || strings.HasPrefix(ev.Action, "sendBack") {
			if !namedPerson(ev.By, ev.IsPerson()) {
				return sdui.Result{}, errUserAction
			}
			if slices.Contains(discussActions, ev.Action) {
				return c.core.discussRoute(ctx, ev, press.s)
			}
			return c.core.asideFormAction(ctx, ev, press.s)
		}
		if node, page := strings.CutPrefix(ev.NodeID, resultPageID); page {
			ev.NodeID = node
			if ev.Action == actOpenSend {
				var fields map[string]json.RawMessage
				if err := decode(ev.Value, &fields); err != nil {
					return sdui.Result{}, err
				}
				values := make(map[string]json.RawMessage, len(fields))
				for name, value := range fields {
					if field, ok := strings.CutPrefix(name, resultPageID); ok {
						values[field] = value
					}
				}
				ev.Value, _ = json.Marshal(values)
			}
		}
		var item string
		if !strings.Contains(ev.NodeID, "/") && json.Unmarshal(ev.Value, &item) != nil || item == "" && len(ev.Value) == 0 {
			ev.Value, _ = json.Marshal(ev.Params[paramSession])
		}
		reply, err := c.press(ctx, ev, press.s.snapshot().ID, press.s.pending)
		return sdui.Result{Value: reply}, err
	})(ctx, ev)
}

// press names in its reply the card's row whose request it answered.
func (c *chatRoutes) press(ctx context.Context, ev pluginsdk.UIEvent, session string, pending func() []string) (any, error) {
	request, row := answeredRequest(ev), ""
	if request != "" {
		row = rowKeyOf(c.core.infos(ev.WorkspaceID, true), session, request)
	}
	reply, _, err := c.core.press(ctx, ev)
	c.core.kick(ev.WorkspaceID)
	if row != "" && err == nil && reply == nil && !slices.Contains(pending(), request) {
		reply = agentsapi.Answered(row, "")
	}
	return reply, err
}

// answeredRequest is the permission or the question that a press in the chat can answer.
func answeredRequest(ev pluginsdk.UIEvent) string {
	if !slices.Contains([]string{actPermission, actElicitation, actElicitPick, actElicitDecline}, ev.Action) {
		return ""
	}
	parts := strings.Split(ev.NodeID, "/")
	if len(parts) < 3 {
		return ""
	}
	return parts[2]
}

func (c *chatRoutes) toContext(ctx context.Context, ev chatAct) (sdui.Result, error) {
	goesTo(ctx, routeContext, sdui.Params{paramSession: ev.Params[paramSession]})
	return sdui.Result{}, nil
}

func (c *chatRoutes) openDoc(ctx context.Context, ev chatAct) (sdui.Result, error) {
	var target string
	if err := decode(ev.Value, &target); err != nil {
		return sdui.Result{}, err
	}
	if task, ok := docrender.TaskID(target); ok {
		goesTo(ctx, routeTask, sdui.Params{"id": strconv.Itoa(task)})
		return sdui.Result{}, nil
	}
	if _, ok := docrender.CardID(target); ok {
		_, _, err := c.core.press(ctx, ev.UIEvent)
		return sdui.Result{}, err
	}
	path, anchor, ok := resolveTarget(target, ev.s.snapshot().Worktree)
	if !ok {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	if !namedPerson(ev.By, ev.IsPerson()) {
		return sdui.Result{}, errUserAction
	}
	c.core.openReport(ctx, ev.WorkspaceID, path, anchor)
	return sdui.Result{}, nil
}

func (c *chatRoutes) took(_ context.Context, ev chatAct) (sdui.Result, error) {
	var v idValue
	if err := decode(ev.Value, &v); err != nil {
		return sdui.Result{}, err
	}
	ev.s.mu.Lock()
	ok := ev.s.rec.took(v.ID, ev.By.Device, time.Now())
	ev.s.mu.Unlock()
	if !ok {
		return sdui.Result{}, errUserAction
	}
	ev.s.changed(changeUpdate, true)
	return sdui.Result{}, nil
}

func (c *chatRoutes) showAll(_ context.Context, ev chatAct) (sdui.Result, error) {
	_, node, _ := strings.Cut(ev.NodeID, "/")
	tool, err := toolOf(ev.UIEvent, node)
	return sdui.Result{Value: map[string]string{"ref": blobRef + tool}}, err
}

func (c *chatRoutes) selection(ctx context.Context, ev chatAct) (sdui.Result, error) {
	sel, err := selectionOf(ctx, c.host, ev.WorkspaceID, ev.s.snapshot().Worktree)
	return sdui.Result{Value: sel}, err
}

type chatMessage struct {
	Page        *sentPage        `json:"page,omitempty"`
	Text        string           `json:"text"`
	Attachments []chatAttachment `json:"attachments"`
}

// chatAttachment is a file of the computer by its path, or one that the client sent with ui.blob.put by its ref.
type chatAttachment struct {
	attachment
	Ref string `json:"ref"`
}

func (c *chatRoutes) send(ctx context.Context, ev chatAct) (sdui.Result, error) {
	var v chatMessage
	if err := decode(ev.Value, &v); err != nil {
		return sdui.Result{}, err
	}
	m := sentMessage{Text: v.Text, Request: ev.RequestID}
	if ev.Route == routeBeside && ev.Params["owner"] == "wiki" && v.Page != nil {
		page, err := pageAttachment(ctx, c.host, ev.WorkspaceID, ev.Params["ref"])
		if err != nil {
			return sdui.Result{}, err
		}
		m.Attachments = append(m.Attachments, page)
	}
	for _, a := range v.Attachments {
		att, err := c.messageAttachment(ctx, ev, a)
		if err != nil {
			return sdui.Result{}, fmt.Errorf("attach %q: %w", a.Name, err)
		}
		m.Attachments = append(m.Attachments, att)
	}
	// Only a message can be queued offline. A document submission
	// names its own request and uses the online askSend action.
	if len(m.Attachments) == 0 && strings.TrimSpace(v.Text) == "" {
		return sdui.Result{}, errOpenEmpty
	}
	was, row := ev.s.snapshot(), ""
	asked := was.askedID()
	if asked != "" {
		row = cmp.Or(rowKeyOf(c.core.infos(ev.WorkspaceID, true), was.ID, asked), askedKey(was.ID, asked))
	}
	if err := c.core.send(ctx, ev.WorkspaceID, ev.s, m); err != nil {
		return sdui.Result{}, err
	}
	// A message that only stands in the queue leaves the question open.
	if now := ev.s.snapshot(); asked != "" && now.askedID() != asked {
		return sdui.Result{Value: agentsapi.Answered(row, "")}, nil
	}
	return sdui.Result{}, nil
}

func (c *chatRoutes) messageAttachment(ctx context.Context, ev chatAct, a chatAttachment) (attachment, error) {
	if a.Ref == "" && ev.By.Local && ev.IsOwnerHere() && ev.Route == routeBeside && besideTerminal(ev.Params) {
		for _, chip := range c.core.columnChips(ev.WorkspaceID, ev.Params, ev.s.snapshot()) {
			if a.Kind == chip.chip.Kind && (a.Source == chip.chip.ID || a.Path == chip.chip.Path) {
				return chip.att, nil
			}
		}
		if strings.HasPrefix(a.Source, ctxChipPrefix) {
			return attachment{}, errBadAttachment
		}
	}
	return c.attached(ctx, ev.UIEvent, a)
}

func (c *chatRoutes) attached(ctx context.Context, ev pluginsdk.UIEvent, a chatAttachment) (attachment, error) {
	if (!ev.By.Local || !ev.IsOwnerHere()) && (a.Ref == "" || a.Kind == attachSelection) {
		return attachment{}, errBadAttachment
	}
	kinds := []string{attachFileKind, attachImage}
	switch {
	case a.Kind == attachSelection && a.Path != "":
		return attachment{Kind: a.Kind, Path: a.Path, StartLine: a.StartLine, EndLine: a.EndLine, Text: a.Text}, nil
	case !slices.Contains(kinds, a.Kind) || a.Ref == "" && a.Path == "":
		return attachment{}, errBadAttachment
	case a.Ref == "":
		if att, err := attachedImage(a.Path); err == nil {
			return att, nil
		}
		return attachment{Kind: attachFileKind, Path: a.Path}, nil
	}
	path, err := c.host.Uploaded(ctx, ev.By, a.Ref)
	if err != nil {
		return attachment{}, err
	}
	if a.Kind == attachImage {
		data, mime, err := imaging.PrepareUpload(path)
		return attachment{Kind: attachImage, Name: a.Name, MimeType: mime, Data: base64.StdEncoding.EncodeToString(data)}, err
	}
	data, err := os.ReadFile(path)
	return attachment{Kind: attachFileKind, Name: a.Name, Data: base64.StdEncoding.EncodeToString(data)}, err
}
