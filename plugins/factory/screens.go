package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/factoryapi"
)

const (
	routeHome  = "factory.home"
	routePage  = "factory.page"
	pageParam  = "id"
	viewPrefix = "factory.view/"
	pageLocal  = "page/"

	pageNeeds   = "needs"
	pageIdea    = "idea"
	kindBoard   = "board"
	kindCard    = "card"
	kindGate    = "gate"
	kindTeam    = "team"
	kindAgent   = "agent"
	kindHowto   = "howto"
	kindJournal = "journal"
	kindMove    = "move"
	kindDay     = "day"
	kindDayTalk = "daytalk"
	kindDayTidy = "daytidy"

	textGone = "This page is gone"

	keySeparator = " · "

	renderTimeout = 5 * time.Second
	readTimeout   = 4 * time.Second
	keysNode      = "keys"
	actionKey     = "key"
	actionOpen    = "open"
)

var errNotString = errors.New("invalid_params: the value must be a string")

type uiHost interface {
	Invalidate(ctx context.Context, workspaceID, route string, params sdui.Params) error
	ShowPlace(ctx context.Context, workspaceID, route string, params sdui.Params) error
	Focus(ctx context.Context, workspaceID, section, slot string) error
	FocusNode(ctx context.Context, workspaceID, section, slot, node string) error
	PublishPages(ctx context.Context, workspaceID string, list []contract.Activity) error
}

type sdkUI struct {
	*pluginsdk.Host
}

func (u sdkUI) PublishPages(ctx context.Context, workspaceID string, list []contract.Activity) error {
	return pluginsdk.PublishActivities(ctx, u.Host, workspaceID, factorySection, list)
}

type screenUI struct {
	mu    sync.Mutex
	ws    map[string]*pagesUI
	wake  chan struct{}
	asks  int64
	warms coalesce.Keyed
}

type pagesUI struct {
	views  []string
	behind []string
	sent   map[string][sha256.Size]byte
	home   [sha256.Size]byte
	dirty  scope
	minute time.Time
	lines  map[string]*boardLines
	draws  map[string]*pageDraw

	runtimes []RuntimeInfo
	agents   agentpick.Catalog
	branches map[string]BranchList
	docs     map[string]askDocSeen
	waking   map[string]time.Time
	talks    map[string]dayTalk
	plans    map[string]dayPlan
}

type pageDraw struct {
	next chan struct{}
}

type originKey struct{}

type scope struct {
	all    bool
	clock  bool
	cards  map[string]bool
	boards map[string]bool
	lines  map[string]string
}

type pageForm struct {
	Kind    string         `json:",omitzero"`
	Step    string         `json:",omitzero"`
	Level   int            `json:",omitzero"`
	At      string         `json:",omitzero"`
	Runtime string         `json:",omitzero"`
	Pick    agentpick.Pick `json:",omitzero"`
	Rev     int            `json:",omitzero"`
	Lines   []string       `json:",omitzero"`
	Side    string         `json:",omitzero"`
	Cursor  string         `json:",omitzero"`

	Base       []Address `json:",omitzero"`
	Draft      []Address `json:",omitzero"`
	MoreAgents bool      `json:",omitzero"`
	MoreModels bool      `json:",omitzero"`

	Board string `json:",omitzero"`
	About string `json:",omitzero"`
	Code  string `json:",omitzero"`
	Next  string `json:",omitzero"`
	Turn  int    `json:",omitzero"`
	Title string `json:",omitzero"`
	Done  string `json:",omitzero"`
	Error string `json:",omitzero"`
	Busy  string `json:",omitzero"`
	Ask   int64  `json:",omitzero"`

	Cards int    `json:",omitzero"`
	Per   string `json:",omitzero"`

	Merge       mergeDraft    `json:",omitzero"`
	Texts       textsDraft    `json:",omitzero"`
	Council     councilDraft  `json:",omitzero"`
	Branch      branchPick    `json:",omitzero"`
	BranchFirst bool          `json:",omitzero"`
	Branches    branchesDraft `json:",omitzero"`
	Attach      attachDraft   `json:",omitzero"`
	Day         dayDraft      `json:",omitzero"`
}

