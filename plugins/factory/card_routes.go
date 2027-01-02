package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/factoryapi"
)

var cardRoutes = []string{screenCard, screenGate, screenDoc, screenNeeds}

var errGateChanged = errors.New("This decision has changed. Read it again before answering.")

// Only the client keeps these selections. Each read and press starts from
// its own params. Text fields travel on submit, never in the address.
type cardVisit struct {
	Forms     map[string]pageForm `json:"forms,omitempty"`
	Folds     map[string]bool     `json:"folds,omitempty"`
	Cursors   map[string]string   `json:"cursors,omitempty"`
	Answered  []string            `json:"answered,omitempty"`
	Decides   string              `json:"decides,omitempty"`
	nav       *sdui.Nav
	state     map[string]sdui.StateDef
	seen, end string
	rev       int
}

func (v *cardVisit) ready() *cardVisit {
	if v.Forms == nil {
		v.Forms = map[string]pageForm{}
	}
	if v.Cursors == nil {
		v.Cursors = map[string]string{}
	}
	if v.Folds == nil {
		v.Folds = map[string]bool{}
	}
	return v
}

func (v *cardVisit) openStepDoc(card, path string) {
	if isPaper(path) {
		v.nav = navTo(place{screenDoc, sdui.Params{paramCard: card, "doc": path}})
		return
	}
	v.nav = navTo(place{"docs.doc", sdui.Params{"path": path}})
}

func (v *cardVisit) open(a *app, ws, target string, replace bool) error {
	at, ok := a.routeOf(ws, target)
	if !ok {
		return errNoPage
	}
	if replace {
		v.nav = navInstead(at)
	} else {
		v.nav = navTo(at)
	}
	return nil
}

func (v *cardVisit) encoded() string {
	b, _ := json.Marshal(v)
	if string(b) == "{}" {
		return ""
	}
	return string(b)
}

func (a *app) addCardRoutes(h *pluginsdk.Host) {
	h.Route(screenChanges, a.changesScreen)
	for _, r := range []string{screenCard, screenGate} {
		h.On(r, actionChanges, a.changesPress)
		h.On(r, actionReviewFile, a.changesPress)
	}
	h.On(screenDoc, "comment", a.cardPress)
	h.On(screenDoc, "note", a.cardPress)
	for _, route := range cardRoutes {
		h.Route(route, a.cardScreen)
		for _, act := range cardEvents {
			h.On(route, act, a.cardPress)
		}
	}
}

type cardScene struct {
	*app
	ws, id, title string
	paper         string
	gate          bool // the address of a gate
}

func (a *app) cardScene(ctx context.Context, ws, route string, p sdui.Params, person string) (cardScene, error) {
	if err := a.ensureScreens(ctx, ws); err != nil {
		return cardScene{}, err
	}
	a = a.seenBy(ctx, ws, person)
	v := &cardVisit{}
	if raw := p[paramForm]; raw != "" && json.Unmarshal([]byte(raw), v) != nil {
		return cardScene{}, errNoPage
	}
	v.ready()
	s := cardScene{app: &app{appState: a.appState, visit: v, me: a.me}, ws: ws, id: pageNeeds, title: nameNeeds}
	if route == screenNeeds {
		if p[atParam] == columnBlocked {
			s.id, s.title = pageStuck, wordStuck
		}
		return s, nil
	}
	card := p[paramCard]
	if card == "" || strings.ContainsAny(card, "?:/") {
		return cardScene{}, pluginsdk.ErrGone
	}
	c, ok := s.store.card(ws, card)
	if !ok {
		return cardScene{}, pluginsdk.ErrGone
	}
	s.app = s.here(c.Board).at(ws, c)
	s.title = cardTitle(c)
	switch route {
	case screenCard:
		kind := p[paramView]
		if kind == "" {
			kind = kindCard
		}
		if !slices.Contains(cardKinds, kind) {
			return cardScene{}, errNoPage
		}
		s.id = kind + ":" + card
		q, err := url.ParseQuery(p["query"])
		if err != nil {
			return cardScene{}, errNoPage
		}
		if len(q) > 0 {
			s.id += "?" + q.Encode()
		}
		s.id = factoryapi.WithSession(s.id, p["session"])
	case screenGate:
		// An old link names a request. The card shows what is open now, and a press carries the stamp of that.
		s.id, s.gate = cardPage(card), true
	case screenDoc:
		if isPaper(p["doc"]) {
			if s.me == nil {
				return cardScene{}, pluginsdk.ErrGone
			}
			s.id, s.paper = p["doc"], p["doc"]
			return s, nil
		}
		run, req, ok := strings.Cut(p["doc"], ":")
		if !ok || run == "" || req == "" {
			return cardScene{}, pluginsdk.ErrGone
		}
		s.id = agentsapi.AskDocPage(card, run, req)
		if x, y, z, ok := agentsapi.CutAskDocPage(s.id); !ok || x != card || y != run || z != req {
			return cardScene{}, pluginsdk.ErrGone
		}
	default:
		return cardScene{}, errNoPage
	}
	s.stamp(c)
	return s, nil
}

