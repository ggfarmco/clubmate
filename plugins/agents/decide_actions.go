package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	flowPanel      = "panel"
	flowPanelOpen  = "open"
	flowPanelClose = "close"

	verdictApprove  = "approve"
	verdictSendBack = "sendBack"
	verdictAsk      = "ask"
)

var (
	errFlowElsewhere = errors.New("this request is already answered")
	errFlowNoText    = errors.New("write a text first")
	errFlowMac       = errors.New("this step is done on the Mac")
	errFlowAnswer    = errors.New("this request has no such answer")
	errFlowNoTalk    = errors.New("this discussion is closed")

	flowElsewhereErrs = []error{errFlowElsewhere, errUnknownRequest, errNotAnElicitation, errConnectStale, errLandStale, graphs.ErrStepAnswered, errQuestionAnswered, askdoc.ErrClosed, errAskNoDoc, errNoSession, errClosed}
)

type flowEvent struct {
	pluginsdk.UIEvent

	id   asking.FlowID
	step flowStep
	part string
}

type flowReply struct {
	Open flowOpens      `json:"open,omitzero"`
	Take *offerTakeArgs `json:"take,omitempty"`
	Kept bool           `json:"kept,omitempty"`
}

type flowOpens struct {
	Workspace string `json:"workspace,omitempty"`
	Page      string `json:"page,omitempty"`
	Card      string `json:"card,omitempty"`
	Settings  string `json:"settings,omitempty"`
	Doc       string `json:"doc,omitempty"`
}

func (a *app) flowEvent(ctx context.Context, ev pluginsdk.UIEvent, client string) (any, error) {
	if !flowUser(ev) {
		return nil, errFlowUser
	}
	id := asking.FlowID{Workspace: ev.WorkspaceID, Client: client}
	if err := a.flows.Load(ctx, a.saved(), id); err != nil {
		return nil, err
	}
	if client == flowPhone && ev.NodeID == flowPanel {
		switch ev.Action {
		case flowPanelOpen:
			request, err := panelRequest(ev.Value)
			if err != nil {
				return nil, err
			}
			a.flows.StartAt(id, cardStepKey(flowSteps(a.infos(id.Workspace), ""), request))
			return nil, a.render(ctx, id.Workspace)
		case flowPanelClose:
			a.flows.End(id)
		}
		return nil, nil
	}
	reply, err := a.flowAct(ctx, id, ev)
	if rerr := a.render(ctx, ev.WorkspaceID); err == nil {
		err = rerr
	}
	return reply, err
}

func panelRequest(value json.RawMessage) (string, error) {
	var at struct {
		Request string `json:"request"`
	}
	if len(value) == 0 {
		return "", nil
	}
	err := json.Unmarshal(value, &at)
	return at.Request, err
}