func (f pageForm) fills() bool {
	return f.Kind != "" && f.Kind != formReview
}

func newScreenUI() *screenUI {
	return &screenUI{ws: map[string]*pagesUI{}, wake: make(chan struct{}, 1)}
}

func (u *screenUI) pages(ws string) *pagesUI {
	p := u.ws[ws]
	if p == nil {
		p = &pagesUI{sent: map[string][sha256.Size]byte{}, draws: map[string]*pageDraw{}, lines: map[string]*boardLines{}, branches: map[string]BranchList{}, docs: map[string]askDocSeen{}, waking: map[string]time.Time{}, talks: map[string]dayTalk{}, plans: map[string]dayPlan{}}
		u.ws[ws] = p
	}
	return p
}

func pageOf(id string) (kind, ref string) {
	switch id {
	case pageNeeds, pageIdea, pageLink, kindDay:
		return id, ""
	case "morning", "mine":
		return pageNeeds, ""
	}
	if strings.HasPrefix(id, "morning?") || strings.HasPrefix(id, pageNeeds+"?") {
		return pageNeeds, ""
	}
	kind, ref, ok := strings.Cut(id, ":")
	if !ok || ref == "" {
		return "", ""
	}
	if base, _, _ := strings.Cut(ref, "?"); !onCardKind(kind) && derivedBoard(base) {
		return "", ""
	}
	if kind == kindCard && dayretro.IsDay(ref) {
		return kindDay, ref
	}
	switch kind {
	case kindBoard, kindCard, kindTeam, kindAgent, kindHowto, kindJournal, kindMove, kindServer, kindDay, kindDayTalk, kindDayTidy, kindTimeline, kindText, kindSteps, kindSpend:
		return kind, ref
	case kindGate:
		board, step, ok := strings.Cut(ref, ":")
		if ok && board != "" && step != "" {
			return kind, ref
		}
	case kindDoc:
		if _, _, _, ok := agentsapi.CutAskDocPage(id); ok {
			return kind, ref
		}
	}
	return "", ""
}

func isNeeds(id string) bool {
	kind, _ := pageOf(id)
	return kind == pageNeeds
}

func pageQuery(ref string) (string, url.Values) {
	return factoryapi.SplitPage(ref)
}

func cardPage(card string) string {
	return kindCard + ":" + card
}

func dayPage(day string) string {
	return kindDay + ":" + day
}

func cardNodes(ref string) string {
	return factoryapi.WithSession(cardPage(ref), "")
}

func boardPage(board string) string {
	return kindBoard + ":" + board
}

func blockedPage(board string) string {
	return boardPage(board) + "?" + atParam + "=" + columnBlocked
}

func movePage(board string) string {
	return kindMove + ":" + board
}

func gatePage(board, step, card string) string {
	id := kindGate + ":" + board + ":" + step
	if card != "" {
		id += "?card=" + card
	}
	return id
}

func pageActivity(id string) string {
	return factorySection + ":" + pageLocal + id
}

func viewSlot(id string) string {
	return viewPrefix + pageLocal + id
}

func pageIDs(activities []string) []string {
	var out []string
	for _, local := range contract.LocalIDs(activities, factorySection) {
		if id, ok := strings.CutPrefix(local, pageLocal); ok && id != "" {
			out = append(out, id)
		}
	}
	return out
}

func openPage(id string) map[string]any {
	return map[string]any{"open": map[string]string{"page": id}}
}

func replacePage(id string) map[string]any {
	return map[string]any{"open": map[string]any{"page": id, "replace": true}}
}

func (a *app) pageTree(ctx context.Context, ws, id string) sdui.Node {
	return a.pageTreeFor(ctx, ws, id, false)
}

