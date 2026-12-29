package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/factoryapi"
)

const (
	kindCard      = "card"
	factoryPlugin = "factory"
	cardRequest   = "card:"
	storeLead     = "Answer on the Mac · "
	factoryWord   = "Factory"
)

var (
	errNeedsHome  = errors.New("invalid_params: only the plugin named in home may set its needs entries")
	errNeedsEntry = errors.New("invalid_params: every needs entry has a unique id of a lowercase prefix, _ and 16 hex digits (fc_0123456789abcdef), with .N for a part of a card, and a title")
	errNeedsChat  = errors.New("invalid_params: noChat is a list of card ids")
	errNeedsPage  = errors.New("invalid_params: settings names the page of the plugin in home, and such an entry has no card")
	errNeedsSpace = errors.New("invalid_params: workspace is the workspace of the call")
)

var entryIDPattern = regexp.MustCompile(`^[a-z]{2,8}_[0-9a-f]{16}(\.[1-9][0-9]?)?$`)

type needEntry = agentsapi.NeedEntry

type homeNeed = asking.HomeNeed

type cardNeeds struct {
	mu       sync.Mutex
	byWS     map[string]map[string][]needEntry
	answered map[string]map[cardKey]bool
	noChat   map[string]map[string][]string

	// people holds the entries that wait for other people than the owner. It has its own lock.
	people personNeeds
}

func (n *cardNeeds) setNoChat(workspace, home string, cards []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.noChat == nil {
		n.noChat = map[string]map[string][]string{}
	}
	if n.noChat[workspace] == nil {
		n.noChat[workspace] = map[string][]string{}
	}
	n.noChat[workspace][home] = slices.Clone(cards)
}

func (n *cardNeeds) hidesChat(workspace, card string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, cards := range n.noChat[workspace] {
		if slices.Contains(cards, card) {
			return true
		}
	}
	return false
}

func homeKey(workspace, home string) string {
	return workspace + "/" + home
}

type cardKey struct {
	Card    string
	Request string
}

func keyOfCard(e needEntry) cardKey {
	return cardKey{Card: e.ID, Request: e.FactoryRequest}
}

func (n *cardNeeds) set(workspace, home string, entries []needEntry) (prev, kept []needEntry) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.byWS == nil {
		n.byWS = map[string]map[string][]needEntry{}
	}
	if n.byWS[workspace] == nil {
		n.byWS[workspace] = map[string][]needEntry{}
	}
	prev = n.byWS[workspace][home]
	kept, n.answered = withoutAnswered(entries, homeKey(workspace, home), n.answered, keyOfCard)
	n.putLocked(workspace, home, kept)
	return prev, kept
}

func (n *cardNeeds) putLocked(workspace, home string, entries []needEntry) {
	if len(entries) == 0 {
		delete(n.byWS[workspace], home)
		return
	}
	n.byWS[workspace][home] = slices.Clone(entries)
}

func (n *cardNeeds) take(workspace, home string, key cardKey) []needEntry {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.byWS[workspace] == nil || key.Request == "" {
		return nil
	}
	left, taken := takeAnswered(n.byWS[workspace][home], func(e needEntry) bool { return keyOfCard(e) == key })
	n.answered = rememberAnswered(n.answered, homeKey(workspace, home), key, taken)
	n.putLocked(workspace, home, left)
	return taken
}

func (n *cardNeeds) list(workspace string) []homeNeed {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []homeNeed
	for _, home := range slices.Sorted(maps.Keys(n.byWS[workspace])) {
		for _, e := range n.byWS[workspace][home] {
			out = append(out, homeNeed{Home: home, Entry: e})
		}
	}
	return out
}

func (n *cardNeeds) listed(workspace, id string) bool {
	return slices.ContainsFunc(n.list(workspace), func(h homeNeed) bool { return h.Entry.ID == id })
}

