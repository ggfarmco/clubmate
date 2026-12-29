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
	Forms       map[string]pageForm `json:"forms,omitempty"`
	Folds       map[string]bool     `json:"folds,omitempty"`
	Cursors     map[string]string   `json:"cursors,omitempty"`
	Answered    []string            `json:"answered,omitempty"`
	First       string              `json:"-"`
	nav         *sdui.Nav
	state       map[string]sdui.StateDef
	seen, end   string
	docRevision string
	rev         int
}

func (v *cardVisit) openStepDoc(path string) {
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
	link          *watched
}

func (a *app) cardScene(ctx context.Context, ws, route string, p sdui.Params) (cardScene, error) {
	if err := a.ensureScreens(ctx, ws); err != nil {
		return cardScene{}, err
	}
	v := &cardVisit{}
	if raw := p[paramForm]; raw != "" && json.Unmarshal([]byte(raw), v) != nil {
		return cardScene{}, errNoPage
	}
	if v.Forms == nil {
		v.Forms = map[string]pageForm{}
	}
	if v.Cursors == nil {
		v.Cursors = map[string]string{}
	}
	if v.Folds == nil {
		v.Folds = map[string]bool{}
	}
	s := cardScene{app: &app{appState: a.appState, visit: v}, ws: ws, id: pageNeeds, title: nameNeeds}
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
	if w := a.linkOfCard(ws, card); w != nil {
		reader := w.viewer()
		if reader == nil {
			return cardScene{}, pluginsdk.ErrGone
		}
		s.app = &app{appState: reader.appState, visit: v}
		s.link = w
	}
	c, ok := s.store.card(ws, card)
	if !ok {
		if _, _, join := s.joinCardForm(ws, cardPage(card), card); !join || route != screenCard {
			return cardScene{}, pluginsdk.ErrGone
		}
	}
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
		r, ok := s.store.request(ws, p["request"])
		if !ok || r.Card != card || r.Kind != requestGate {
			return cardScene{}, pluginsdk.ErrGone
		}
		b, ok := s.store.board(ws, c.Board)
		if !ok {
			return cardScene{}, pluginsdk.ErrGone
		}
		if live, ok := s.openGateOf(ws, c); ok && live.Step == r.Step && live.ID != r.ID {
			return cardScene{}, pluginsdk.ErrGone
		}
		s.id = gatePage(b.ID, r.Step, card)
		end := s.endOf(ws, b, c)
		v.end, v.rev = end.mark(), r.noteRev()
		v.First = p["first"]
		v.seen = gateStamp(b, c, r, v.end)
	case screenDoc:
		run, req, ok := strings.Cut(p["doc"], ":")
		if !ok || run == "" || req == "" || s.link != nil {
			return cardScene{}, pluginsdk.ErrGone
		}
		s.id = agentsapi.AskDocPage(card, run, req)
		if x, y, z, ok := agentsapi.CutAskDocPage(s.id); !ok || x != card || y != run || z != req {
			return cardScene{}, pluginsdk.ErrGone
		}
	default:
		return cardScene{}, errNoPage
	}
	return s, nil
}

func gateStamp(b Board, c Card, r Request, end string) string {
	return revisionOf(b.Version, b.Moves, b.Steps, c, r, end)
}

