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

	"clubmate/pkg/boardwire"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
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
	keysSuffix   = " · ⌘/ all keys"

	renderTimeout = 5 * time.Second
	readTimeout   = 4 * time.Second
	keysNode      = "keys"
	actionKey     = "key"
	actionOpen    = "open"
)

var errNotString = errors.New("invalid_params: the value must be a string")

type uiHost interface {
	Render(ctx context.Context, workspaceID, slot string, n sdui.Node) (int64, error)
	DropSlot(ctx context.Context, workspaceID, slot string) error
	Invalidate(ctx context.Context, workspaceID, route string, params sdui.Params) error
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
	mu   sync.Mutex
	ws   map[string]*pagesUI
	wake chan struct{}
	asks int64
}

type pagesUI struct {
	views  []string
	behind []string
	phone  map[string]bool
	sent   map[string][sha256.Size]byte
	home   [sha256.Size]byte
	dirty  scope
	forms  map[string]pageForm
	hist   history
	minute time.Time
	front  string
	lines  map[string]*boardLines
	shown  map[string]shownGate
	ends   map[string]gateSeen
	cursor map[string]string
	draws  map[string]*pageDraw

	runtimes []RuntimeInfo
	agents   agentpick.Catalog
	branches map[string]BranchList
	unfolded map[string]bool
	answered []answeredNeed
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
	Kind    string
	Step    string
	Level   int
	At      string
	Runtime string
	Pick    agentpick.Pick
	Rev     int
	Note    string
	Lines   []string
	Side    string
	Cursor  string

	Base       []Address
	Draft      []Address
	MoreAgents bool
	MoreModels bool

	Board string
	About string
	Code  string
	Next  string
	Turn  int
	Title string
	Done  string
	Error string
	Busy  string
	Ask   int64

	Cards int
	Per   string

	Merge       mergeDraft
	Texts       textsDraft
	Council     councilDraft
	Branch      branchPick
	BranchFirst bool
	Branches    branchesDraft
	Attach      attachDraft
	Day         dayDraft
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
		p = &pagesUI{phone: map[string]bool{}, sent: map[string][sha256.Size]byte{}, forms: map[string]pageForm{}, shown: map[string]shownGate{}, ends: map[string]gateSeen{}, cursor: map[string]string{}, draws: map[string]*pageDraw{}, lines: map[string]*boardLines{}, unfolded: map[string]bool{}, branches: map[string]BranchList{}, docs: map[string]askDocSeen{}, waking: map[string]time.Time{}, talks: map[string]dayTalk{}, plans: map[string]dayPlan{}}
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
	if strings.HasPrefix(id, "morning?") {
		return pageNeeds, ""
	}
	kind, ref, ok := strings.Cut(id, ":")
	if !ok || ref == "" {
		return "", ""
	}
	if base, _, _ := strings.Cut(ref, "?"); kind != kindCard && derivedBoard(base) {
		return "", ""
	}
	if kind == kindCard && dayretro.IsDay(ref) {
		return kindDay, ref
	}
	switch kind {
	case kindBoard, kindCard, kindTeam, kindAgent, kindHowto, kindJournal, kindMove, kindServer, kindDay, kindDayTalk, kindDayTidy:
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
		return a.watchedTree(ctx, ws, id, w, mac)
	}
	return a.withOwnerStatus(ws, id, a.plainTree(ctx, ws, id, mac))
}