func (n *cardNeeds) settings(workspace, id string) string {
	for _, h := range n.list(workspace) {
		if h.Entry.ID == id {
			return h.Entry.Settings
		}
	}
	return ""
}

func (n *cardNeeds) workspaces() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	for ws, homes := range n.byWS {
		if len(homes) > 0 {
			out = append(out, ws)
		}
	}
	return out
}

func (n *cardNeeds) dropHome(home string) map[string][]needEntry {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := map[string][]needEntry{}
	for _, homes := range n.noChat {
		delete(homes, home)
	}
	for ws, homes := range n.byWS {
		if prev, ok := homes[home]; ok {
			out[ws] = prev
			delete(homes, home)
		}
	}
	return out
}

func (n *cardNeeds) forget(workspace string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.byWS, workspace)
	delete(n.noChat, workspace)
	maps.DeleteFunc(n.answered, func(list string, _ map[cardKey]bool) bool { return strings.HasPrefix(list, workspace+"/") })
}

func (a *app) needsSetCommand(ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.NeedsSet) (any, error) {
	if args.Home == "" || cmd.Via != args.Home || cmd.Agent {
		return nil, errNeedsHome
	}
	if args.Workspace != "" && args.Workspace != cmd.WorkspaceID {
		return nil, errNeedsSpace
	}
	seen := map[string]bool{}
	for _, e := range args.Entries {
		if !entryIDPattern.MatchString(e.ID) || e.Title == "" || seen[keyOfNeed(e)] || strings.ContainsAny(e.To, " /") {
			return nil, errNeedsEntry
		}
		if e.Settings != "" && (e.Settings != args.Home || e.Card != nil) {
			return nil, errNeedsPage
		}
		seen[keyOfNeed(e)] = true
	}
	if slices.ContainsFunc(args.NoChat, func(id string) bool { return !entryIDPattern.MatchString(id) }) {
		return nil, errNeedsChat
	}
	a.cardNeeds.setNoChat(cmd.WorkspaceID, args.Home, args.NoChat)
	a.setCardNeeds(ctx, cmd.WorkspaceID, args.Home, args.Entries)
	return nil, nil
}

func (a *app) setCardNeeds(ctx context.Context, workspace, home string, entries []needEntry) {
	mine, others := splitNeeds(datedNeeds(entries, append(a.cardNeeds.list(workspace), a.cardNeeds.people.List(workspace)...), home, time.Now()))
	old, kept := a.cardNeeds.set(workspace, home, mine)
	a.cardNeedsChanged(ctx, workspace, home, old, kept, true)
	oldOthers := a.cardNeeds.people.set(ctx, workspace, home, others)
	if a.notes != nil {
		l := listOfCards(workspace, home, append(slices.Clone(old), oldOthers...), append(slices.Clone(kept), others...))
		l.listed = func(key string) bool {
			return a.cardNeeds.listed(workspace, key) || a.cardNeeds.people.listed(workspace, key)
		}
		a.notes.cardsListed(l)
	}
}

// datedNeeds keeps the start of an entry that was listed before with none of its own.
func datedNeeds(entries []needEntry, prev []homeNeed, home string, now time.Time) []needEntry {
	entries = slices.Clone(entries)
	for i := range entries {
		if entries[i].To == contract.PersonOwner {
			entries[i].To = ""
		}
		if !contract.ValidPage(entries[i].Page) {
			entries[i].Page = ""
		}
		if !entries[i].Since.IsZero() {
			continue
		}
		entries[i].Since = now
		if j := slices.IndexFunc(prev, func(h homeNeed) bool { return h.Home == home && keyOfNeed(h.Entry) == keyOfNeed(entries[i]) }); j >= 0 {
			entries[i].Since = prev[j].Entry.Since
		}
	}
	return entries
}

func (a *app) cardNeedAnswered(ctx context.Context, workspace, home string, key cardKey) {
	if taken := a.cardNeeds.take(workspace, home, key); len(taken) > 0 {
		a.cardNeedsChanged(ctx, workspace, home, taken, nil, true)
	}
}