func (a *app) pageTreeFor(ctx context.Context, ws, id string, mac bool) sdui.Node {
	if w := a.linkOf(ws, id); w != nil {
		v := w.viewer()
		return a.watchedTree(ws, id, w, v, func() sdui.Node { return v.pageTreeFor(ctx, ws, id, mac) })
	}
	return a.withOwnerStatus(ws, id, a.plainTree(ctx, ws, id, mac))
}

// oldPage is a page that still lives on a slot: its id, and whether the Mac or a phone draws it.
type oldPage struct {
	ws, id, ref string
	mac         bool
}

func (p oldPage) base() string {
	base, _ := pageQuery(p.ref)
	return base
}

// family is one kind of old page. Its entry stands in the file that draws it and goes when the kind gets its route.
type family struct {
	view   func(a *app, ctx context.Context, p oldPage) sdui.Node
	act    func(a *app, ctx context.Context, ev pluginsdk.UIEvent, p oldPage) (any, error)
	covers func(s scope, p oldPage) bool
	clock  func(a *app, p oldPage) bool
}

var families = map[string]family{}

func familyOf(ws, id string, mac bool) (family, oldPage) {
	kind, ref := pageOf(id)
	return families[kind], oldPage{ws: ws, id: id, ref: ref, mac: mac}
}

func (a *app) plainTree(ctx context.Context, ws, id string, mac bool) sdui.Node {
	f, p := familyOf(ws, id, mac)
	if f.view == nil {
		return sdui.Empty(textGone)
	}
	return f.view(a, ctx, p)
}

func pageKeys(id string, actions []pageAction, child sdui.Node) sdui.Node {
	hints := map[string]string{}
	for _, x := range actions {
		for _, node := range x.Nodes {
			hints[id+node] = x.Combos[0]
		}
		if x.Tab != "" {
			hints[x.Tab] = x.Combos[0]
		}
	}
	pressed := pressedCombos(actions)
	n := sdui.Keys(id+"/"+keysNode, pressed, withHints(child, hints))
	if len(pressed) > 0 {
		n = sdui.WithPaneFocus(n)
	}
	n.Props["action"] = actionKey
	n.Props["hints"] = actionHints(actions)
	return sdui.WithKeyEntries(n, keyEntries(actions), true)
}

func keyEntries(actions []pageAction) []sdui.KeyEntry {
	out := make([]sdui.KeyEntry, len(actions))
	for i, x := range actions {
		out[i] = sdui.KeyEntry{Keys: x.Combos, Label: x.Label}
	}
	return out
}

func withHints(n sdui.Node, hints map[string]string) sdui.Node {
	if combo, ok := hints[n.ID]; ok && n.Type == "button" && n.Props["shortcut"] == nil {
		n = sdui.WithHint(n, combo)
	}
	if items, ok := n.Props["items"].([]sdui.Item); ok && n.Type == "tabs" {
		items = slices.Clone(items)
		for i := range items {
			items[i].Hint = hints[items[i].ID]
		}
		n.Props = maps.Clone(n.Props)
		n.Props["items"] = items
	}
	children := slices.Clone(n.Children)
	for i, c := range children {
		children[i] = withHints(c, hints)
	}
	n.Children = children
	return n
}

func (a *app) startScreens() {
	a.store.watch(a.touch)
	a.tl.watch = append(a.tl.watch, func(ws, card string) { a.touch(ws, card, "") })
	a.pl.wg.Add(1)
	go a.renderLoop()
}

func (a *app) touch(ws, card, board string) {
	u := a.ui
	if u == nil || ws == "" {
		return
	}
	u.mu.Lock()
	p := u.pages(ws)
	switch {
	case card == "" && board == "":
		p.dirty.all = true
	case card != "":
		p.dirty.cards = addKey(p.dirty.cards, card)
	}
	if board != "" {
		p.dirty.boards = addKey(p.dirty.boards, board)
	}
	u.mu.Unlock()
	u.poke()
}

