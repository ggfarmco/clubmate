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
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	verdictApprove  = "approve"
	verdictSendBack = "sendBack"
	verdictAsk      = "ask"

	routeCardChanges = "factory.changes"
)

var (
	errFlowElsewhere = errors.New("this request is already answered")
	errFlowNoText    = errors.New("write a text first")
	errFlowMac       = errors.New("this step is done on the Mac")
	errFlowThere     = errors.New("this step is done in Clubmate on the computer of this workspace")
	errFlowAnswer    = errors.New("this request has no such answer")
	errFlowNoTalk    = errors.New("this discussion is closed")

	flowElsewhereErrs = []error{errFlowElsewhere, errUnknownRequest, errNotAnElicitation, errConnectStale, errLandStale, graphs.ErrStepAnswered, errQuestionAnswered, askdoc.ErrClosed, errAskNoDoc, errNoSession, errClosed}
)

type flowEvent struct {
	pluginsdk.UIEvent

	id   asking.FlowID
	step flowStep
	part string
	pass asking.Pass
}

// away says why a step that opens a program or a page of this computer cannot run for this client.
func (ev flowEvent) away() error {
	switch {
	case ev.id.Client == flowPhone:
		return errFlowMac
	case ev.By.RemoteApp():
		return errFlowThere
	}
	return nil
}

type flowReply struct {
	Open flowOpens      `json:"open,omitzero"`
	Take *offerTakeArgs `json:"take,omitempty"`
	Kept bool           `json:"kept,omitempty"`
}

type flowOpens struct {
	Workspace string `json:"workspace,omitempty"`
	Page      string `json:"page,omitempty"`
	Settings  string `json:"settings,omitempty"`
}