func (a *app) plainTree(ctx context.Context, ws, id string, mac bool) sdui.Node {
	kind, ref := pageOf(id)
	switch kind {
	case pageNeeds:
		return a.needsView(ctx, ws, mac)
	case kindBoard:
		return a.boardView(ws, ref, mac)
	case kindCard:
		return a.cardView(ws, ref, mac)
	case kindGate:
		return a.gateView(ctx, ws, ref, mac)
	case kindJournal:
		return a.journalView(ws, id, ref, mac)
	case pageIdea:
		return a.ideaView(ws, id)
	case kindTeam:
		return a.teamView(ws, id, ref, mac)
	case kindAgent:
		return a.profileView(ws, id, ref, mac)
	case kindHowto:
		return a.howtoView(ws, id, ref, mac)
	case pageLink:
		return a.linkView(ctx, ws, id, mac)
	case kindMove:
		return a.moveView(ws, id, ref, mac)
	case kindServer:
		return a.serverView(ws, id, ref)
	case kindDoc:
		return a.docView(ws, id, mac)
	case kindDay:
		return a.dayView(ctx, ws, id, ref, mac)
	case kindDayTalk:
		return a.dayTalkView(ctx, ws, id, ref, mac)
	case kindDayTidy:
		return a.dayTidyView(ctx, ws, id, ref, mac)
	}
	return sdui.Empty(textGone)
}

func pageKeys(id string, keys []string, hints string, child sdui.Node) sdui.Node {
	n := sdui.WithPaneFocus(sdui.Keys(id+"/"+keysNode, keys, child))
	n.Props["action"] = actionKey
	n.Props["hints"] = hints
	return n
}

func (a *app) keyLine(ws, id string) string {
	if v := a.viewerOf(ws, id); v != nil {
		return watchedKeyLine(v.keyLine(ws, id), id)
	}
	if board := a.pageBoard(ws, id); board != "" && !a.watches() && a.stoppedHere(ws, board) {
		return watchedKeyLine(a.boardKeyLine(ws, id), id)
	}
	return a.boardKeyLine(ws, id)
}

func watchedKeyLine(line, id string) string {
	if kind, _ := pageOf(id); kind == kindTeam {
		return watchedTeamLine
	}
	return watchedLine(line)
}

func (a *app) boardKeyLine(ws, id string) string {
	if w := a.linkOf(ws, id); w != nil {
		if w.status().State == boardwire.MemberWaiting {
			return waitKeyLine
		}
		return ""
	}
	kind, ref := pageOf(id)
	switch kind {
	case kindCard:
		card, _ := pageQuery(ref)
		return a.cardKeyText(ws, card, a.cardLineKeys(ws, id, ref))
	case kindGate:
		return a.gateLine(ws, ref)
	case kindJournal:
		_, q := pageQuery(ref)
		return journalKeyLine(journalFilterOf(q))
	case kindHowto:
		if b, ok := a.store.board(ws, viewBoard(id)); ok {
			return howtoKeyLine(b, a.form(ws, id).Kind)
		}
	case kindAgent:
		return a.profileLine(ws, id, ref)
	case kindMove:
		return a.moveLine(ws, ref)
	case kindDay:
		return a.dayKeyLine(ws, ref)
	case kindDayTalk:
		return a.dayTalkLine(ws, ref)
	case kindTeam:
		if b, ok := a.store.board(ws, viewBoard(id)); ok {
			f := a.teamForm(ws, id, ref, b, true)
			if f.Done != "" {
				return closeKeyLine
			}
			return teamKeyLine(b, f)
		}
	}
	return macKeyLine(id)
}

func macKeyLine(id string) string {
	kind, _ := pageOf(id)
	switch kind {
	case pageNeeds:
		return needsKeyHints
	case kindBoard:
		return boardKeyLine
	case kindCard:
		return cardKeyLine
	case kindGate:
		return gateKeyLine
	case kindAgent:
		return profileKeyLine
	case kindHowto:
		return newBoardKeyLine
	case pageIdea:
		return ideaKeyLine
	case pageLink:
		return linkKeyLine
	case kindServer:
		return backKeyLine
	case kindDayTidy:
		return dayTidyKeyLine
	}
	return ""
}

func shortKeyLine(line string) string {
	parts := strings.Split(line, keySeparator)
	short := parts[:min(2, len(parts))]
	if i := slices.IndexFunc(parts, func(p string) bool { return strings.HasPrefix(p, "Esc ") }); i >= 0 {
		short = []string{parts[0], parts[i]}
	}
	return strings.Join(short, keySeparator) + keysSuffix
}

