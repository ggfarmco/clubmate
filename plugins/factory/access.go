package main

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	councils "clubmate/plugins/factory/internal/council"
)

const namelessPerson = "a person without access"

//go:embed plugin.json
var manifestJSON []byte

// peopleReader is pluginsdk.People. A list that is not read yet is ErrPeopleUnread and never means that somebody has no access.
type peopleReader interface {
	Of(workspace string) ([]contract.Member, error)
	Read(ctx context.Context, workspace string) ([]contract.Member, error)
	Named(workspace, id string) (contract.Member, error)
}

// reader is the signed-in person, other than the owner, for whom a page is drawn or a form is kept. The owner has none.
type reader struct {
	by   contract.Subject
	base *app
	// board is the board of the page. With no board a right counts when it counts on some board.
	board string
}

func (r *reader) address() Address { return personAddress(r.by.Person) }

func (r *reader) has(right string) bool {
	switch {
	case right == "":
		return true
	case !strings.HasPrefix(right, "board."):
		return slices.Contains(r.by.Rights, right)
	case r.board == "":
		return r.by.Boards.Somewhere(right)
	}
	return r.by.MayOn(r.board, right)
}

func (r *reader) sees(board string) bool {
	return r.by.MayOn(liveBoard(board), contract.RightBoardWatch)
}

func actorOf(ctx context.Context) Address {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if !ok {
		by, _ = pluginsdk.OnBehalf(ctx)
	}
	if !guestPressed(by) {
		return userLocal
	}
	return personAddress(by.Person)
}

// ownContext is the context of work that no person asked for. The reason goes to the log of the core.
func ownContext(reason string) context.Context {
	var h *pluginsdk.Host
	return h.Own(reason)
}

// mayChange is the check at the write: by the board that the object is on at that moment. The core asked before, when the card could still be elsewhere.
func mayChange(ctx context.Context, board, right string) error {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if ok && guestOf(by) && !by.MayOn(liveBoard(board), right) {
		return pluginsdk.ErrBoardRight
	}
	return nil
}

// mayBuildAll guards what all boards share, such as an agent of the team.
func mayBuildAll(ctx context.Context) error {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if ok && guestOf(by) && !slices.Contains(by.Boards.All, contract.RightBoardBuild) {
		return pluginsdk.ErrBoardRight
	}
	return nil
}

// mayWake refuses a person with no team key. The action is a gerund, as in contract.TeamKeyRefusal.
func mayWake(ctx context.Context, action string) error {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if !ok {
		by, ok = pluginsdk.OnBehalf(ctx)
	}
	if !ok || by.MayStartAgents() || !guestOf(by) {
		return nil
	}
	return errors.New(contract.TeamKeyRefusal(action))
}

// byRole lets a call that a guest's right already covered in Factory reach another plugin, where only the owner or a Developer has the right.
// It goes at the one call that needs it: a call that wakes an agent keeps the person, so the core still asks for the team key.
func byRole(ctx context.Context, reason string) context.Context {
	if by, ok := pluginsdk.SubjectFrom(ctx); ok && guestOf(by) {
		return pluginsdk.AsPlugin(ctx, reason)
	}
	return ctx
}

// mayEnter refuses a move to a step where an agent would start.
func mayEnter(ctx context.Context, b Board, step string) error {
	if !startsAgent(b, step) {
		return nil
	}
	return mayWake(ctx, "Starting this step")
}