func (a *app) touchAll() {
	if a.ui == nil {
		return
	}
	a.ui.mu.Lock()
	spaces := slices.Collect(maps.Keys(a.ui.ws))
	a.ui.mu.Unlock()
	for _, ws := range spaces {
		a.touch(ws, "", "")
	}
}

func (a *app) touchClock(ws string) {
	u := a.ui
	if u == nil || ws == "" {
		return
	}
	minute := a.now().Truncate(time.Minute)
	u.mu.Lock()
	p := u.pages(ws)
	if p.minute.Equal(minute) {
		u.mu.Unlock()
		return
	}
	p.minute, p.dirty.clock = minute, true
	u.mu.Unlock()
	u.poke()
}

func (u *screenUI) poke() {
	select {
	case u.wake <- struct{}{}:
	default:
	}
}

func addKey(m map[string]bool, key string) map[string]bool {
	if m == nil {
		m = map[string]bool{}
	}
	m[key] = true
	return m
}

func (a *app) renderLoop() {
	defer a.pl.wg.Done()
	due := time.NewTimer(0)
	defer due.Stop()
	for {
		select {
		case <-a.pl.bg.Done():
			return
		case <-a.ui.wake:
		case <-due.C:
		}
		var next time.Duration
		a.ui.mu.Lock()
		var dirty []string
		for ws, p := range a.ui.ws {
			if wait := p.linesDue(a.now()); wait > 0 && (next == 0 || wait < next) {
				next = wait
			}
			if len(p.dirty.lines) > 0 || p.dirty.all || p.dirty.clock || len(p.dirty.cards) > 0 || len(p.dirty.boards) > 0 {
				dirty = append(dirty, ws)
			}
		}
		a.ui.mu.Unlock()
		due.Stop()
		if next > 0 {
			due.Reset(next)
		}
		slices.Sort(dirty)
		for _, ws := range dirty {
			a.flush(a.pl.bg, ws)
		}
	}
}

func (a *app) flush(ctx context.Context, ws string) {
	if !a.store.loaded(ws) {
		return
	}
	a.ui.mu.Lock()
	p := a.ui.pages(ws)
	sc := p.dirty
	p.dirty = scope{}
	a.ui.mu.Unlock()
	linked, ended := a.waitLinks(ws, sc.cards)
	if ended || a.waitsChanged(ws, sc.cards) {
		a.poke(ws)
	}
	for _, c := range linked {
		sc.cards = addKey(sc.cards, c.ID)
		a.touchFeeds(ws, c.ID, liveBoard(c.Board))
	}
	if a.uiHost == nil {
		return
	}
	for _, card := range slices.Collect(maps.Keys(sc.cards)) {
		if c, ok := a.store.card(ws, card); ok {
			sc.boards = addKey(sc.boards, liveBoard(c.Board))
			if c.Part != nil {
				sc.cards = addKey(sc.cards, c.Part.Parent)
			}
		}
	}
	a.ui.mu.Lock()
	sc.lines = p.linesDrawn(sc, a.now())
	a.ui.mu.Unlock()
	a.refreshLive(ctx, ws, sc)
	if !sc.all && len(sc.cards) == 0 && len(sc.boards) == 0 {
		if sc.clock && a.hasTalks(ws) {
			a.renderHome(ctx, ws)
		}
		return
	}
	a.renderHome(ctx, ws)
	a.publishPages(ctx, ws)
}

func (a *app) showsClock(ws, id string) bool {
	if v := a.viewerOf(ws, id); v != nil {
		return v.showsClock(ws, id)
	}
	f, p := familyOf(ws, id, false)
	return f.clock != nil && f.clock(a, p)
}

func runs(c Card) bool { return !c.Draft && !closed(c.State) }

func cardRuns(a *app, p oldPage) bool {
	c, ok := a.store.card(p.ws, p.base())
	return ok && runs(c)
}

func (s scope) covers(id string) bool {
	if s.all {
		return true
	}
	f, p := familyOf("", id, false)
	return f.covers != nil && f.covers(s, p)
}