func (a *app) cardNeedsChanged(ctx context.Context, workspace, home string, prev, next []needEntry, withdraw bool) {
	for _, e := range cardNeedChanges(workspace, prev, next) {
		if a.host == nil {
			break
		}
		if _, err := a.host.Publish(ctx, agentsapi.TopicChanged, e); err != nil {
			fmt.Fprintln(os.Stderr, "agents: publish:", err)
		}
	}
	for _, e := range next {
		if e.Held || slices.ContainsFunc(prev, func(p needEntry) bool { return p.ID == e.ID }) {
			continue
		}
		a.notes.cardAsks(workspace, home, e, func() bool { return a.cardNeeds.listed(workspace, e.ID) })
	}
	for _, e := range prev {
		if withdraw && a.notes != nil && !slices.ContainsFunc(next, func(n needEntry) bool { return n.ID == e.ID }) {
			a.notes.withdrawn(cardResolved(workspace, e.ID))
		}
	}
	a.flows.StaleReads(workspace)
	if a.host != nil {
		a.workspaceState(workspace).kick()
		a.flowNeedsMoved(workspace)
	}
}

func cardNeedChanges(workspace string, prev, next []needEntry) []agentsapi.Changed {
	var out []agentsapi.Changed
	for _, e := range next {
		i := slices.IndexFunc(prev, func(p needEntry) bool { return p.ID == e.ID })
		switch {
		case i < 0 && e.Held:
		case i < 0:
			out = append(out, agentsapi.Changed{Workspace: workspace, Session: e.ID, Kind: agentsapi.ChangeStatus, Status: statusWaiting, Request: cardRequest + e.ID, RequestKind: agentsapi.RequestGate})
		case prev[i].Held != e.Held:
			out = append(out, agentsapi.Changed{Workspace: workspace, Session: e.ID, Kind: agentsapi.ChangeStatus})
		case asksAnew(prev[i], e):
			out = append(out, agentsapi.Changed{Workspace: workspace, Session: e.ID, Kind: agentsapi.ChangeNeeds})
		}
	}
	return out
}

func asksAnew(p, n needEntry) bool {
	sameEnd := p.Deadline == nil && n.Deadline == nil || p.Deadline != nil && n.Deadline != nil && p.Deadline.Equal(*n.Deadline)
	return !sameEnd || p.FactoryRequest != n.FactoryRequest || p.Page != n.Page || p.Question != n.Question || p.Reply != n.Reply || p.DeadlineBy != n.DeadlineBy || p.Title != n.Title || talkSessionOf(p) != talkSessionOf(n)
}

// cardAsks tells the one whom the entry waits for, once for each request.
func (n *notifier) cardAsks(workspace, home string, e needEntry, still func() bool) {
	if n == nil {
		return
	}
	post := notifyPost{To: e.To, WorkspaceID: workspace, Session: e.ID, Collapse: e.ID, Title: e.Title, Message: cmp.Or(e.Text, e.Title), Kind: notifyAsks, Request: cardRequest + e.ID, Source: cmp.Or(e.Label, factoryWord), MacMessage: cmp.Or(cardWords(e.Text), e.Title)}
	post.Open = needTarget(home, e)
	n.cardedIf(cardPost{post: post, still: still, card: &postedCard{Workspace: workspace, Home: home, Request: e.FactoryRequest}})
}

func needTarget(home string, e needEntry) *contract.NotificationOpen {
	if e.Page == "" {
		return nil
	}
	page := e.Page
	if home == factoryPlugin && (e.Kind == agentsapi.DecideGate || e.Kind == agentsapi.DecideGivenBack) && e.FactoryRequest != "" && strings.HasPrefix(page, "gate:") {
		page = "gate:" + e.FactoryRequest + "?card=" + e.ID
	}
	return &contract.NotificationOpen{Section: home, Page: page}
}

