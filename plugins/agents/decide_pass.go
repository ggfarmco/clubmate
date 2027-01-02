package main

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentpick"
)

const (
	decidePage = "decide"
	decideLead = "decide/"
	decideCard = decidePage + "?" + paramCard + "="

	flowMac   = "mac"
	flowPhone = "phone"

	flowAnswerLimit = 10 * time.Second

	coreCaller = "core"
)

var (
	errFlowUser  = errors.New("only the user answers here")
	errFlowOwner = errors.New("only the owner sees what waits in other workspaces")

	flowCallLead = regexp.MustCompile(`^plugin \S+ command\.run: `)
)

type flowLists struct {
	infos []sessionInfo
	steps []flowStep
	items []flowStep
	later []string
}

// ofSessions is the part that a guest sees: the questions of the sessions. The cards, the runs and the new gates wait for the owner,
// and what waits for the guest is in their Inbox.
func (l flowLists) ofSessions() flowLists {
	l.infos = slices.DeleteFunc(l.infos, func(info sessionInfo) bool { return info.Kind != "" })
	l.steps = slices.DeleteFunc(l.steps, func(st flowStep) bool { return st.Row.Kind != "" })
	for i := range l.steps {
		l.steps[i].Entry = nil
	}
	return l
}

type decideArgs struct {
	From string `json:"from"`
}

type decideResult struct {
	Page string `json:"page"`
}

func (a *app) decideCommand(ctx context.Context, cmd pluginsdk.CommandRun, args decideArgs) (any, error) {
	if cmd.Agent || cmd.Caller != "" || cmd.Via != "" && cmd.Via != coreCaller {
		return nil, errFlowUser
	}
	return decideResult{Page: decidePage}, nil
}

func flowHash(key string) string {
	h := fnv.New64a()
	h.Write([]byte(key))
	return strconv.FormatUint(h.Sum64(), 36)
}

func flowNode(key string) string {
	return decideLead + flowHash(key)
}

func (a *app) flowNeedsMoved(workspace string) {
	if a.host == nil {
		return
	}
	ctx := a.host.Own("redraw the questions")
	logError("refresh inbox", a.host.Invalidate(ctx, "", routeInbox, nil))
	logError("draw questions", a.host.Invalidate(ctx, workspace, routeOpen, nil))
	logError("draw decisions", a.host.Invalidate(ctx, workspace, routeDecide, nil))
}

type flowOutcome struct {
	Done  string `json:"done,omitempty"`
	Later bool   `json:"later,omitempty"`
	Stay  bool   `json:"stay,omitempty"`
	// Answered names the row of the Inbox that this press answered, as agentsapi.Answered does.
	Answered any `json:"answered,omitempty"`

	open bool // the message waits in the queue, so the question still stands
}

func callText(err error) string {
	text := err.Error()
	if rpcErr, ok := errors.AsType[*jsonrpc2.Error](err); ok {
		text = flowCallLead.ReplaceAllString(rpcErr.Message, "")
	}
	return strings.TrimSpace(text)
}

func returnedFields(rec record, form string) []sdui.Returned {
	return slices.DeleteFunc(returnedAt(rec.Returned, time.Now()), func(it sdui.Returned) bool {
		if form == "" {
			return it.Field != ""
		}
		return !strings.HasPrefix(it.Field, form+"/")
	})
}