// mayMove asks the questions of a move by hand: may an agent start there, and are the gates on the way theirs.
func (a *app) mayMove(ctx context.Context, ws string, c Card, history []Entry, to string) error {
	if c.Epic != nil {
		return errEpicMove
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	if err := mayEnter(ctx, b, to); err != nil && !a.endsOwnStep(ctx, ws, b, c, to) {
		return err
	}
	return a.mayPass(ctx, ws, c, b, gatesPast(b, history, c.Step, to), to)
}

// endsOwnStep says that a person with the role of this step ends it along a route of the board. As with a yes at a gate, the work that the owner started goes on, so no team key is needed. A card that nobody started yet has the turn of the owner.
func (a *app) endsOwnStep(ctx context.Context, ws string, b Board, c Card, to string) bool {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if !ok || !guestPressed(by) || c.State != stateAsksYou || a.turnOf(ws, c) != personAddress(by.Person) {
		return false
	}
	_, ok = allowed(b, c.Step, to)
	return ok
}

// liveHuman gives the owner in place of a person who is known to have no access to this board. The stored address stays: the person may come back.
func (a *app) liveHuman(ws, board string, addr Address) Address {
	id, isPerson := strings.CutPrefix(string(addr), addrPerson+":")
	if !isPerson || a.folks == nil {
		return addr
	}
	m, err := a.folks.Named(ws, id)
	switch {
	case errors.Is(err, pluginsdk.ErrNoPerson):
		return userLocal
	case err != nil:
		return addr
	case !slices.Contains(m.Boards.On(liveBoard(board)), contract.RightBoardAct) || m.Gone:
		return userLocal
	}
	return addr
}

// gateHuman is who answers this gate now: a last gate that names a person with no Merge changes is the owner's.
func (a *app) gateHuman(ws string, b Board, r Request) Address {
	to := a.liveHuman(ws, b.ID, r.To)
	if c, ok := a.store.card(ws, r.Card); ok && c.Unstarted && isPerson(to) {
		return userLocal
	}
	s, ok := stepOf(b, r.Step)
	id, isPerson := strings.CutPrefix(string(to), addrPerson+":")
	if !ok || !isPerson || !r.merges(s) || a.folks == nil {
		return to
	}
	if m, err := a.folks.Named(ws, id); err == nil && !slices.Contains(m.Rights, contract.RightLand) {
		return userLocal
	}
	return to
}

func (a *app) decideFacts(ws string, b Board, r Request, by contract.Subject) decideFacts {
	s, _ := stepOf(b, r.Step)
	return decideFacts{
		Who: personAddress(by.Person), To: a.gateHuman(ws, b, r), Final: r.merges(s),
		Act: by.MayOn(liveBoard(b.ID), contract.RightBoardAct), Land: slices.Contains(by.Rights, contract.RightLand),
	}
}

func (d decideRight) err() error {
	switch d {
	case decideNoAct:
		return pluginsdk.ErrBoardRight
	case decideNoMerge:
		return errNeedsMerge
	case decideNotTheirs:
		return errNotYours
	}
	return nil
}

// mayAnswer asks mayDecide for the one who pressed. The plugin itself and the owner may answer every gate of a person.
func (a *app) mayAnswer(ctx context.Context, ws string, b Board, r Request) error {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if !ok || !guestOf(by) {
		return nil
	}
	return mayDecide(a.decideFacts(ws, b, r, by)).err()
}

// mayAnswerHere is the same question for the page that draws the buttons of the gate.
func (a *app) mayAnswerHere(ws string, b Board, r Request) error {
	if a.me == nil {
		return nil
	}
	return mayDecide(a.decideFacts(ws, b, r, a.me.by)).err()
}

// mayPass holds a person to the gates that a move by hand goes past: each is theirs to decide, or the move is refused.
func (a *app) mayPass(ctx context.Context, ws string, c Card, b Board, passed []string, to string) error {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if !ok || !guestOf(by) {
		return nil
	}
	if r, waits := a.store.waitingGate(ws, c); waits {
		if err := a.mayAnswer(ctx, ws, b, r); err != nil {
			return err
		}
	}
	if s, ok := stepOf(b, to); ok && (isFinal(s) || endStep(b, s)) {
		passed = append(slices.Clone(passed), finalSteps(b)...)
	}
	for _, id := range passed {
		s, _ := stepOf(b, id)
		if s.Gate == nil || s.Gate.Decider == "" && !isFinal(s) {
			continue
		}
		if err := a.mayAnswer(ctx, ws, b, Request{Kind: requestGate, Step: id, To: gateDecider(b, c, s)}); err != nil {
			return err
		}
	}
	return nil
}

func finalSteps(b Board) []string {
	var out []string
	for _, s := range b.Steps {
		if isFinal(s) {
			out = append(out, s.ID)
		}
	}
	return out
}

// seenBy gives the app of a person: it holds only the boards that they see, so nothing else can get into a page or a reply.
// For the owner it is the app itself. A person whose rights are not known sees no board.
func (a *app) seenBy(ctx context.Context, ws, person string) *app {
	by, ok := pluginsdk.SubjectFrom(ctx)
	switch {
	case a.me != nil:
		return a
	case ok && guestOf(by) && (person == "" || by.Person == person):
	case person == "" || person == contract.PersonOwner:
		return a
	default:
		by = contract.Subject{Person: person, Kind: contract.KindApp}
		if a.folks != nil {
			if m, err := a.folks.Named(ws, person); err == nil && !m.Gone {
				by.Rights, by.Boards = m.Rights, m.Boards
			}
		}
	}
	return a.readerApp(ws, by)
}

func (a *app) readerApp(ws string, by contract.Subject) *app {
	me := &reader{by: by, base: a}
	st := &appState{
		h: a.h, pub: a.pub, titles: a.titles, exec: a.exec, local: a.local, tl: a.tl, now: a.now, loaded: a.loaded, runOf: a.runOf,
		folders: a.folders, docDirs: a.docDirs, host: a.host, pl: a.pl,
		prs: a.prs, reviews: a.reviews, dossiers: a.dossiers, notes: a.notes, spends: a.spends, refs: a.refs,
		names: a.names, days: a.days, seats: a.seats, dayTalk: a.dayTalk, workspaces: a.workspaces, riskWait: a.riskWait,
		reviewTree: a.reviewTree, ui: a.ui, uiHost: a.uiHost, editors: a.editors, folks: a.folks,
	}
	st.store = a.store.seenBy(ws, me)
	if !me.has(contract.RightWorkSee) {
		st.exec, st.reviewTree, st.names = noWork{a.exec}, nil, nil
	}
	return &app{appState: st, me: me, visit: a.visit}
}

// noWork hides the code and the sessions of a card from a person who may not read them.
type noWork struct{ Executor }

func (w noWork) Talk(run string) (TalkNow, bool) {
	now, ok := w.Executor.Talk(run)
	now.Session = ""
	return now, ok
}
func (noWork) CardSession(string) (CardSession, bool)                 { return CardSession{}, false }
func (noWork) LiveLine(string) string                                 { return "" }
func (noWork) Diff(context.Context, string, string) (DiffStat, error) { return DiffStat{}, errNoWork }
func (noWork) ReadDiff(context.Context, string, string) (DiffStat, error) {
	return DiffStat{}, errNoWork
}
func (noWork) OpenSession(context.Context, string, bool) (any, error) { return nil, errNoWork }
func (noWork) OpenTimes(context.Context, string, string, bool) (any, error) {
	return nil, errNoWork
}

// seenBy copies the part of a workspace that a person sees. The copy keeps nothing: a write goes through a command of the real store.
func (s *store) seenBy(ws string, me *reader) *store {
	out := newStore(noStorage{}, s.now)
	out.readOnly = true
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return out
	}
	seen := emptyState()
	seen.seq, seen.agents = st.seq, maps.Clone(st.agents)
	for id, b := range st.boards {
		if me.sees(id) {
			seen.boards[id] = b
		}
	}
	for id, c := range st.cards {
		if me.sees(c.Board) {
			seen.cards[id] = c
		}
	}
	for id, c := range seen.cards {
		c = seen.outside(c)
		if !me.has(contract.RightWorkSee) {
			c = c.withoutPlaces()
		}
		seen.cards[id] = c
	}
	ofCard := func(card string) bool { _, ok := seen.cards[card]; return ok }
	keepSeen(seen.logs, st.logs, ofCard)
	keepSeen(seen.claims, st.claims, ofCard)
	keepSeen(seen.past, st.past, ofCard)
	keepSeen(seen.sent, st.sent, ofCard)
	keepSeen(seen.stood, st.stood, ofCard)
	if me.has(contract.RightWorkSee) {
		keepSeen(seen.spends, st.spends, ofCard)
	}
	for _, r := range st.requests {
		if ofCard(r.Card) {
			seen.keepRequest(r)
		}
	}
	for id, w := range st.wakes {
		if ofCard(w.Card) {
			seen.wakes[id] = w
		}
	}
	for id, r := range st.retros {
		if ofCard(r.Card) {
			seen.retros[id] = r
		}
	}
	out.state[ws] = seen
	return out
}