func revisionOf(values ...any) string {
	data, _ := json.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (a *app) cardScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	s, err := a.cardScene(ctx, r.WorkspaceID, r.Route, r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	kind, ref := pageOf(s.id)
	if s.link == nil {
		s.prepare(ctx, s.ws, s.id)
		s.lookAtPage(s.ws, s.id)
	}
	draw := func(mac bool) sdui.Node {
		page := func() sdui.Node {
			switch kind {
			case kindCard:
				return s.cardView(s.ws, ref, mac)
			case kindTimeline:
				return s.timelineView(s.ws, s.id, ref, mac)
			case kindSteps:
				return s.stepsView(s.ws, s.id, ref, mac)
			case kindText:
				return s.cardTextView(s.ws, s.id, ref, mac)
			case kindGate:
				return s.gateView(ctx, s.ws, ref, mac)
			case kindDoc:
				return s.docView(s.ws, s.id, mac)
			case pageNeeds:
				return s.needsView(ctx, s.ws, s.id, mac)
			}
			return sdui.Empty(textGone)
		}
		var n sdui.Node
		if s.link != nil {
			n = a.watchedTree(s.ws, s.id, s.link, s.app, page)
		} else {
			n = a.withOwnerStatus(s.ws, s.id, page())
		}
		return cardNodesFor(n, !mac, s.visit.seen)
	}
	out := sdui.Screen{Meta: sdui.ScreenMeta{Title: s.title}}
	if kind == kindDoc {
		out.Tree = draw(true)
	} else {
		out.Tree = sdui.VStack(forInput(draw(true), "pointer"), forInput(sdui.VStack(draw(false)), "touch"))
	}
	out.State = s.visit.state
	return out, nil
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

func withSeen(n sdui.Node, action, seen string) sdui.Node {
	event := sdui.Event(action)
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
		switch action {
		case actionApprove, actionSendBack, actionAsk:
			if touch {
				n.ID = seenPrefix + seen + "/" + n.ID
				break
			}
			n = withSeen(n, action, seen)
		case actionKey:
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
		event := sdui.Event(actionPost)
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
	ctx = withAction(ctx)
	s, err := a.cardScene(ctx, ev.WorkspaceID, ev.Route, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	kind, ref := pageOf(s.id)
	touch := cleanTouch(&ev)
	node := ev.NodeID
	if tail, ok := strings.CutPrefix(node, seenPrefix); ok {
		seen, id, ok := strings.Cut(tail, "/")
		if !ok || seen != s.visit.seen || ev.Seen != "" && ev.Seen != seen {
			return sdui.Result{}, errGateChanged
		}
		ev.Seen, node = seen, id
	}
	ev.NodeID = node
	if s.link != nil && !watchedPress(kind, ev) {
		return sdui.Result{}, errWatchOnly
	}
	if s.link == nil && s.onlyReads(s.ws, s.id, ev) {
		return sdui.Result{}, errWatchOnly
	}
	if ev.Action == actionBack {
		return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
	}
	before := s.visit.encoded()
	ctx = context.WithValue(ctx, originKey{}, s.id)
	var out any
	switch ev.Action {
	case actionOpen, actionOpenCard, actionOpenDoc, actionStepOpen, actionStepTimes, actionOpenSession, actionRevealSession, actionFolder:
		out, err = s.act(ctx, ev, s.id, !touch)
	default:
		out, err = s.press(ctx, ev, kind, ref, !touch)
	}
	if err != nil {
		return sdui.Result{}, err
	}
	v := s.visit
	err = v.follow(s.app, s.ws, out)
	if after := v.encoded(); after != before && v.nav == nil {
		p := maps.Clone(ev.Params)
		if p == nil {
			p = sdui.Params{}
		}
		p[paramForm] = after
		v.nav = navInstead(place{ev.Route, p}.trim())
	}
	return sdui.Result{Value: out, Nav: v.nav}, err
}

func (s cardScene) press(ctx context.Context, ev pluginsdk.UIEvent, kind, ref string, mac bool) (any, error) {
	switch kind {
	case kindCard:
		base, _ := pageQuery(ref)
		if b, f, ok := s.joinCardForm(s.ws, s.id, base); ok {
			return s.joinCardAct(ctx, ev, s.id, b, f, mac)
		}
		return s.cardAct(ctx, ev, cardNodes(ref), ref, mac)
	case kindTimeline:
		return s.timelineAct(ctx, ev, s.id, ref, mac)
	case kindSteps:
		return s.stepsAct(ctx, ev, s.id, ref, mac)
	case kindText:
		return s.cardTextAct(ctx, ev, s.id, ref, mac)
	case kindGate:
		return s.gateAct(ctx, ev, s.id, ref, mac)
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
	actionChooseBranch,
	actionClose,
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
	actionDocWhy,
	actionEachBoard,
	actionEditOpen,
	actionEntry,
	actionFolder,
	actionGateApply,
	actionGateCard,
	actionGiveBack,
	actionKeep, actionJoinLet, actionJoinCode, actionJoinRefuse,
	actionKey,
	actionLeaveOut,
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
	actionPartAct,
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
			}
		}
	}
	return err
}