func (q questionRoutes) ready(ctx context.Context) error {
	select {
	case <-q.a.chatRoutes.loaded:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q questionRoutes) add(h *pluginsdk.Host) {
	h.Route(routeOpen, q.open)
	h.Route(routeDecide, q.decide)
	for _, route := range []string{routeOpen, routeDecide} {
		for _, act := range append(slices.Clone(openActions), actTook) {
			h.On(route, act, q.act)
		}
	}
	h.On(routeOpen, actOpenSendAll, q.act)
	for _, act := range []string{actFlowAnswer, actFlowPick, actFlowOption, actFlowReject, actFlowLater, actFlowOpen, actFlowNext, actFlowForm, actFlowDoc, actFlowReview, actFlowView, actFlowCard, actFlowRead, actFlowAgain, actFlowItems, actFlowOther, actFlowWhole, actFlowTalk, agentpick.DraftAction, actAsk, sendComment, sendNote, actOpenDoc} {
		h.On(routeDecide, act, q.act)
	}
}

func (q questionRoutes) steps(ctx context.Context, ws string, params sdui.Params) (flowLists, flowStep, error) {
	sid, item, card := params[paramSession], params[paramItem], params[paramCard]
	infos := q.a.infos(ws, pluginsdk.AskedBy(ctx) == "")
	l := flowLists{infos: infos, steps: flowSteps(infos, item), items: openSteps(infos)}
	if pluginsdk.AskedBy(ctx) != "" {
		l = l.ofSessions()
	} else {
		keys := make([]string, 0, len(l.steps))
		for _, st := range l.steps {
			keys = append(keys, st.Key)
		}
		q.a.flows.KeepReads(ws, keys)
	}
	// The client carries the deferred requests. A newer reply makes the request visible again.
	deferred := strings.Split(params["later"], ",")
	for _, step := range l.steps {
		if slices.Contains(deferred, step.deferredID()) {
			l.later = append(l.later, step.Key)
		}
	}
	if item == "" && (sid == "" || card != "") {
		st, err := l.first(card)
		return l, st, err
	}
	if key := cardStepKey(l.steps, item); key != "" {
		item = key
	}
	for _, st := range slices.Concat(l.steps, l.items) {
		if sid != "" && sid != st.Session {
			continue
		}
		if item == "" || item == st.Key || item == st.Request && sid != "" {
			return l, st, nil
		}
	}
	// An explicit question can still be read after another device answered it.
	if sid != "" && item != "" {
		request := strings.TrimPrefix(item, sid+"/")
		if asksInTurn(request) {
			if s, err := q.a.lookup(ws, sid); err == nil {
				rec := s.snapshot()
				st := flowStep{Session: sid, Request: request, Key: sid + "/" + request, Kind: flowKindOf(rec, request), Row: sessionInfo{record: &rec}}
				if en := s.flowSession(st).Entry; en != nil && (en.Outcome != nil || en.Response != nil) {
					st.Answered = true
					return l, st, nil
				}
			}
		}
	}
	return l, flowStep{}, pluginsdk.ErrGone
}

// first gives the request that a page with no request of its own shows: the one of the card, else the first that the user did not put off.
func (l flowLists) first(card string) (flowStep, error) {
	if card != "" {
		if st, ok := cardStepOf(l.steps, card); ok {
			return st, nil
		}
		return flowStep{}, pluginsdk.ErrGone
	}
	for _, step := range l.steps {
		if !slices.Contains(l.later, step.Key) {
			return step, nil
		}
	}
	return flowStep{}, nil
}

func (st flowStep) deferredID() string {
	key := st.Key
	if st.Entry != nil && !st.Entry.Answered.IsZero() {
		key += "/" + st.Entry.Answered.UTC().Format(time.RFC3339Nano)
	}
	return flowHash(key)
}

func decisionPass(params sdui.Params, st flowStep, l flowLists) (asking.FlowID, asking.Pass) {
	client := flowMac
	if params["client"] == flowPhone {
		client = flowPhone
	}
	p := asking.Pass{Current: st.Key, Items: st.Kind == flowOpenItems, Form: params["form"], Whole: params["whole"] == "1", Back: params["back"], Pick: params["pick"], Card: params[paramCard]}
	p.Later = l.later
	if st.Answered {
		p.Gone = true
		p.Shown = asking.Shown{Session: st.Session, Request: st.Request, Kind: st.Kind}
	}
	p.More, _ = strconv.Atoi(params["more"])
	p.Rev, _ = strconv.Atoi(params["rev"])
	return asking.FlowID{Client: client}, p
}

func (q questionRoutes) decide(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := q.ready(ctx); err != nil {
		return sdui.Screen{}, err
	}
	l, st, err := q.steps(ctx, r.WorkspaceID, r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	ws, err := q.a.host.GetWorkspace(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	id, p := decisionPass(r.Params, st, l)
	id.Workspace = ws.ID
	facts := q.a.flowFacts(ctx, id, p, st, l.infos)
	if draft := backDraft(facts.Decision); p.Form == flowFormBack && p.Rev == draft.Rev {
		p.Note = draft.Note
	}
	v := flowView{flowFacts: facts, id: id, ws: ws, pass: p, step: st, lead: flowNode(p.Page()), now: time.Now(), may: func(right string) bool { return pluginsdk.May(ctx, right) }}
	v.page(l.steps, l.items)
	tree := v.node()
	if !p.Gone && st.Kind == flowQuestion && facts.Session != nil {
		form := elicitationNode(st.Session, st.Request)
		items := returnedFields(facts.Session.Rec, form)
		for i := range items {
			items[i].Field = v.lead + strings.TrimPrefix(items[i].Field, form)
		}
		tree = sdui.GiveBack(tree, items)
	}
	return sdui.Screen{Tree: withEvents(tree)}, nil
}

func (q questionRoutes) act(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !namedPerson(ev.By, ev.IsPerson()) {
		return sdui.Result{}, errFlowUser
	}
	if err := q.ready(ctx); err != nil {
		return sdui.Result{}, err
	}
	defer q.a.host.Invalidate(ctx, ev.WorkspaceID, ev.Route, nil)
	to := &navTo{}
	ctx = context.WithValue(ctx, navKey{}, to)
	if ev.Action == actOpenSendAll {
		return sdui.Result{}, q.sendAll(ctx, ev)
	}
	if ev.Route == routeOpen && ev.Action == actOpenKey && ev.NodeID == openQueueNode {
		var target openTarget
		if err := decode(ev.Value, &target); err != nil {
			return sdui.Result{}, err
		}
		s, err := q.a.lookup(ev.WorkspaceID, target.Session)
		if target.Session == "" || err != nil {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		err = q.openTarget(ctx, ev, s, target)
		return sdui.Result{Nav: to.nav}, err
	}
	if slices.Contains(openActions, ev.Action) || ev.Action == actTook {
		sid, _, _ := strings.Cut(ev.NodeID, "/")
		if ev.Route == routeDecide {
			_, st, err := q.steps(ctx, ev.WorkspaceID, ev.Params)
			if err != nil {
				return sdui.Result{}, err
			}
			if ev.Action == actTook && ev.NodeID == flowNode(st.Key) {
				sid = st.Session
			}
			if sid != st.Session {
				return sdui.Result{}, pluginsdk.ErrGone
			}
		}
		if sid == "" {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		s, err := q.a.lookup(ev.WorkspaceID, sid)
		if err != nil {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		if ev.Action == actTook {
			return q.a.chatRoutes.took(ctx, chatAct{UIEvent: ev, s: s})
		}
		err = q.openAct(ctx, ev, s)
		return sdui.Result{Nav: to.nav}, err
	}
	l, st, err := q.steps(ctx, ev.WorkspaceID, ev.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	id, p := decisionPass(ev.Params, st, l)
	id.Workspace = ev.WorkspaceID
	if strings.HasPrefix(ev.NodeID, flowOtherNode) && ev.Action == actFlowOther {
		if pluginsdk.AskedBy(ctx) != "" {
			return sdui.Result{}, errFlowOwner
		}
		return sdui.Result{Value: flowReply{Open: flowOpens{Workspace: strings.TrimPrefix(ev.NodeID, flowOtherNode), Page: decidePage}}}, nil
	}
	if ev.Action == actFlowItems {
		return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: routeOpen}}}, nil
	}
	if strings.HasPrefix(ev.NodeID, flowNode(p.Page())+"/") {
		if nav, err := q.move(ev, l, st, p); nav != nil || err != nil {
			return sdui.Result{Nav: nav}, err
		}
	}
	if p.Gone && ev.Action != actFlowOpen {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	reply, err := q.a.flowAct(ctx, id, ev, p, st)
	to.answered(p, ev.Params, reply)
	return sdui.Result{Nav: to.nav, Value: reply}, err
}

// answered closes the page of one card after its answer. A page of all requests that an open form had tied to one of them goes on to the next.
func (to *navTo) answered(p asking.Pass, params sdui.Params, reply any) {
	out, ok := reply.(flowOutcome)
	if !ok || out.Stay || to.nav != nil {
		return
	}
	switch {
	case p.Card != "":
		to.nav = &sdui.Nav{Pop: true}
	case params[paramItem] != "" && params[paramSession] == "":
		to.nav = &sdui.Nav{Replace: &sdui.NavTarget{Route: routeDecide, Params: flowParams(params["client"], params["later"])}}
	}
}

// flowParams is the address of the page of all requests, with no request and no form. later holds the requests put off.
func flowParams(client, later string) sdui.Params {
	params := sdui.Params{"client": client}
	if later != "" {
		params["later"] = later
	}
	return params
}

func (q questionRoutes) move(ev pluginsdk.UIEvent, l flowLists, st flowStep, p asking.Pass) (*sdui.Nav, error) {
	params := maps.Clone(ev.Params)
	if params == nil {
		params = sdui.Params{}
	}
	params[paramItem] = st.Key
	switch ev.Action {
	case actFlowLater, actFlowNext, actFlowAgain:
		var later []string
		if ev.Action != actFlowAgain {
			for _, step := range l.steps {
				if slices.Contains(l.later, step.Key) || ev.Action == actFlowLater && step.Key == st.Key {
					later = append(later, step.deferredID())
				}
			}
		}
		params = flowParams(params["client"], strings.Join(later, ","))
	case actFlowForm:
		params["form"], _ = strings.CutPrefix(ev.NodeID, flowNode(st.Key)+flowFormNode)
		if ev.NodeID == flowNode(st.Key)+flowPageNode {
			delete(params, "form")
		}
		if params["form"] == flowFormBack && st.Entry != nil {
			d, ok, err := q.a.readDecision(ev.WorkspaceID, st)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, errFlowAnswer
			}
			b := backDraft(d)
			params["rev"] = strconv.Itoa(b.Rev)
			params["back"] = b.Step
			params["more"] = strconv.Itoa(b.Level)
		}
	case actFlowWhole:
		params["whole"] = "1"
	case agentpick.DraftAction:
		pick, err := agentpick.Picked(ev.NodeID, ev.Value)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(pick)
		if err != nil {
			return nil, err
		}
		params["pick"] = string(raw)
	case actFlowReview:
		if st.Kind != flowGate || st.Entry == nil || ev.Device != "" {
			return nil, nil
		}
		d, _, _ := q.a.readDecision(ev.WorkspaceID, st)
		if d.Reviews == nil {
			return nil, nil
		}
		if p.Form == flowFormList {
			delete(params, "form")
		} else {
			params["form"] = flowFormList
		}
	default:
		return nil, nil
	}
	return &sdui.Nav{Replace: &sdui.NavTarget{Route: routeDecide, Params: params}}, nil
}