func keepSeen[T any](to, from map[string]T, sees func(string) bool) {
	for k, v := range from {
		if sees(k) {
			to[k] = v
		}
	}
}

// outside takes the cards of hidden boards out of the words about what a card waits for and which epic it is in.
func (st *workspaceState) outside(c Card) Card {
	hidden := func(card string) bool { _, ok := st.cards[card]; return !ok }
	if slices.ContainsFunc(c.WaitsFor, func(ag busyAgent) bool {
		return slices.ContainsFunc(ag.Cards, func(b busyCard) bool { return hidden(b.Card) })
	}) {
		c = c.clone()
		list := councils.CloneBusy(c.WaitsFor)
		c.Waits, c.WaitsFor = busyOutside(list), nil
	}
	if slices.ContainsFunc(c.After, func(w CardWait) bool { return hidden(w.Card) }) {
		c = c.clone()
		c.After = slices.DeleteFunc(c.After, func(w CardWait) bool { return hidden(w.Card) })
	}
	if c.InEpic != nil && hidden(c.InEpic.ID) {
		c.InEpic = nil
	}
	return c
}

// seesWork says that the page may show code and sessions: changes, names of files, links to sessions, time and spend.
func (a *app) seesWork() bool { return a.me == nil || a.me.has(contract.RightWorkSee) }