func withKeyLine(n sdui.Node, line string) (sdui.Node, bool) {
	return withHeader(n, func(children []sdui.Node, i int) []sdui.Node {
		children[i].Props["keys"] = line + keysSuffix
		children[i].Props["keysShort"] = shortKeyLine(line)
		return children
	})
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
	shown := append(slices.Clone(p.views), p.behind...)
	phone := slices.Sorted(maps.Keys(p.phone))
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
	covers := func(id string) bool {
		parent, part := a.parentOfPage(ws, id)
		return sc.covers(id) || part && sc.cards[parent.ID] || sc.clock && a.showsClock(ws, id)
	}
	for _, id := range shown {
		if covers(id) {
			a.renderView(ctx, ws, id)
		}
	}
	for _, id := range phone {
		if covers(id) {
			logUI("render page "+id, a.uiHost.Invalidate(ctx, ws, routePage, sdui.Params{pageParam: id}))
		}
	}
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
	runs := func(c Card) bool { return !c.Draft && !closed(c.State) }
	kind, ref := pageOf(id)
	base, _ := pageQuery(ref)
	switch kind {
	case kindCard:
		c, ok := a.store.card(ws, base)
		return ok && runs(c)
	case kindJournal:
		return slices.ContainsFunc(a.store.cards(ws, base), runs)
	case kindDay, kindDayTalk:
		d, ok := a.dayOf(ws, base)
		return ok && d.Open()
	case kindGate, pageNeeds:
		return a.hasTalks(ws)
	}
	return false
}

func (s scope) covers(id string) bool {
	if s.all {
		return true
	}
	kind, ref := pageOf(id)
	base, _ := pageQuery(ref)
	switch kind {
	case kindCard:
		return s.cards[base] || s.lines[base] != ""
	case kindMove:
		return s.boards[base] || base == boardNew && len(s.boards) > 0
	case kindBoard:
		return s.boards[base] || slices.Contains(slices.Collect(maps.Values(s.lines)), base)
	case kindTeam, kindHowto, kindJournal, kindServer:
		return s.boards[base]
	case kindGate:
		board, _, _ := strings.Cut(base, ":")
		return s.boards[board]
	case kindDoc:
		card, _, _, _ := agentsapi.CutAskDocPage(id)
		return s.cards[card]
	case pageNeeds, pageIdea, pageLink, kindAgent:
		return len(s.cards) > 0 || len(s.boards) > 0
	}
	return false
}

func (a *app) renderView(ctx context.Context, ws, id string) {
	a.ui.mu.Lock()
	draws := a.ui.pages(ws).draws
	if d := draws[id]; d != nil {
		if d.next == nil {
			d.next = make(chan struct{})
		}
		drawn := d.next
		a.ui.mu.Unlock()
		select {
		case <-drawn:
		case <-ctx.Done():
		}
		return
	}
	d := &pageDraw{}
	draws[id] = d
	a.ui.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	var drawn chan struct{}
	for {
		a.drawView(ctx, ws, id)
		a.ui.mu.Lock()
		if drawn != nil {
			close(drawn)
		}
		drawn, d.next = d.next, nil
		if drawn == nil {
			delete(draws, id)
			a.ui.mu.Unlock()
			return
		}
		a.ui.mu.Unlock()
	}
}