func (s scope) ofBoard(p oldPage) bool { return s.boards[p.base()] }

func (s scope) ofCard(p oldPage) bool { return s.cards[p.base()] || s.lines[p.base()] != "" }

func (s scope) ofAny(oldPage) bool { return len(s.cards) > 0 || len(s.boards) > 0 }

func (a *app) withPlaces(ws, id string, node sdui.Node) sdui.Node {
	node, _ = withViews(node)
	if isDetail(id) && a.pageExists(ws, id) {
		if _, name := a.back(ws, id); name != "" {
			node, _ = withBack(node, id, name)
		}
	}
	return node
}

func (a *app) readPage(ctx context.Context, ws, id string) sdui.Node {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	a.prepare(ctx, ws, id)
	return a.pageTreeFor(ctx, ws, id, true)
}

func (a *app) renderHome(ctx context.Context, ws string) {
	raw, err := json.Marshal(a.homeTree(ws))
	if err != nil {
		return
	}
	sum := sha256.Sum256(raw)
	a.ui.mu.Lock()
	p := a.ui.pages(ws)
	same := p.home == sum
	a.ui.mu.Unlock()
	if same {
		return
	}
	if err := a.uiHost.Invalidate(ctx, ws, routeHome, nil); err != nil {
		logUI("render the sidebar", err)
		return
	}
	a.ui.mu.Lock()
	p.home = sum
	a.ui.mu.Unlock()
}

func (a *app) publishPages(ctx context.Context, ws string) {
	list := []contract.Activity{
		{ID: pageActivity(pageNeeds), Kind: "page", Title: "Needs you", State: "done"},
	}
	for _, b := range a.store.boards(ws) {
		if sh, ok := a.store.share(ws, b.ID); ok && sh.Forgotten {
			continue
		}
		list = append(list, contract.Activity{ID: pageActivity(boardPage(b.ID)), Kind: "page", Title: b.Title, State: "done"})
	}
	if a.days.Any(ws) {
		list = append(list, contract.Activity{ID: pageActivity(kindDay), Kind: "page", Title: nameDay, State: "done"})
	}
	for _, w := range a.links.in(ws) {
		st := w.status()
		list = append(list, contract.Activity{ID: pageActivity(boardPage(st.Board)), Kind: "page", Title: cmp.Or(st.Title, nameBoard), State: "done"})
	}
	rctx, cancel := context.WithTimeout(ctx, renderTimeout)
	defer cancel()
	logUI("publish pages", a.uiHost.PublishPages(rctx, ws, list))
}

func (a *app) uiBusEvent(ctx context.Context, ev pluginsdk.Event) bool {
	switch ev.Topic {
	case contract.TopicUIOpened:
		var p contract.UIPresence
		if json.Unmarshal(ev.Payload, &p) == nil && p.Workspace != "" {
			if err := a.store.ensure(ctx, p.Workspace); err == nil {
				a.touch(p.Workspace, "", "")
			}
		}
	default:
		return false
	}
	return true
}

func (a *app) ensureScreens(ctx context.Context, ws string) error {
	if err := a.store.ensure(ctx, ws); err != nil {
		return err
	}
	logUI("read the daily retros of "+ws, a.days.Load(ctx, ws))
	return nil
}

func (a *app) homeScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := a.ensureScreens(ctx, r.WorkspaceID); err != nil {
		return sdui.Screen{}, err
	}
	return sdui.Screen{Tree: a.homeTree(r.WorkspaceID), Meta: sdui.ScreenMeta{Title: "Factory", DefaultParam: pageNeeds}}, nil
}

func gateOfNode(node string) string {
	page, _, _ := strings.Cut(node, "/")
	if kind, _ := pageOf(page); kind == kindGate {
		return page
	}
	return ""
}