// forAsker leaves out of a reply what the asker may not see of the work.
func forAsker(ctx context.Context, reply any) (any, error) {
	if readsWork(ctx) {
		return reply, nil
	}
	return withoutWork(reply)
}

// here ties the page to its board, so a right is weighed on that board alone.
func (a *app) here(board string) *app {
	if a.me == nil {
		return a
	}
	me := *a.me
	me.board = liveBoard(board)
	return &app{appState: a.appState, visit: a.visit, me: &me, turn: a.turn}
}

// asStored is the card with nothing taken out: a stamp of a form is compared with the stored card.
func (a *app) asStored(ws string, c Card) Card {
	if a.me == nil {
		return c
	}
	stored, _ := a.me.base.store.card(ws, c.ID)
	return stored
}

// origin is the app that the commands and the routes start from.
func (a *app) origin() *app {
	if a.me == nil {
		return a
	}
	return a.me.base
}

// seesDay says that the day of the whole workspace may be shown: it names the cards of all boards.
func (a *app) seesDay(ws string) bool {
	return a.me == nil || a.seesWork() && len(a.store.boards(ws)) == len(a.me.base.store.boards(ws))
}

// makesBoards says that the reader may change what all boards share, or make a board.
func (a *app) makesBoards() bool {
	return a.me == nil || slices.Contains(a.me.by.Boards.All, contract.RightBoardBuild)
}

func (a *app) mayPress(right string) error {
	if a.me == nil || a.me.has(right) {
		return nil
	}
	return pluginsdk.ErrBoardRight
}

// mayKey weighs a key by what it does. The core knows only that the page may be read.
func (a *app) mayKey(kind string, ev pluginsdk.UIEvent) error {
	if a.me == nil || ev.Action != actionKey {
		return nil
	}
	combo, err := stringValue(ev.Value)
	if err != nil {
		return err
	}
	return a.mayPress(rightOfKey(kind, combo))
}

type entryRights struct {
	Right string          `json:"right"`
	Needs []string        `json:"needs"`
	From  []string        `json:"from"`
	On    json.RawMessage `json:"on"`
}

func (e entryRights) wakes() bool { return slices.Contains(e.Needs, contract.NeedsTeamKey) }