func cardWords(text string) string {
	return strings.TrimPrefix(text, storeLead)
}

func (a *app) dropHomeNeeds(ctx context.Context, home string, off bool) {
	for ws, prev := range a.cardNeeds.dropHome(home) {
		a.cardNeedsChanged(ctx, ws, home, prev, nil, off)
	}
	a.cardNeeds.people.dropHome(ctx, home, off)
}

func (a *app) cardRows(workspace string) []sessionInfo {
	var out []sessionInfo
	for _, h := range a.cardNeeds.list(workspace) {
		if !h.Entry.Held {
			out = append(out, cardInfo(workspace, h))
		}
	}
	return out
}

func cardInfo(workspace string, h homeNeed) sessionInfo {
	e := h.Entry
	since := e.Since
	card := e.Card
	if card == nil && e.Settings == "" {
		card = &agentsapi.Card{ID: e.ID, BoardTitle: e.Label, Title: e.Title}
	}
	return sessionInfo{
		record:          &record{ID: e.ID, Workspace: workspace, Title: e.Title, Status: statusWaiting, Card: card, CreatedAt: since, UpdatedAt: since},
		Kind:            kindCard,
		Home:            h.Home,
		Label:           e.Label,
		Settings:        e.Settings,
		PendingSummary:  &pendingSummary{Kind: pendingQuestion, Text: e.Text, At: since},
		NeedsYou:        true,
		NeedsYouSince:   &since,
		Group:           groupNeedsYou,
		NotifyEffective: notifyAll,
		askedBy:         e.Session,
		Talk:            e.Talk,
		entry:           &e,
	}
}

func underCards(infos []sessionInfo) {
	entries := map[string]string{}
	for _, info := range infos {
		if info.Kind == kindCard && info.askedBy != "" {
			entries[info.askedBy] = info.ID
		}
		if talk := info.talkSession(); talk != "" {
			entries[talk] = info.ID
		}
	}
	if len(entries) == 0 {
		return
	}
	for i := range infos {
		if infos[i].Kind != "" {
			continue
		}
		if entry, ok := entries[infos[i].ID]; ok {
			infos[i].RowUnder, infos[i].NestUnder, infos[i].underCard = entry, entry, true
		}
	}
}

func (i sessionInfo) talkSession() string {
	if i.entry == nil {
		return ""
	}
	return talkSessionOf(*i.entry)
}

func talkSessionOf(e needEntry) string {
	if e.Talk == nil {
		return ""
	}
	return e.Talk.Session
}

func (a *app) cardRetry(workspace string, args newArgs) (newResult, bool) {
	if args.Card == nil || args.Session == "" {
		return newResult{}, false
	}
	s, err := a.lookup(workspace, args.Session)
	if err != nil {
		return newResult{}, false
	}
	rec := s.snapshot()
	if rec.Card == nil || rec.Card.ID != args.Card.ID {
		return newResult{}, false
	}
	return newResult{Session: rec.ID, Worktree: rec.Worktree}, true
}

const (
	cardItemPrefix = "card:"
	cardIcon       = "rectangle.stack"
	backCardLabel  = "Back to the card"
	backCardKey    = "cmd+["
	actBackToCard  = "backToCard"
	cardChipFormat = "#%d · %s step"
	cardFactFormat = "#%d %s"
)

func cardChip(c *agentsapi.Card, title string) string {
	step := cmp.Or(c.StepTitle, c.Step)
	numbered := c.Number > 0 && !titleHasNumber(title, c.Number)
	switch {
	case numbered && step != "":
		return fmt.Sprintf(cardChipFormat, c.Number, step)
	case step != "":
		return step + " step"
	case numbered:
		return fmt.Sprintf("#%d", c.Number)
	case c.Number > 0:
		return ""
	}
	return c.Title
}