func (a *app) act(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	if v := a.viewerOf(ev.WorkspaceID, id); v != nil {
		return v.watchedAct(ctx, ev, id, mac)
	}
	if w := a.linkOf(ev.WorkspaceID, id); w != nil {
		return a.linkedAct(ctx, ev, id, w, mac)
	}
	if a.onlyReads(ev.WorkspaceID, id, ev) {
		return nil, nil
	}
	switch ev.Action {
	case actionRevealSession, actionOpenSession:
		return a.openSession(ctx, ev, mac)
	case actionStepTimes:
		return a.openTimes(ctx, ev, mac)
	case actionStepOpen:
		return a.openStep(ctx, ev, id, mac)
	case actionOpen:
		if kind, _ := pageOf(id); kind == kindHowto {
			break
		}
		target, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.show(ctx, ev.WorkspaceID, target, mac)
	case actionBack:
		if !mac {
			return nil, nil
		}
		return a.goBack(ctx, ev.WorkspaceID, id)
	case actionView:
		target, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if !isView(target) {
			return nil, nil
		}
		if !mac {
			a.openAnew(ev.WorkspaceID, target)
			return replacePage(target), nil
		}
		return a.show(ctx, ev.WorkspaceID, target, mac)
	case actionOpenDoc:
		path, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if out, ok, err := a.openNumber(ctx, ev, path, mac); ok {
			return out, err
		}
		if mac {
			a.pickedPaper(ev.WorkspaceID, id, ev.NodeID, path)
		}
		return nil, a.openDoc(ctx, ev, path, mac)
	case actionOpenCard:
		card, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.show(ctx, ev.WorkspaceID, a.cardTarget(ev.WorkspaceID, card), mac)
	case actionFolder:
		return nil, a.folderAct(ctx, ev)
	}
	kind, ref := pageOf(id)
	board := viewBoard(id)
	switch {
	case board != "" && ev.Action == actionServer:
		return a.show(ctx, ev.WorkspaceID, serverPage(board), mac)
	case (board != "" || kind == kindServer || kind == kindMove) && (ev.Action == actionTake || ev.Action == actionForget):
		base, _ := pageQuery(ref)
		return nil, a.statusAct(ev, id, base, mac)
	case board != "" && ev.Action == actionKey:
		if combo, _ := stringValue(ev.Value); viewKeyTarget(combo, board) != "" {
			return a.show(ctx, ev.WorkspaceID, viewKeyTarget(combo, board), mac)
		}
	case board != "":
		if b, ok := a.store.board(ev.WorkspaceID, board); ok {
			if out, handled, err := a.boardMenuAct(ctx, ev, id, ev.Action, b, mac); handled {
				return out, err
			}
		}
	}
	if f, p := familyOf(ev.WorkspaceID, id, mac); f.act != nil {
		return f.act(a, ctx, ev, p)
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) openSession(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	if ev.Agent || ev.Caller != "" {
		return nil, errUserOnlyOpen
	}
	run, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	return a.exec.OpenSession(ctx, run, !mac || ev.Action == actionOpenSession)
}

func (a *app) openTimes(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	if ev.Agent || ev.Caller != "" {
		return nil, errUserOnlyOpen
	}
	page, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	session, ok := strings.CutPrefix(page, timesPage)
	if !ok || session == "" {
		return nil, errUnknownRun
	}
	return a.exec.OpenTimes(ctx, ev.WorkspaceID, session, !mac)
}

func (a *app) openStep(ctx context.Context, ev pluginsdk.UIEvent, page string, mac bool) (any, error) {
	if ev.Agent || ev.Caller != "" {
		return nil, errUserOnlyOpen
	}
	session, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	card, _ := factoryapi.CardOf(page)
	c, _ := a.store.card(ev.WorkspaceID, card)
	b, _ := a.store.board(ev.WorkspaceID, c.Board)
	if !a.opens(ev.WorkspaceID, b, c, session) {
		return nil, errUnknownRun
	}
	if !mac {
		return map[string]any{"open": map[string]string{"session": session}}, nil
	}
	return a.show(ctx, ev.WorkspaceID, factoryapi.WithSession(page, session), mac)
}

func (a *app) show(ctx context.Context, ws, target string, mac bool) (any, error) {
	if a.visit != nil {
		return nil, a.visit.open(a, ws, target, false)
	}
	return nil, a.display(ctx, ws, target)
}

// showLive opens the page on its route when the route is built.
func (a *app) showLive(ctx context.Context, ws, page string) (bool, error) {
	at, ok := a.routeOf(ws, page)
	if !ok || !isLive(at.Route) {
		return false, nil
	}
	return true, a.uiHost.ShowPlace(ctx, ws, at.Route, at.Params)
}

func (a *app) display(ctx context.Context, ws, target string) error {
	a = a.root()
	if a.uiHost == nil {
		return nil
	}
	if shown, err := a.showLive(ctx, ws, target); shown {
		return err
	}
	return pluginsdk.ErrGone
}

func (a *app) answerFocus(ws, target string) string {
	if kind, _ := pageOf(target); kind == kindGate {
		switch a.form(ws, target).Kind {
		case formAsk, formBack:
			return target + notesNode
		case formDiscuss:
			return target + aboutNode
		}
		return ""
	}
	card, _ := factoryapi.CardOf(target)
	if card == "" {
		return ""
	}
	if a.form(ws, target).Kind == formDiscuss {
		return target + aboutNode
	}
	c, _ := a.store.card(ws, card)
	q, asks := a.cardQuestion(ws, c.ID)
	if !asks || q.ExecRequest != "" && !q.onCard() {
		return ""
	}
	return questionView{id: answerForm(factoryapi.WithSession(target, ""), q.asked()), form: q.Form}.typesFirst()
}

func (a *app) run(ctx context.Context, ev pluginsdk.UIEvent, command string, args any) (any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return a.command(ctx, nil, pluginsdk.CommandRun{ID: command, WorkspaceID: ev.WorkspaceID, Args: raw, RequestID: ev.RequestID, Agent: ev.Agent, Caller: ev.Caller, Via: ev.Via, By: ev.By, Through: ev.Through})
}

func (a *app) setForm(ws, id string, f pageForm) {
	if a.visit != nil {
		if f.Kind == "" {
			delete(a.visit.Forms, id)
		} else {
			a.visit.Forms[id] = f
		}
		return
	}
}

func (a *app) dropForm(ws, id, kind string) bool {
	if a.visit != nil {
		if a.form(ws, id).Kind != kind {
			return false
		}
		delete(a.visit.Forms, id)
		return true
	}
	return false
}

func (a *app) form(ws, id string) pageForm {
	if a.visit != nil {
		return a.visit.Forms[id]
	}
	return pageForm{}
}

func (a *app) editForm(ws, id string, edit func(*pageForm)) {
	if a.visit != nil {
		f := a.form(ws, id)
		edit(&f)
		a.setForm(ws, id, f)
		return
	}
}

func (a *app) cursor(ws, id string) string {
	if a.visit != nil {
		return a.visit.Cursors[id]
	}
	return ""
}

func (a *app) moveCursor(ws, id string, move func(at string) string) {
	if a.visit != nil {
		a.visit.Cursors[id] = move(a.visit.Cursors[id])
		return
	}
}

func stringValue(raw json.RawMessage) (string, error) {
	s, err := choiceValue(raw)
	if err == nil && s == "" {
		err = errNotString
	}
	return s, err
}

func choiceValue(raw json.RawMessage) (string, error) {
	var s *string
	if err := json.Unmarshal(raw, &s); err != nil || s == nil {
		return "", errNotString
	}
	return *s, nil
}

func fieldsValue(raw json.RawMessage) map[string]string {
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	out := make(map[string]string, len(fields))
	for k, v := range fields {
		switch v := v.(type) {
		case string:
			out[k] = v
		case float64:
			out[k] = strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	return out
}

func logUI(what string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: %s: %v\n", what, err)
	}
}