type manifestRights struct {
	commands map[string]entryRights
	actions  map[string]map[string]entryRights
}

// rightsOf reads the rights from plugin.json, so a page and the core cannot tell different things about one button.
var rightsOf = sync.OnceValue(func() manifestRights {
	var m struct {
		Contributes struct {
			Commands []struct {
				ID string `json:"id"`
				entryRights
			} `json:"commands"`
			Screens []struct {
				ID      string                 `json:"id"`
				Actions map[string]entryRights `json:"actions"`
			} `json:"screens"`
		} `json:"contributes"`
	}
	if err := json.Unmarshal(manifestJSON, &m); err != nil {
		fmt.Fprintf(os.Stderr, "factory: read the rights of plugin.json: %v\n", err)
	}
	out := manifestRights{commands: map[string]entryRights{}, actions: map[string]map[string]entryRights{}}
	for _, c := range m.Contributes.Commands {
		out.commands[c.ID] = c.entryRights
	}
	for _, s := range m.Contributes.Screens {
		out.actions[s.ID] = s.Actions
	}
	return out
})

var wakeWords = map[string]string{
	cmdid.FactoryDiscuss: "Discussing this card", cmdid.FactoryBoardTalk: wakesAgent, cmdid.FactoryDayRun: wakesAgent,
	cmdid.FactoryTidyRun: wakesAgent, cmdid.FactoryRetro: wakesAgent, cmdid.FactoryRevert: wakesAgent,
}

// mayCommand holds a command that a page runs for a person to plugin.json. The core checked only the press, and a key is one press for many commands.
func mayCommand(ctx context.Context, cmd pluginsdk.CommandRun) error {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if !ok || !guestOf(by) {
		return nil
	}
	e, ok := rightsOf().commands[cmd.ID]
	right := e.Right
	switch {
	case !ok:
		return pluginsdk.ErrBoardRight
	case cmd.ID == cmdid.FactoryThreadAsk:
		return mayWake(ctx, asksAgent)
	case cmd.ID == cmdid.FactoryReviewOpen:
		return errOwnerOpensHere
	case cmd.ID == cmdid.FactoryBroken:
		right = contract.RightBoardAct
	case cmd.ID == cmdid.FactoryCardSet && onlyEnds(cmd.Args):
		right = contract.RightBoardAct
	case slices.Contains(e.From, cmd.Via):
		// The core let only the named plugins call this one, and the command asks what the person may do.
		return nil
	}
	if strings.HasPrefix(right, "board.") && !by.Boards.Somewhere(right) || !strings.HasPrefix(right, "board.") && !slices.Contains(by.Rights, right) {
		return pluginsdk.ErrBoardRight
	}
	if e.wakes() {
		return mayWake(ctx, cmp.Or(wakeWords[cmd.ID], wakesAgent))
	}
	return nil
}

// onlyEnds says that a card-set only closes the card or brings it back: a person who acts on the board may do that, and may not edit.
func onlyEnds(raw json.RawMessage) bool {
	var args cardSetArgs
	if json.Unmarshal(raw, &args) != nil || args.WontDo == nil {
		return false
	}
	return args.Title == nil && args.Text == nil && args.Priority == nil && args.Base == nil
}

// forReader takes out of a page what a person may not press. A button that needs only the team key stays and tells the reason.
func (a *app) forReader(route, id string, n sdui.Node) sdui.Node {
	if a.me == nil {
		return n
	}
	kind, _ := pageOf(id)
	out, ok := a.pruneFor(rightsOf().actions[route], kind, n)
	if !ok {
		return sdui.VStack()
	}
	return out
}

func (a *app) mayUse(actions map[string]entryRights, action string) bool {
	if action == "" || action == sdui.OnSelect || action == actionKey {
		return true
	}
	e, declared := actions[action]
	if e.Right == contract.RightBoardWatch {
		e.Right = cmp.Or(openedRight[action], e.Right)
	}
	return declared && a.me.has(e.Right)
}