func (a *app) flowAct(ctx context.Context, id asking.FlowID, ev pluginsdk.UIEvent, p asking.Pass, st flowStep) (any, error) {
	fe := flowEvent{UIEvent: ev, id: id, step: st, pass: p}
	switch {
	case ev.NodeID == flowNode(st.Key) && st.Key != "":
	case strings.HasPrefix(ev.NodeID, decideLead):
		hash, part, _ := strings.Cut(strings.TrimPrefix(ev.NodeID, decideLead), "/")
		fe.part = "/" + part
		if p.Current == "" || flowHash(p.Current) != hash {
			return nil, asking.ErrStale
		}
	case st.Kind == flowAskDoc && ev.NodeID == askNodeID(st.Session, st.Request):
		return a.flowDoc(ctx, fe)
	default:
		return nil, asking.ErrStale
	}
	switch ev.Action {
	case actFlowOpen:
		return a.flowReveal(ctx, fe, p)
	}
	if st.Key == "" {
		return nil, asking.ErrStale
	}
	switch ev.Action {
	case actFlowTalk:
		return a.openFlowTalk(ctx, fe, st.Row.talkSession())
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
		return nil, openFlowDoc(ctx, a.host, a.openReport, fe, asked, d.Docs)
	case actFlowCard:
		if st.Entry == nil {
			return nil, asking.ErrStale
		}
		d, _, _ := a.readDecision(id.Workspace, st)
		card, err := flowWaitCard(fe.part, d.Waits)
		if err != nil {
			return nil, err
		}
		goesTo(ctx, cmdid.FactoryCard, sdui.Params{"card": card})
		return nil, nil
	case actFlowReview:
		if err := reviewRefused(fe); err != nil {
			return nil, err
		}
		if st.Kind == flowLand {
			if err := fe.away(); err != nil {
				return nil, err
			}
			return nil, a.landAct(ctx, id.Workspace, editorcall.From(ev), landAnswerArgs{Request: st.Request, Action: landActionReview})
		}
		return nil, a.openCardReview(ctx, fe, "")
	case actFlowView:
		if err := reviewRefused(fe); err != nil {
			return nil, err
		}
		if st.Entry == nil {
			return nil, asking.ErrStale
		}
		return nil, a.openCardReview(ctx, fe, strings.TrimPrefix(fe.part, flowViewNode))
	case actFlowAnswer, actFlowPick, actFlowOption, actFlowReject:
		if fe.discusses() {
			return a.flowDiscuss(ctx, fe)
		}
		return a.flowAnswer(ctx, fe)
	}
	return nil, fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

// openCardReview opens the changes where the user is: the editor runs on this computer, so a window of another one gets the page.
func (a *app) openCardReview(ctx context.Context, ev flowEvent, view string) error {
	card := ev.step.Entry.ID
	if ev.By.RemoteApp() {
		goesTo(ctx, routeCardChanges, sdui.Params{"card": card})
		return nil
	}
	return editorcall.Plain(a.host.RunCommand(ctx, cmdid.FactoryReviewOpen, ev.id.Workspace, map[string]string{"card": card, "view": view, "request": ev.step.Request, "from": editorcall.From(ev)}, nil))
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
			f.Pass = ev.pass
			f.Decision, f.DecisionErr = decisionOf(ctx, a.host, ev.id.Workspace, ev.step.Entry.ID, ev.step.Request)
		}
		plan, err := planFlow(ev, f)
		if err != nil {
			return flowOutcome{}, nil, err
		}
		out, err := a.flowApply(ctx, ev, s, plan)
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
		return plan.Out, s.answer(ctx, st.Request, plan.Choose.Option, deviceOf(ev.id.Client == flowPhone))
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
		if err := a.prompt(ctx, workspace, args); err != nil {
			return flowOutcome{}, err
		}
		s.userSpoke()
		// A message that only stands in the queue leaves the question open.
		plan.Out.open = s.snapshot().askedID() == st.Request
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
	release, ok := flows.Claim(ev.id.Workspace, ev.step.Key)
	if !ok {
		return nil, pluginsdk.ErrGone
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, flowAnswerLimit)
	defer cancel()
	out, reply, err := answer(ctx)
	if errors.Is(err, errLandMoved) || err != nil && ev.step.Kind == flowGate {
		flows.StaleRead(asking.ReadKey{Workspace: ev.id.Workspace, Step: ev.step.Key})
	}
	if flowElsewhere(err) {
		return nil, pluginsdk.ErrGone
	}
	if err != nil {
		return nil, err
	}
	if reply != nil {
		return reply, nil
	}
	if !out.Stay && !out.Later && !out.open {
		out.Answered = agentsapi.Answered(ev.step.needsKey(), "")["answered"]
	}
	return out, nil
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
	case actAsk, sendComment, sendNote:
	default:
		return nil, askdoc.ErrOp
	}
	var ae askEventText
	if err := json.Unmarshal(ev.Value, &ae); err != nil {
		return nil, err
	}
	if agentsapi.AskAction(ae.Op) != ev.Action || ev.RequestID == "" {
		return nil, askdoc.ErrOp
	}
	ae.Key, ae.Device = ev.RequestID, ev.By.Device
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

func openFlowDoc(ctx context.Context, h *pluginsdk.Host, report func(ctx context.Context, workspace, path, anchor string) bool, ev flowEvent, asked []sdui.DocCard, decided []agentsapi.DecisionDoc) error {
	path, err := flowDocPath(ev, asked, decided)
	if err != nil || ev.id.Client == flowPhone && report(ctx, ev.id.Workspace, path, "") {
		return err
	}
	return h.RunCommand(ctx, docsOpenCmd, ev.id.Workspace, docsOpenArgs{Path: path, Session: ev.step.Session}, nil)
}

func (a *app) flowReveal(ctx context.Context, ev flowEvent, p asking.Pass) (any, error) {
	if ev.step.Entry != nil && ev.step.Entry.Settings != "" && ev.away() != nil {
		return nil, ev.away()
	}
	to, err := flowTarget(ev.step, p.Shown, ev.id.Client == flowPhone)
	switch {
	case err != nil || to.Reply != nil:
		return to.Reply, err
	case to.Card != "":
		goesTo(ctx, cmdid.FactoryCard, sdui.Params{"card": to.Card})
	case to.Session != "":
		goesTo(ctx, routeSession, sdui.Params{paramSession: to.Session})
	default:
		goesToPage(ctx, to.Page)
	}
	return nil, nil
}