// stamp keeps what this page shows of the open gate. A press that carries another stamp is refused, so an old page never answers a new round.
func (s cardScene) stamp(c Card) {
	r, ok := s.acceptOf(s.ws, c)
	b, found := s.store.board(s.ws, c.Board)
	if !ok || !found {
		return
	}
	v, end := s.visit, s.endOf(s.ws, b, c)
	v.end, v.rev = end.mark(), r.noteRev()
	v.seen = gateStamp(b, s.asStored(s.ws, c), r, v.end)
}

func gateStamp(b Board, c Card, r Request, end string) string {
	return revisionOf(b.Version, b.Moves, b.Steps, c, r.cutNow(c, b), end)
}

func revisionOf(values ...any) string {
	data, _ := json.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (a *app) cardScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	s, err := a.cardScene(ctx, r.WorkspaceID, r.Route, r.Params, r.Person)
	if err != nil {
		return sdui.Screen{}, err
	}
	if s.paper != "" {
		return s.paperScreen(ctx, r.Params[paramCard])
	}
	kind, ref := pageOf(s.id)
	s.prepare(ctx, s.ws, s.id)
	s.lookAtPage(s.ws, s.id)
	draw := func(mac bool) sdui.Node {
		page := func() sdui.Node {
			switch kind {
			case kindCard:
				return s.cardPageView(ctx, ref, mac)
			case kindTimeline:
				return s.timelineView(s.ws, s.id, ref, mac)
			case kindSteps:
				return s.stepsView(s.ws, s.id, ref, mac)
			case kindText:
				return s.cardTextView(s.ws, s.id, ref, mac)
			case kindDetails:
				return s.detailsView(s.ws, s.id, ref, mac)
			case kindDoc:
				return s.docView(s.ws, s.id, mac)
			case pageNeeds:
				return s.needsView(ctx, s.ws, s.id, mac)
			}
			return sdui.Empty(textGone)
		}
		return cardNodesFor(s.forReader(r.Route, s.id, page()), !mac, s.visit.seen)
	}
	out := sdui.Screen{Meta: sdui.ScreenMeta{Title: s.title}}
	if kind == kindDoc {
		out.Tree = draw(true)
	} else {
		out.Tree = sdui.VStack(forInput(draw(true), "pointer"), forInput(sdui.VStack(draw(false)), "touch"))
		if beside, ok := s.sessionBeside(ref); ok && kind == kindCard {
			out.Tree.Children = append(out.Tree.Children, forInput(beside, "pointer"))
		}
	}
	out.State = s.visit.state
	return out, nil
}

// sessionBeside names the session that the Mac shows in the column beside the card. The card itself draws nothing for it.
func (s cardScene) sessionBeside(ref string) (sdui.Node, bool) {
	if !s.seesWork() {
		return sdui.Node{}, false
	}
	id, past := factoryapi.CardOf(kindCard + ":" + ref)
	c, ok := s.store.card(s.ws, id)
	if !ok {
		return sdui.Node{}, false
	}
	b, _ := s.store.board(s.ws, c.Board)
	session := s.besideSession(s.ws, b, c, past)
	if session == "" {
		return sdui.Node{}, false
	}
	return sdui.Embed(s.id+"/beside", screenBeside, sdui.Params{"owner": factoryHome, "ref": c.ID, "session": session}, sdui.Empty("")), true
}