func (a *app) pruneFor(actions map[string]entryRights, kind string, n sdui.Node) (sdui.Node, bool) {
	n.Props = maps.Clone(n.Props)
	n.On = maps.Clone(n.On)
	action, _ := n.Props["action"].(string)
	barred := !a.mayUse(actions, action)
	maps.DeleteFunc(n.On, func(_ string, act sdui.Action) bool {
		if act.Do == sdui.DoEvent && !a.mayUse(actions, act.Action) {
			barred = true
			return true
		}
		return false
	})
	if n.Right != "" && !a.me.has(n.Right) {
		return n, false
	}
	if n.Fallback != nil {
		if fb, ok := a.pruneFor(actions, kind, *n.Fallback); ok {
			n.Fallback = &fb
		} else {
			n.Fallback = nil
		}
	}
	had := len(n.Children)
	kept := make([]sdui.Node, 0, had)
	for _, c := range n.Children {
		if k, ok := a.pruneFor(actions, kind, c); ok {
			kept = append(kept, k)
		}
	}
	n.Children = kept
	if barred {
		if n.Type == "button" || n.Type == "form" || n.Type == "decision" {
			return n, false
		}
		delete(n.Props, "action")
	}
	switch n.Type {
	case "list":
		n.Props["items"] = a.menusFor(actions, n.Props["items"])
	case "keys":
		a.keysFor(kind, n.Props)
	case "stack", "scroll", "card", "form":
		// A line over a form that left is no content.
		onlyLines := len(kept) < had && !slices.ContainsFunc(kept, func(c sdui.Node) bool { return c.Type != "divider" })
		return n, !onlyLines
	}
	return n, true
}

func (a *app) menusFor(actions map[string]entryRights, raw any) any {
	items, ok := raw.([]sdui.Item)
	if !ok {
		return raw
	}
	items = slices.Clone(items)
	for i := range items {
		items[i].Menu = slices.DeleteFunc(slices.Clone(items[i].Menu), func(m sdui.MenuEntry) bool { return m.Action != "" && !a.mayUse(actions, m.Action) })
	}
	return items
}

func (a *app) keysFor(kind string, props map[string]any) {
	barred := func(k string) bool { return !a.me.has(rightOfKey(kind, k)) }
	keys, _ := props["keys"].([]string)
	props["keys"] = slices.DeleteFunc(slices.Clone(keys), barred)
	entries, _ := props["entries"].([]sdui.KeyEntry)
	kept := make([]pageAction, 0, len(entries))
	for _, e := range entries {
		if combos := slices.DeleteFunc(slices.Clone(e.Keys), barred); len(combos) > 0 {
			kept = append(kept, press(e.Label, combos...))
		}
	}
	props["entries"], props["hints"] = keyEntries(kept), actionHints(kept)
}

// membersChanged draws the pages again: who decides and who is named in them may be another person now.
func (a *app) membersChanged(_ context.Context, ws string) {
	if a.store != nil && a.store.loaded(ws) {
		a.touch(ws, "", "")
		a.poke(ws)
	}
}

// recheck asks the core to look again at the open pages: a card went to another board, so somebody may no longer see it.
func (a *app) recheck(ctx context.Context, ws string) {
	if a.host == nil {
		return
	}
	ctx = pluginsdk.AsPlugin(ctx, "a card moved to another board")
	if err := a.host.Call(ctx, contract.MethodAccessRecheck, contract.RecheckParams{Workspace: ws}, nil); err != nil {
		fmt.Fprintf(os.Stderr, "factory: ask to look again at the open pages of %s: %v\n", ws, err)
	}
}

// turn is whose answer a card waits for, when that is not simply the one who reads the page.
type turn struct {
	name string
	mine bool
}

// turnOf gives the person that a card waits for now. A question of an agent, a stop and the start of a card that a person brought are the owner's.
func (a *app) turnOf(ws string, c Card) Address {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return userLocal
	}
	if r, ok := a.store.waitingGate(ws, c); ok && c.State == stateWaitsForApproval {
		return a.turnAddress(a.gateHuman(ws, b, r))
	}
	if _, asked := a.cardQuestion(ws, c.ID); c.State == stateAsksYou && !asked && !c.Unstarted {
		s, _ := stepOf(b, c.Step)
		r, _ := roleOf(b, s.Role)
		return a.turnAddress(a.liveHuman(ws, b.ID, r.Filler))
	}
	return userLocal
}