func (a *app) flowAct(ctx context.Context, id asking.FlowID, ev pluginsdk.UIEvent) (any, error) {
	if ws, ok := strings.CutPrefix(ev.NodeID, flowOtherNode); ok {
		return flowReply{Open: flowOpens{Workspace: ws, Page: decidePage}}, nil
	}
	switch ev.Action {
	case actFlowAgain:
		a.flows.Again(id)
		return nil, nil
	case actFlowItems:
		a.flows.OpenItems(id)
		return nil, nil
	}
	p, st, _ := a.flowNow(id)
	fe := flowEvent{UIEvent: ev, id: id, step: st}
	switch {
	case strings.HasPrefix(ev.NodeID, decideLead):
		hash, part, _ := strings.Cut(strings.TrimPrefix(ev.NodeID, decideLead), "/")
		fe.part = "/" + part
		if p.Current == "" || flowHash(p.Current) != hash {
			if flowMoves(ev.Action) {
				return nil, nil
			}
			return nil, asking.ErrStale
		}
	case st.Kind == flowAskDoc && ev.NodeID == askNodeID(st.Session, st.Request):
		return a.flowDoc(ctx, fe)
	case st.Kind == flowOpenItems && strings.HasPrefix(ev.NodeID, openFormNode(st.Session)):
		return nil, a.flowOpenItem(ctx, fe)
	default:
		return nil, asking.ErrStale
	}
	switch ev.Action {
	case actFlowNext:
		a.flows.Next(id, p.Current)
		return nil, nil
	case actFlowOpen:
		return a.flowReveal(ctx, fe, p)
	}
	if st.Key == "" {
		return nil, asking.ErrStale
	}
	switch ev.Action {
	case actFlowLater:
		a.flows.PutOff(id, st.Key, st.mark())
		return nil, nil
	case actFlowForm:
		form, draft := strings.TrimPrefix(fe.part, flowFormNode), asking.Draft{}
		if form == flowFormBack && st.Kind == flowGate {
			d, _, _ := a.readDecision(id.Workspace, st)
			draft = backDraft(d)
		}
		a.flows.ShowForm(id, st.Key, form, draft)
		return nil, nil
	case agentpick.DraftAction:
		return nil, a.pickTalkAgent(fe)
	case actFlowTalk:
		return a.openFlowTalk(ctx, fe, st.Row.talkSession())
	case actFlowBack:
		return nil, fe.pickBack(&a.flows)
	case actFlowWhole:
		a.flows.ShowWhole(id, st.Key)
		return nil, nil
	case actFlowRead:
		a.flows.StaleRead(asking.ReadKey{Workspace: id.Workspace, Step: st.Key})
		return nil, nil
	case actFlowDoc:
		var asked []sdui.DocCard
		if s := a.session(st.Session); s != nil && st.Kind == flowQuestion {
			asked = s.flowSession(st).docs()
		}
		var d agentsapi.Decision
		if st.Kind != flowQuestion && st.Entry != nil {
			d, _, _ = a.readDecision(id.Workspace, st)
		}
		return openFlowDoc(ctx, a.host, fe, asked, d.Docs)
	case actFlowCard:
		if st.Entry == nil {
			return nil, asking.ErrStale
		}
		d, _, _ := a.readDecision(id.Workspace, st)
		card, err := flowWaitCard(fe.part, d.Waits)
		switch {
		case err != nil:
			return nil, err
		case id.Client == flowPhone:
			return flowReply{Open: flowOpens{Card: card}}, nil
		}
		return nil, a.revealCard(ctx, id.Workspace, card)
	case actFlowReview:
		if err := reviewRefused(fe); err != nil {
			return nil, err
		}
		if st.Kind == flowLand {
			return nil, a.landAct(ctx, id.Workspace, editorcall.From(ev), landAnswerArgs{Request: st.Request, Action: landActionReview})
		}
		if d, _, _ := a.readDecision(id.Workspace, st); id.Client != flowPhone && d.Reviews != nil {
			a.flows.ToggleForm(id, st.Key, flowFormList)
			return nil, nil
		}
		return nil, a.openCardReview(ctx, id.Workspace, editorcall.From(ev), st, "")
	case actFlowView:
		if err := reviewRefused(fe); err != nil {
			return nil, err
		}
		if st.Entry == nil {
			return nil, asking.ErrStale
		}
		return nil, a.openCardReview(ctx, id.Workspace, editorcall.From(ev), st, strings.TrimPrefix(fe.part, flowViewNode))
	case actFlowAnswer, actFlowPick, actFlowOption, actFlowReject:
		if fe.discusses() {
			return a.flowDiscuss(ctx, fe)
		}
		return a.flowAnswer(ctx, fe)
	}
	return nil, fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

func (a *app) openCardReview(ctx context.Context, workspace, from string, st flowStep, view string) error {
	return a.host.RunCommand(ctx, cmdid.FactoryReviewOpen, workspace, map[string]string{"card": st.Entry.ID, "view": view, "request": st.Request, "from": from}, nil)
}

func flowMoves(action string) bool {
	return slices.Contains([]string{actFlowNext, actFlowLater, actFlowForm, actFlowRead, actFlowBack, actFlowWhole, actFlowTalk, agentpick.DraftAction}, action)
}

func (a *app) flowAnswer(ctx context.Context, ev flowEvent) (any, error) {
	return flowClaimed(ctx, &a.flows, ev, func(ctx context.Context) (flowOutcome, any, error) {
		var s *session
		var f flowAsked
		if ev.step.Need == nil && ev.step.Kind != flowGate && ev.step.Kind != flowCap {
			if s, f.NoSession = a.lookup(ev.id.Workspace, ev.step.Session); s != nil {
				f.Session = s.flowSession(ev.step)
			}
		}
		if ev.readsDecision() {
			f.Pass = a.flows.Pass(ev.id)
			f.Decision, f.DecisionErr = decisionOf(ctx, a.host, ev.id.Workspace, ev.step.Entry.ID, ev.step.Request)
		}
		plan, err := planFlow(ev, f)
		if err != nil {
			return flowOutcome{}, nil, err
		}
		out, err := a.flowApply(ctx, ev, s, plan)
		if talk := f.Decision.Discuss; err != nil && ev.sendsBack() && talk != nil {
			a.flows.SeeNote(ev.id, ev.step.Key, talk.Rev)
		}
		return out, plan.Reply, err
	})
}

func (a *app) flowApply(ctx context.Context, ev flowEvent, s *session, plan flowPlan) (flowOutcome, error) {
	workspace, st := ev.id.Workspace, ev.step
	switch {
	case plan.Choose != nil:
		asked, err := a.answerPluginAsk(ctx, s, st.Request, plan.Choose.Option)
		if asked {
			return plan.Choose.Asked, err
		}
		return plan.Out, s.answer(st.Request, plan.Choose.Option, deviceOf(ev.id.Client == flowPhone))
	case plan.Respond != nil:
		if plan.Open != "" {
			if err := openInBrowser(plan.Open); err != nil {
				return flowOutcome{}, err
			}
		}
		return plan.Out, s.respond(st.Request, *plan.Respond, "")
	case plan.Connect != nil:
		return plan.Out, a.answerConnect(ctx, workspace, *plan.Connect)
	case plan.Land != nil:
		return plan.Out, a.landAct(ctx, workspace, editorcall.From(ev.UIEvent), *plan.Land)
	case plan.Reopen:
		_, err := a.askHandle(ctx, workspace, st.Session, st.Request, askdoc.Event{Op: askdoc.OpReopen})
		return plan.Out, err
	case plan.Prompt != nil:
		args := *plan.Prompt
		args.Session, args.User = st.Session, true
		if err := a.prompt(workspace, args); err != nil {
			return flowOutcome{}, err
		}
		s.userSpoke()
	case plan.Run != nil:
		raw, err := json.Marshal(plan.Run.Args)
		if err != nil {
			return flowOutcome{}, err
		}
		_, err = a.graphs.Command(ctx, pluginsdk.CommandRun{ID: plan.Run.Command, WorkspaceID: workspace, Args: raw})
		if err == nil || errors.Is(err, graphs.ErrStepAnswered) {
			a.runNeedAnswered(ctx, workspace, keyOfRun(*st.Need))
		}
		return plan.Out, err
	case plan.Factory != nil:
		return plan.Out, a.tellFactory(ctx, ev, *plan.Factory)
	}
	return plan.Out, nil
}

func flowClaimed(ctx context.Context, flows *asking.Flows, ev flowEvent, answer func(context.Context) (flowOutcome, any, error)) (any, error) {
	ok, err := flows.Claim(ev.id, ev.step.Key)
	if err != nil || !ok {
		return flowReply{Kept: true}, err
	}
	ctx, cancel := context.WithTimeout(ctx, flowAnswerLimit)
	defer cancel()
	out, reply, err := answer(ctx)
	if errors.Is(err, errLandMoved) || err != nil && ev.step.Kind == flowGate {
		flows.StaleRead(asking.ReadKey{Workspace: ev.id.Workspace, Step: ev.step.Key})
	}
	result := out.result(err)
	result.Mark = ev.step.mark()
	flows.Finish(ev.id, ev.step.Key, result)
	if result.Err != "" || result.Elsewhere {
		return flowReply{Kept: true}, nil
	}
	return reply, nil
}

func flowElsewhere(err error) bool {
	return slices.ContainsFunc(flowElsewhereErrs, func(known error) bool { return errors.Is(err, known) })
}

func (ev flowEvent) option() string {
	option, _ := strings.CutPrefix(ev.part, flowOptionNode)
	return option
}

func (ev flowEvent) lead() string {
	return flowNode(ev.step.Key)
}

func (ev flowEvent) values() (map[string]any, error) {
	var values map[string]any
	err := decode(ev.Value, &values)
	return values, err
}

func (ev flowEvent) text() (string, error) {
	values, err := ev.values()
	if err != nil {
		return "", err
	}
	text, _ := values[ev.lead()+flowTextNode].(string)
	if text = strings.TrimSpace(text); text == "" {
		return "", errFlowNoText
	}
	return text, nil
}

func (ev flowEvent) pickBack(flows *asking.Flows) error {
	values, err := ev.values()
	if err != nil {
		return err
	}
	switch step, _ := values[ev.NodeID].(string); step {
	case "":
	case agentsapi.ReturnMore:
		flows.ShowMore(ev.id, ev.step.Key)
	default:
		flows.PickBack(ev.id, ev.step.Key, step)
	}
	return nil
}

func (a *app) tellFactory(ctx context.Context, ev flowEvent, call flowCall) error {
	e := ev.step.Entry
	err, closes := a.host.RunCommand(ctx, call.Command, ev.id.Workspace, call.Args, nil), call.Closes
	if err != nil && ctx.Err() != nil {
		return context.DeadlineExceeded
	}
	if err != nil {
		if d, rerr := decisionOf(ctx, a.host, ev.id.Workspace, e.ID, ev.step.Request); rerr != nil || !d.Decided {
			return err
		}
		err, closes = errFlowElsewhere, true
	}
	if closes {
		a.cardNeedAnswered(ctx, ev.id.Workspace, ev.step.Home, cardKey{Card: e.ID, Request: ev.step.Request})
	}
	return err
}

func (a *app) flowDoc(ctx context.Context, ev flowEvent) (any, error) {
	if reply, opens, err := a.fileAct(ctx, ev.UIEvent); opens {
		return reply, err
	}
	switch ev.Action {
	case actOpenDoc:
		return nil, a.askDocLink(ctx, ev.UIEvent)
	case actAsk:
	default:
		return nil, nil
	}
	var ae askEventText
	if err := json.Unmarshal(ev.Value, &ae); err != nil {
		return nil, err
	}
	session, request := ev.step.Session, ev.step.Request
	switch ae.Op {
	case askdoc.OpBack, askdoc.OpNext:
		return nil, nil
	case askdoc.OpSend, askdoc.OpSendNow, askdoc.OpReject, askdoc.OpCancelChange, askdoc.OpDismiss:
		return flowClaimed(ctx, &a.flows, ev, func(ctx context.Context) (flowOutcome, any, error) {
			_, err := a.askHandle(ctx, ev.id.Workspace, session, request, askdoc.Event(ae))
			if err != nil {
				return flowOutcome{}, nil, err
			}
			done := "You closed the questions of "
			switch ae.Op {
			case askdoc.OpReject:
				return flowOutcome{Stay: true}, nil, nil
			case askdoc.OpSend, askdoc.OpSendNow:
				done = "You sent your answers to "
			}
			return flowOutcome{Done: done + flowName(ev.step)}, nil, nil
		})
	}
	if _, err := a.askHandle(ctx, ev.id.Workspace, session, request, askdoc.Event(ae)); err != nil {
		return nil, err
	}
	if ae.Op == askdoc.OpAside || ae.Op == askdoc.OpAsideOpen {
		return nil, a.openAskPage(ctx, ev.id.Workspace, session, request, "")
	}
	return nil, nil
}

func (a *app) flowOpenItem(ctx context.Context, ev flowEvent) error {
	s, err := a.lookup(ev.id.Workspace, ev.step.Session)
	if err != nil {
		return err
	}
	st := a.sessionState(ev.id.Workspace, ev.step.Session)
	combo := ""
	if ev.Action == actOpenKey {
		if err := decode(ev.Value, &combo); err != nil {
			return err
		}
	}
	if ev.Action == actOpenLater || combo == "l" {
		a.flows.PutOff(ev.id, ev.step.Key, ev.step.mark())
		return nil
	}
	picked := func() int {
		items := s.openList()
		a.uiMu.Lock()
		defer a.uiMu.Unlock()
		return st.open.args(ev.step.Session, items).picked()
	}
	if ev.Action == actOpenSend {
		values, err := ev.values()
		if err != nil {
			return err
		}
		a.withDraft(st, func(d *openDraft) { d.fill(ev.step.Session, s.openList(), values) })
	}
	sends := ev.Action == actOpenSend || combo == flowSendKey
	if sends && picked() == 0 {
		return nil
	}
	if !sends && (!openCloses(ev.Action, combo)) {
		if ev.Action == actOpenKey {
			return a.openKey(ctx, ev.UIEvent)
		}
		return a.openAct(ctx, ev.UIEvent, s, st)
	}
	_, err = flowClaimed(ctx, &a.flows, ev, func(ctx context.Context) (flowOutcome, any, error) {
		out := flowOutcome{Done: "You closed the open items of " + flowName(ev.step)}
		var err error
		switch {
		case sends:
			out.Done = "You sent " + counted(picked(), "answer") + " to " + flowName(ev.step)
			err = a.sendOpen(ctx, ev.id.Workspace, s, st)
		case ev.Action == actOpenKey:
			err = a.openKey(ctx, ev.UIEvent)
		default:
			err = a.openAct(ctx, ev.UIEvent, s, st)
		}
		out.Later = err == nil && s.snapshot().OpenCount > 0
		out.Stay = out.Later && combo == "delete"
		return out, nil, err
	})
	return err
}

func openCloses(action, combo string) bool {
	return slices.Contains([]string{actOpenBacklog, actOpenNoAll}, action) || slices.Contains([]string{openBacklogKey, "delete", "shift+delete"}, combo)
}

func openFlowDoc(ctx context.Context, h *pluginsdk.Host, ev flowEvent, asked []sdui.DocCard, decided []agentsapi.DecisionDoc) (any, error) {
	path, err := flowDocPath(ev, asked, decided)
	if err != nil {
		return nil, err
	}
	if ev.id.Client == flowPhone {
		return flowReply{Open: flowOpens{Doc: path}}, nil
	}
	return nil, h.RunCommand(ctx, docsOpenCmd, ev.id.Workspace, docsOpenArgs{Path: path, Session: ev.step.Session}, nil)
}

func (a *app) flowReveal(ctx context.Context, ev flowEvent, p asking.Pass) (any, error) {
	workspace := ev.id.Workspace
	to, err := flowTarget(ev.step, p.Shown, ev.id.Client == flowPhone)
	switch {
	case err != nil || to.Reply != nil:
		return to.Reply, err
	case to.Card != "":
		return nil, a.revealCard(ctx, workspace, to.Card)
	case to.Session != "":
		return nil, a.reveal(ctx, workspace, to.Session, a.openSession)
	}
	if err := a.open(ctx, workspace, to.Page); err != nil {
		return nil, err
	}
	return nil, a.host.Focus(ctx, workspace, sectionID, pageViewSlot(to.Page))
}