func (a *app) drawView(ctx context.Context, ws, id string) {
	node, _ := withViews(a.readPage(ctx, ws, id))
	if line := pageKeyLine(a.keyLine(ws, id), node, id); line != "" {
		node, _ = withKeyLine(node, line)
	}
	if isDetail(id) && a.pageExists(ws, id) {
		if _, name := a.back(ws, id); name != "" {
			node, _ = withBack(node, id, name)
		}
	}
	raw, err := json.Marshal(node)
	if err != nil {
		logUI("encode page "+id, err)
		return
	}
	sum := sha256.Sum256(raw)
	slot := viewSlot(id)
	a.ui.mu.Lock()
	same := a.ui.pages(ws).sent[slot] == sum
	a.ui.mu.Unlock()
	if same {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, renderTimeout)
	defer cancel()
	if _, err := a.uiHost.Render(rctx, ws, slot, node); err != nil {
		logUI("render "+slot, err)
		return
	}
	a.ui.mu.Lock()
	a.ui.pages(ws).sent[slot] = sum
	a.ui.mu.Unlock()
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

func (a *app) screenEvent(ctx context.Context, payload json.RawMessage) {
	var s contract.UIScreen
	if err := json.Unmarshal(payload, &s); err != nil || s.Workspace == "" {
		return
	}
	if err := a.ensureScreens(ctx, s.Workspace); err != nil {
		logUI("load "+s.Workspace, err)
		return
	}
	front, behind := pageIDs(s.Views), pageIDs(s.ViewsBehind)
	keep := map[string]bool{}
	for _, id := range append(slices.Clone(front), behind...) {
		keep[viewSlot(id)] = true
	}
	a.ui.mu.Lock()
	p := a.ui.pages(s.Workspace)
	p.views, p.behind = front, behind
	if !slices.ContainsFunc(front, isNeeds) {
		p.answered = nil
	}
	maps.DeleteFunc(p.docs, func(id string, _ askDocSeen) bool { return !keep[viewSlot(id)] })
	var gone []string
	for slot := range p.sent {
		if !keep[slot] {
			gone = append(gone, slot)
			delete(p.sent, slot)
		}
	}
	a.ui.mu.Unlock()
	if len(front) > 0 {
		a.arriveFront(s.Workspace, front[0])
		a.lookAtPage(s.Workspace, front[0])
		a.renderHome(ctx, s.Workspace)
	}
	for _, id := range append(front, behind...) {
		a.renderView(ctx, s.Workspace, id)
	}
	slices.Sort(gone)
	for _, slot := range gone {
		logUI("drop "+slot, a.uiHost.DropSlot(ctx, s.Workspace, slot))
	}
}

func (a *app) uiBusEvent(ctx context.Context, ev pluginsdk.Event) bool {
	switch ev.Topic {
	case contract.TopicUIScreen:
		a.screenEvent(ctx, ev.Payload)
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

func (a *app) pageScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := a.ensureScreens(ctx, r.WorkspaceID); err != nil {
		return sdui.Screen{}, err
	}
	id := r.Params[pageParam]
	a.ui.mu.Lock()
	p := a.ui.pages(r.WorkspaceID)
	seen := p.phone[id]
	p.phone[id] = true
	a.ui.mu.Unlock()
	if !seen {
		a.lookAtPage(r.WorkspaceID, id)
	}
	a.prepare(ctx, r.WorkspaceID, id)
	return sdui.Screen{Tree: a.pageTree(ctx, r.WorkspaceID, id), Meta: sdui.ScreenMeta{Title: "Factory"}}, nil
}

func (a *app) pageClosed(_ context.Context, r pluginsdk.ScreenRequest) {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	p, id := a.ui.pages(r.WorkspaceID), r.Params[pageParam]
	delete(p.phone, id)
	kind, ref := pageOf(id)
	switch {
	case kind == pageLink || kind == pageIdea:
		delete(p.forms, id)
	case (kind == kindTeam || kind == kindHowto) && strings.Contains(ref, "?"):
		if base, _ := pageQuery(ref); id != mergeFormPage(base) || p.forms[rulePage(base)].Kind == "" {
			delete(p.forms, id)
		}
	}
}

func eventPage(ev pluginsdk.UIEvent) (id string, mac bool) {
	if id, ok := strings.CutPrefix(ev.Slot, viewPrefix+pageLocal); ok {
		return id, true
	}
	if ev.Route == routePage {
		return cmp.Or(gateOfNode(ev.NodeID), ev.Params[pageParam]), false
	}
	return "", false
}

func gateOfNode(node string) string {
	page, _, _ := strings.Cut(node, "/")
	if kind, _ := pageOf(page); kind == kindGate {
		return page
	}
	return ""
}

func (a *app) uiEvent(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	ws := ev.WorkspaceID
	if err := a.store.ensure(ctx, ws); err != nil {
		return nil, err
	}
	id, mac := eventPage(ev)
	out, err := a.act(context.WithValue(withAction(ctx), originKey{}, id), ev, id, mac)
	if id != "" {
		a.rerender(ctx, ws, id, mac)
	}
	return out, err
}

func (a *app) rerender(ctx context.Context, ws, id string, mac bool) {
	if a.uiHost == nil {
		return
	}
	if mac {
		a.renderView(ctx, ws, id)
		return
	}
	logUI("render page "+id, a.uiHost.Invalidate(ctx, ws, routePage, sdui.Params{pageParam: id}))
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
	}
	switch kind {
	case kindBoard:
		return a.boardAct(ctx, ev, viewBoard(id), mac)
	case kindCard:
		base, _ := pageQuery(ref)
		if b, f, ok := a.joinCardForm(ev.WorkspaceID, id, base); ok {
			return a.joinCardAct(ctx, ev, id, b, f, mac)
		}
		return a.cardAct(ctx, ev, cardNodes(ref), ref, mac)
	case kindGate:
		return a.gateAct(ctx, ev, id, ref, mac)
	case kindJournal:
		return a.journalAct(ctx, ev, ref, mac)
	case kindTeam:
		return a.teamAct(ctx, ev, id, ref, mac)
	case kindAgent:
		return a.profileAct(ctx, ev, id, ref, mac)
	case kindHowto:
		return a.howtoAct(ctx, ev, id, ref, mac)
	case pageIdea:
		return a.ideaAct(ctx, ev, id, mac)
	case pageNeeds:
		return a.needsAct(ctx, ev, mac)
	case pageLink:
		return a.linkAct(ctx, ev, id, mac)
	case kindMove, kindServer:
		return a.shareAct(ctx, ev, id, ref, mac)
	case kindDoc:
		return a.docAct(ctx, ev, id, mac)
	case kindDay:
		return a.dayAct(ctx, ev, id, ref, mac)
	case kindDayTalk:
		return a.dayTalkAct(ctx, ev, id, ref, mac)
	case kindDayTidy:
		return a.dayTidyAct(ctx, ev, id, ref, mac)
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
	a = a.root()
	a.openAnew(ws, target)
	if !mac {
		return openPage(target), nil
	}
	if a.uiHost == nil {
		return nil, nil
	}
	from, _ := ctx.Value(originKey{}).(string)
	a.push(ws, from, target)
	return nil, a.display(ctx, ws, target)
}

func (a *app) display(ctx context.Context, ws, target string) error {
	a = a.root()
	if a.uiHost == nil {
		return nil
	}
	a.renderView(ctx, ws, target)
	a.renderHome(ctx, ws)
	if field := a.answerFocus(ws, target); field != "" {
		return a.uiHost.FocusNode(ctx, ws, factorySection, viewSlot(target), field)
	}
	return a.uiHost.Focus(ctx, ws, factorySection, viewSlot(target))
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
	return a.command(ctx, nil, pluginsdk.CommandRun{ID: command, WorkspaceID: ev.WorkspaceID, Args: raw, Agent: ev.Agent, Caller: ev.Caller, Via: ev.Via})
}

func (a *app) setForm(ws, id string, f pageForm) {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	if f.Kind == "" {
		delete(a.ui.pages(ws).forms, id)
		return
	}
	a.ui.pages(ws).forms[id] = f
}

func (a *app) form(ws, id string) pageForm {
	if a.ui == nil {
		return pageForm{}
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return a.ui.pages(ws).forms[id]
}

func (a *app) editForm(ws, id string, edit func(*pageForm)) {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	forms := a.ui.pages(ws).forms
	f := forms[id]
	edit(&f)
	if f.Kind != "" {
		forms[id] = f
	}
}

func (a *app) cursor(ws, id string) string {
	if a.ui == nil {
		return ""
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return a.ui.pages(ws).cursor[id]
}

func (a *app) moveCursor(ws, id string, move func(at string) string) {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	p := a.ui.pages(ws)
	p.cursor[id] = move(p.cursor[id])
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