func (a *app) turnAddress(addr Address) Address {
	if !isHuman(addr) {
		return userLocal
	}
	return addr
}

// at gives the app that speaks about this card: "you" is the person whose answer it waits for, and everybody else reads the name.
func (a *app) at(ws string, c Card) *app {
	return a.asFor(ws, a.turnOf(ws, c))
}

// asFor is at for a rule or a request that names who answers it.
func (a *app) asFor(ws string, who Address) *app {
	switch {
	case a.me == nil && a.turn == nil && who == userLocal:
		return a
	case a.me == nil && who == userLocal:
		return &app{appState: a.appState, visit: a.visit}
	}
	t := &turn{mine: who == a.myAddress(), name: a.humanName(ws, who)}
	return &app{appState: a.appState, visit: a.visit, me: a.me, turn: t}
}

// forGate is asFor for the rule of a gate: the page of the workflow names who it asks.
func (a *app) forGate(ws string, b Board, s Step) *app {
	return a.asFor(ws, a.turnAddress(a.gateHuman(ws, b, Request{Kind: requestGate, Step: s.ID, To: gateDecider(b, Card{}, s)})))
}

// whoDid names who did something, at the start of a sentence.
func (a *app) whoDid(ws string, by Address) string {
	if who := a.whoName(ws, by); who != plainYou && who != theOwner {
		return who
	}
	return upperFirst(a.whoName(ws, by))
}

// readBy gives the app that speaks to this person.
func (a *app) readBy(ws, person string) *app {
	by := contract.Subject{Person: person, Kind: contract.KindApp}
	if a.folks != nil {
		if m, err := a.folks.Named(ws, person); err == nil {
			by.Rights, by.Boards = m.Rights, m.Boards
		}
	}
	return &app{appState: a.appState, visit: a.visit, me: &reader{by: by, base: a}}
}

func (a *app) myAddress() Address {
	if a.me != nil {
		return a.me.address()
	}
	return userLocal
}

func (a *app) humanName(ws string, addr Address) string {
	id, isPerson := strings.CutPrefix(string(addr), addrPerson+":")
	if !isPerson {
		return theOwner
	}
	return cmp.Or(a.memberName(ws, id), namelessPerson)
}

// peopleFor reads the people of the workspace when a write names some of them.
func (a *app) peopleFor(ctx context.Context, ws string, named []Address) ([]contract.Member, error) {
	if len(named) == 0 {
		return nil, nil
	}
	if a.folks == nil {
		return nil, pluginsdk.ErrPeopleUnread
	}
	return a.folks.Read(ctx, ws)
}

func (a *app) memberName(ws, id string) string {
	if a.folks == nil {
		return ""
	}
	m, _ := a.folks.Named(ws, id)
	return m.Name
}

// waitsForMe says that the answer of this reader is due. Only that is amber and only that is in Needs you.
func (a *app) waitsForMe(ws string, c Card) bool {
	return a.turnOf(ws, c) == a.myAddress()
}

// readsWork says that the caller may read code and sessions. An agent and the owner do.
func readsWork(ctx context.Context) bool {
	by, ok := pluginsdk.SubjectFrom(ctx)
	return !ok || !guestOf(by) || slices.Contains(by.Rights, contract.RightWorkSee)
}

// refusalFor takes out of a refusal what the caller may not see: the cards of hidden boards, and branches without the right to read the work.
func refusalFor(ctx context.Context, err error) error {
	err = hideRing(err, func(c Card) bool { return mayChange(ctx, c.Board, contract.RightBoardWatch) == nil })
	if !readsWork(ctx) {
		return withoutBranches(err)
	}
	return err
}

// factFor is a generated line about a wait as the caller may read it.
func factFor(ctx context.Context, text string) string {
	if readsWork(ctx) {
		return text
	}
	return withoutPlaces(text)
}