func titleHasNumber(title string, number int) bool {
	rest, ok := strings.CutPrefix(title, fmt.Sprintf("#%d", number))
	return ok && (rest == "" || rest[0] < '0' || rest[0] > '9')
}

func cardFact(c *agentsapi.Card) string {
	if c.Number > 0 {
		return fmt.Sprintf(cardFactFormat, c.Number, c.Title)
	}
	return c.Title
}

func (a *app) backToCard(ctx context.Context, ev pluginsdk.UIEvent) error {
	sid, _, _ := strings.Cut(ev.NodeID, "/")
	s, err := a.lookup(ev.WorkspaceID, sid)
	if err != nil {
		return err
	}
	card := s.snapshot().aboutCard()
	if card == nil {
		return nil
	}
	return a.revealCard(ctx, ev.WorkspaceID, card.ID)
}

func (a *app) openSettings(ev pluginsdk.UIEvent) any {
	id, err := treeItemID(ev)
	if err != nil {
		return nil
	}
	id = strings.TrimPrefix(strings.TrimPrefix(id, mirrorPrefix), cardItemPrefix)
	page := a.cardNeeds.settings(ev.WorkspaceID, id)
	if page == "" {
		return nil
	}
	return map[string]any{"open": map[string]string{"settings": page}}
}

// revealCard opens the card in the window of the press. A press with no page of its own asks the Factory to show it on this Mac.
func (a *app) revealCard(ctx context.Context, workspace, card string) error {
	route, params := cmdid.FactoryCard, sdui.Params{"card": card}
	if factoryapi.IsDay(card) {
		route, params = cmdid.FactoryDay, sdui.Params{"day": card}
	}
	if goesTo(ctx, route, params) {
		return nil
	}
	if err := cardcall.Reveal(ctx, a.host, workspace, card); err != nil {
		logError("reveal card", err)
	}
	return nil
}

func (a *app) publishLanded(ctx context.Context, workspace string, args landGateArgs) {
	landed := agentsapi.Landed{Workspace: workspace, Session: args.Session, Worktree: args.Worktree, Into: args.Into, Commit: args.Commit}
	if s := a.session(args.Session); s != nil {
		landed.Card = s.snapshot().Card
	}
	if _, err := a.host.Publish(ctx, agentsapi.TopicLanded, landed); err != nil {
		logError("publish landed", err)
	}
}

func (a *app) factoryCard(cmd pluginsdk.CommandRun, s *session) bool {
	return byFactory(cmd) && s.snapshot().Card != nil
}

func (a *app) factoryUser(cmd pluginsdk.CommandRun, s *session) bool {
	return a.factoryCard(cmd, s) && cmd.Caller == ""
}

func cardOnScreen(screen contract.UIScreen) (card, session string) {
	for _, local := range screen.ViewLocals(factorySection) {
		if page, ok := strings.CutPrefix(local, pageLocal); ok {
			if card, session = factoryapi.CardOf(page); card != "" {
				return card, session
			}
		}
	}
	return "", ""
}

func docOnScreen(screen contract.UIScreen) (card, request string) {
	for _, local := range screen.ViewLocals(factorySection) {
		if card, _, request, ok := agentsapi.CutAskDocPage(strings.TrimPrefix(local, pageLocal)); ok {
			return card, request
		}
	}
	return "", ""
}

func (a *app) focusCardAside(ctx context.Context, workspace, session string) error {
	aside := a.besideOf(workspace, session)
	if aside == "" {
		return nil
	}
	if err := a.render(ctx, workspace); err != nil {
		return err
	}
	return a.host.FocusNode(ctx, workspace, factorySection, factoryChatSlot, aside+"/composer")
}

func (n *cardNeeds) asking(workspace, card string) needEntry {
	for _, h := range n.list(workspace) {
		if h.Entry.ID == card {
			return h.Entry
		}
	}
	return needEntry{}
}