// besideSession is the session that the user opened from the route, else the open discussion, else the session that works on the card.
func (a *app) besideSession(ws string, b Board, c Card, past string) string {
	if a.opens(ws, b, c, past) {
		return past
	}
	if r, ok := a.openTalkOf(ws, c); ok {
		if now, _ := a.exec.Talk(r.Discuss.Run); now.Session != "" {
			return now.Session
		}
	}
	now, _ := a.exec.CardSession(c.ID)
	return now.Session
}

func (a *app) cardStateDefault(name, kind string, value any) {
	if a.visit == nil {
		return
	}
	if a.visit.state == nil {
		a.visit.state = map[string]sdui.StateDef{}
	}
	a.visit.state[name] = sdui.StateDef{Type: kind, Default: value}
}

const touchPrefix = "touch/"

var errFormChanged = errors.New("The card has changed. Reopen the form before saving.")

// gateWords are the title and the refusal of a press on a gate. The label of the button wins over the title.
var gateWords = map[string][2]string{
	actionApprove:   {"Approve", "approve this gate"},
	actionSendBack:  {"Send back", "send this card back"},
	actionAsk:       {"Ask", "ask about this gate"},
	actionCloseEpic: {labelCloseEpic, "close this epic"},
}

func withSeen(n sdui.Node, action, seen string) sdui.Node {
	event := titledEvent(action, gateWords[action][0], gateWords[action][1])
	if label, _ := n.Props["label"].(string); label != "" {
		event.Title = label
	}
	event.Value = map[string]any{"seen": seen}
	event.Offline = sdui.OfflineRefuse
	on := sdui.OnTap
	if n.Type == "form" {
		on = sdui.OnSubmit
	}
	n.On = map[string]sdui.Action{on: event}
	return n
}

const seenPrefix = "seen/"

// The action name is stable. A stale key press carries the same revision as
// the button, even on clients that only send the id of the pressed node.
func cardNodesFor(n sdui.Node, touch bool, seen string) sdui.Node {
	n.Props = maps.Clone(n.Props)
	n.Children = slices.Clone(n.Children)
	if n.Fallback != nil {
		fb := cardNodesFor(*n.Fallback, touch, seen)
		n.Fallback = &fb
	}
	action, _ := n.Props["action"].(string)

	if seen != "" {
		switch {
		case answersGate(action):
			if touch {
				n.ID = seenPrefix + seen + "/" + n.ID
				break
			}
			n = withSeen(n, action, seen)
		case action == actionKey:
			n.ID = seenPrefix + seen + "/" + n.ID
		}
	}
	if touch {
		if n.ShowIf != "" {
			n.ShowIf = sdui.Expr(strings.ReplaceAll(string(n.ShowIf), "field('", "field('"+touchPrefix))
		}
		if other, ok := n.Props["other"].(sdui.ChoiceOther); ok {
			other.ID = touchPrefix + other.ID
			n.Props["other"] = other
		}
		if ids, ok := n.Props["needsAny"].([]string); ok {
			ids = slices.Clone(ids)
			for i := range ids {
				ids[i] = touchPrefix + ids[i]
			}
			n.Props["needsAny"] = ids
		}
	}
	if touch && n.ID != "" {
		n.ID = touchPrefix + n.ID
		if n.Type == "decision" {
			for _, key := range []string{"open", "cancel", "later"} {
				if link, ok := n.Props[key].(sdui.DecisionLink); ok {
					link.ID = n.ID
					n.Props[key] = link
				}
			}
			if left, ok := n.Props["left"].(sdui.DecisionLeft); ok {
				left.ID = n.ID
				n.Props["left"] = left
			}
		}
	}
	if action == actionPost {
		event := titledEvent(actionPost, "Post to thread", "post to the thread")
		event.Offline = sdui.OfflineQueue
		on := sdui.OnSubmit
		if n.Type == "button" {
			on = sdui.OnTap
		}
		n.On = map[string]sdui.Action{on: event}
	}
	for i, c := range n.Children {
		n.Children[i] = cardNodesFor(c, touch, seen)
	}
	return n
}

func (a *app) cardPress(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	s, err := a.cardScene(ctx, ev.WorkspaceID, ev.Route, ev.Params, "")
	if err != nil {
		return sdui.Result{}, err
	}
	kind, ref := pageOf(s.id)
	touch := cleanTouch(&ev)
	node := ev.NodeID
	if tail, ok := strings.CutPrefix(node, seenPrefix); ok {
		seen, id, ok := strings.Cut(tail, "/")
		if !ok || seen != s.visit.seen || ev.Seen != "" && ev.Seen != seen {
			return sdui.Result{}, s.gateMoved(s.ws, node)
		}
		ev.Seen, node = seen, id
	}
	ev.NodeID = node
	if err := s.mayKey(kind, ev); err != nil {
		return sdui.Result{}, err
	}
	if ev.Action == actionBack {
		return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
	}
	before := s.visit.encoded()
	ctx = context.WithValue(ctx, originKey{}, s.id)
	waits := ""
	if kind == kindCard && touch {
		waits = s.waitingKey(ref)
	}
	var out any
	switch ev.Action {
	case actionOpen, actionOpenCard, actionOpenDoc, actionStepOpen, actionStepTimes, actionOpenSession, actionRevealSession:
		out, err = s.act(ctx, ev, s.id, !touch)
	default:
		out, err = s.press(ctx, ev, kind, ref, !touch)
	}
	if err != nil {
		return sdui.Result{}, err
	}
	if out == nil && waits != "" && s.settled(ev.Action, ref, waits) {
		out = agentsapi.Answered(waits, "")
	}
	return s.visit.reply(ctx, s.app, ev, before, out)
}

// reply turns what a press gave into the answer: the place to open, and the address with the changed selections of the client.
func (v *cardVisit) reply(ctx context.Context, a *app, ev pluginsdk.UIEvent, before string, out any) (sdui.Result, error) {
	err := v.follow(a, ev.WorkspaceID, out)
	if after := v.encoded(); after != before && v.nav == nil {
		p := maps.Clone(ev.Params)
		if p == nil {
			p = sdui.Params{}
		}
		p[paramForm] = after
		v.nav = navInstead(place{ev.Route, p}.trim())
	}
	if err != nil {
		return sdui.Result{Nav: v.nav}, err
	}
	out, err = forAsker(ctx, out)
	return sdui.Result{Value: out, Nav: v.nav}, err
}

// waitingKey is the key of what the card waits for, as its row in the Inbox has it.
func (s cardScene) waitingKey(ref string) string {
	id, _ := pageQuery(ref)
	c, ok := s.store.card(s.ws, id)
	if !ok {
		return ""
	}
	b, _ := s.store.board(s.ws, c.Board)
	n, ok := s.needFor(s.ws, b, c)
	if !ok {
		return ""
	}
	return agentsapi.NeedKey(factoryHome, agentsapi.NeedEntry{ID: n.ID, Kind: n.Kind, FactoryRequest: n.Waits})
}

// settled reports whether a press ended what the card waited for. The store learns of an answer to a session later than this.
func (s cardScene) settled(action, ref, waited string) bool {
	switch action {
	case actionAnswer, actionAnswerPick, actionClose, actionKeep:
		return true
	case actionMove, actionWontDo, actionStopClose, actionPRBack, actionPRClose:
		return s.waitingKey(ref) != waited
	}
	return false
}

func (s cardScene) press(ctx context.Context, ev pluginsdk.UIEvent, kind, ref string, mac bool) (any, error) {
	switch kind {
	case kindCard:
		return s.cardAct(ctx, ev, cardNodes(ref), ref, mac)
	case kindTimeline:
		return s.timelineAct(ctx, ev, s.id, ref, mac)
	case kindSteps:
		return s.stepsAct(ctx, ev, s.id, ref, mac)
	case kindText:
		return s.cardTextAct(ctx, ev, s.id, ref, mac)
	case kindDetails:
		return s.detailsAct(ctx, ev, s.id, ref, mac)
	case kindDoc:
		return s.docAct(ctx, ev, s.id, mac)
	case pageNeeds:
		return s.needsAct(ctx, ev, s.id, mac)
	}
	return nil, pluginsdk.ErrGone
}

var cardEvents = []string{
	actByHand,
	actToAnalyst,
	actionAgents,
	actionAllTalk,
	actionAnswer,
	actionAnswerPick,
	actionApprove,
	actionAsk,
	actionAskAgain,
	actionPersonBack,
	actionAskInDoc,
	actionAskOpen,
	actionAskOther,
	actionAskRun,
	actionAttachOpen,
	actionAttachPick,
	actionAttachSearch,
	actionBack,
	actionBackOpen,
	actionBranchesOpen,
	actionBringBack,
	actionCardSession,
	actionChooseBranch,
	actionClose, actionCloseEpic,
	actionCloseForm,
	actionDecide,
	actionDiscuss,
	actionDiscussOpen,
	actionDocAgain,
	actionDocHere,
	actionDocOpen,
	actionDocReopen,
	actionDocSendNow,
	actionDocUndo,
	actionDetailsOpen,
	actionDocWhy,
	actionEachBoard,
	actionEditOpen,
	actionEntry,
	actionGateApply,
	actionGiveBack,
	actionKeep,
	actionKey,
	actionMergeOpen,
	actionMoreRows,
	actionMove,
	actionMoveOpen,
	actionNoteOnly,
	actionOpen,
	actionOpenCard,
	actionOpenDoc,
	actionOpenFile,
	actionOpenNeed,
	actionOpenSession,
	actionPRBack,
	actionPRCheck,
	actionPRClose,
	actionPRMerge,
	actionPRRetry,
	actionPartOpen,
	actionPickNeed,
	actionPlaceDetach,
	actionPlaceOpen,
	actionPost,
	actionPriority,
	actionPriorityOpen,
	actionRevealSession,
	actionRevert,
	actionReview,
	actionReviewPick,
	actionSave,
	actionSeatAct,
	actionSeatOpen,
	actionSendBack,
	actionShowThread,
	actionStartNow,
	actionStepDoc,
	actionStepOpen,
	actionStepShow,
	actionStepTimes,
	actionStopClose,
	actionTalkChat,
	actionTalkOpen,
	actionTimelineMoves,
	actionThreadOpen,
	actionTimelineOpen,
	actionToGate,
	actionTryAgain,
	actionVoteDecide,
	actionWaitAdd,
	actionWaitBack,
	actionWaitFrom,
	actionWaitOpen,
	actionWaitPick,
	actionWaitSave,
	actionWithout,
	actionWontDo,
}

func cleanTouch(ev *pluginsdk.UIEvent) bool {
	node, touch := strings.CutPrefix(ev.NodeID, touchPrefix)
	if touch {
		var fields map[string]json.RawMessage
		if json.Unmarshal(ev.Value, &fields) == nil && fields != nil {
			clean := map[string]json.RawMessage{}
			for k, v := range fields {
				clean[strings.TrimPrefix(k, touchPrefix)] = v
			}
			ev.Value, _ = json.Marshal(clean)
		}
	}
	ev.NodeID = node
	return touch
}
func (v *cardVisit) follow(a *app, ws string, out any) (err error) {
	if reply, ok := out.(map[string]any); ok {
		switch open := reply["open"].(type) {
		case map[string]string:
			if page := open["page"]; page != "" {
				err = v.open(a, ws, page, false)
			} else if run := open["session"]; run != "" {
				v.nav = navTo(place{screenSession, sdui.Params{"session": run}})
			}
		case map[string]any:
			if page, _ := open["page"].(string); page != "" {
				err = v.open(a, ws, page, true)
			} else if run, _ := open["session"].(string); run != "" {
				v.nav = navTo(place{screenSession, sdui.Params{"session": run}})
			}
		}
	}
	return err
}
