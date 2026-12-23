package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
)

const (
	flowPanel      = "panel"
	flowPanelOpen  = "open"
	flowPanelClose = "close"

	verdictApprove  = "approve"
	verdictRevise   = "revise"
	verdictSendBack = "sendBack"
	verdictAsk      = "ask"

	approveShownMark = "."
)

var (
	errFlowElsewhere = errors.New("this request is already answered")
	errFlowNoText    = errors.New("write a text first")
	errFlowMac       = errors.New("this step is done on the Mac")
	errFlowAnswer    = errors.New("this request has no such answer")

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
		return nil, a.flowPanel(ctx, id, ev.Action, ev.Value)
	}
	reply, err := a.flowAct(ctx, id, ev)
	if rerr := a.render(ctx, ev.WorkspaceID); err == nil {
		err = rerr
	}
	return reply, err
}

func (a *app) flowPanel(ctx context.Context, id asking.FlowID, action string, value json.RawMessage) error {
	switch action {
	case flowPanelOpen:
		var at struct {
			Request string `json:"request"`
		}
		if len(value) > 0 {
			if err := json.Unmarshal(value, &at); err != nil {
				return err
			}
		}
		a.flows.StartAt(id, cardStepKey(flowSteps(a.infos(id.Workspace), ""), at.Request))
		return a.render(ctx, id.Workspace)
	case flowPanelClose:
		a.flows.End(id)
	}
	return nil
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
		a.flows.PutOff(id, st.Key)
		return nil, nil
	case actFlowForm:
		a.flows.ShowForm(id, st.Key, strings.TrimPrefix(fe.part, flowFormNode))
		return nil, nil
	case actFlowRead:
		a.staleRead(asking.ReadKey{Workspace: id.Workspace, Step: st.Key})
		return nil, nil
	case actFlowDoc:
		return a.flowOpenDoc(ctx, fe)
	case actFlowReview:
		return nil, a.flowReview(ctx, fe)
	case actFlowAnswer, actFlowPick, actFlowOption, actFlowReject:
		return a.flowAnswer(ctx, fe)
	}
	return nil, fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

func flowMoves(action string) bool {
	return slices.Contains([]string{actFlowNext, actFlowLater, actFlowForm, actFlowRead}, action)
}

func (a *app) flowAnswer(ctx context.Context, ev flowEvent) (any, error) {
	return a.flowClaimed(ctx, ev, func(ctx context.Context) (flowOutcome, any, error) {
		switch ev.step.Kind {
		case flowPermission:
			return a.answerPermission(ctx, ev)
		case flowQuestion:
			return a.answerForm(ev)
		case flowConnect:
			return a.answerRepos(ctx, ev)
		case flowLand:
			return a.answerLanding(ctx, ev)
		case flowText:
			return a.answerText(ev)
		case flowAskDoc:
			return a.answerWhy(ctx, ev)
		case flowBrowser:
			return a.takeBrowser(ev)
		case flowRun:
			return a.answerRun(ctx, ev)
		case flowGate:
			return a.answerCardGate(ctx, ev)
		case flowCap:
			return a.answerCap(ctx, ev)
		}
		return flowOutcome{}, nil, errFlowAnswer
	})
}

func (a *app) flowClaimed(ctx context.Context, ev flowEvent, answer func(context.Context) (flowOutcome, any, error)) (any, error) {
	ok, err := a.flows.Claim(ev.id, ev.step.Key)
	if err != nil || !ok {
		return flowReply{Kept: true}, err
	}
	ctx, cancel := context.WithTimeout(ctx, flowAnswerLimit)
	defer cancel()
	out, reply, err := answer(ctx)
	if errors.Is(err, errLandMoved) || err != nil && ev.step.Kind == flowGate {
		a.staleRead(asking.ReadKey{Workspace: ev.id.Workspace, Step: ev.step.Key})
	}
	result := out.result(err)
	a.flows.Finish(ev.id, ev.step.Key, result)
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

func (a *app) answerPermission(ctx context.Context, ev flowEvent) (flowOutcome, any, error) {
	s, err := a.lookup(ev.id.Workspace, ev.step.Session)
	if err != nil {
		return flowOutcome{}, nil, err
	}
	en, ok := s.flowEntry(entryPermission, ev.step.Request)
	if !ok {
		return flowOutcome{}, nil, errUnknownRequest
	}
	c := permissionContentOf(s.snapshot(), &en, "")
	found, err := a.answerPluginAsk(ctx, s, ev.step.Request, ev.option())
	if !found {
		err = s.answer(ev.step.Request, ev.option(), deviceOf(ev.id.Client == flowPhone))
	}
	if err != nil {
		return flowOutcome{}, nil, err
	}
	if found {
		i := slices.IndexFunc(c.Options, func(o sdui.PermissionOption) bool { return o.ID == ev.option() })
		return flowOutcome{Done: "You answered: " + c.Options[max(i, 0)].Label}, nil, nil
	}
	what := texts.FirstLine(c.Command)
	if what == "" {
		what = c.Text
	}
	done := map[string]string{"allow_once": "You allowed once: ", "allow_always": "You always allow: "}
	for _, o := range c.Options {
		switch {
		case o.ID != ev.option() || strings.HasPrefix(o.Kind, rejectPrefix):
		case done[o.Kind] != "":
			return flowOutcome{Done: done[o.Kind] + what}, nil, nil
		default:
			return flowOutcome{Done: "You answered: " + o.Label}, nil, nil
		}
	}
	return flowOutcome{Done: "You rejected: " + what}, nil, nil
}

func (a *app) answerForm(ev flowEvent) (flowOutcome, any, error) {
	s, err := a.lookup(ev.id.Workspace, ev.step.Session)
	if err != nil {
		return flowOutcome{}, nil, err
	}
	el, ok := s.elicitation(ev.step.Request)
	if !ok {
		return flowOutcome{}, nil, errNotAnElicitation
	}
	to := a.flowName(ev.step)
	if el.Mode == acp.ElicitationURL {
		return a.answerLink(s, el, ev, to)
	}
	values, err := ev.values()
	if err != nil {
		return flowOutcome{}, nil, err
	}
	resp := acp.ElicitationResponse{Action: acp.ElicitationAccept, Content: formContent(ev.lead(), el, values)}
	if err := s.respond(ev.step.Request, resp); err != nil {
		return flowOutcome{}, nil, err
	}
	answered := 0
	for _, f := range el.Fields {
		if !isCustom(el.Fields, f) && (answerText(f, resp.Content[f.Key]) != "" || answerText(f, resp.Content[f.Key+customSuffix]) != "") {
			answered++
		}
	}
	if answered > 1 {
		return flowOutcome{Done: "You sent " + counted(answered, "answer") + " to " + to}, nil, nil
	}
	return flowOutcome{Done: "You answered " + to + ": " + elicitationOutcome(&entry{Elicitation: &el, Response: &resp})}, nil, nil
}

func (a *app) answerLink(s *session, el elicitation, ev flowEvent, to string) (flowOutcome, any, error) {
	if ev.option() == acp.ElicitationDecline {
		return flowOutcome{Done: "You declined: " + to}, nil, s.respond(ev.step.Request, acp.ElicitationResponse{Action: acp.ElicitationDecline})
	}
	if ev.id.Client == flowPhone {
		return flowOutcome{}, nil, errFlowMac
	}
	if !slices.Contains(s.pending(), ev.step.Request) {
		return flowOutcome{}, nil, errNotAnElicitation
	}
	if err := openInBrowser(el.URL); err != nil {
		return flowOutcome{}, nil, err
	}
	return flowOutcome{Done: "You opened the browser for " + to}, nil, s.respond(ev.step.Request, acp.ElicitationResponse{Action: acp.ElicitationAccept})
}

func (a *app) flowName(st flowStep) string {
	if st.Entry != nil {
		return cardNumber(*st.Entry)
	}
	return clipRunes(texts.FirstLine(st.Row.Title), summaryRunes)
}

func (a *app) answerRepos(ctx context.Context, ev flowEvent) (flowOutcome, any, error) {
	s, err := a.lookup(ev.id.Workspace, ev.step.Session)
	if err != nil {
		return flowOutcome{}, nil, err
	}
	rec := s.snapshot()
	i := slices.IndexFunc(rec.ConnectRequests, func(r connectRequest) bool { return r.ID == ev.step.Request })
	if i < 0 {
		return flowOutcome{}, nil, errConnectStale
	}
	repos := rec.ConnectRequests[i].pending()
	_, seen, _ := strings.Cut(strings.TrimPrefix(ev.part, "/"), "/")
	picked := make([]string, 0, len(repos))
	if ev.Action == actFlowAnswer {
		for _, r := range repos {
			picked = append(picked, r.key())
		}
	}
	if ev.Action == actFlowAnswer && len(repos) > 1 {
		values, err := ev.values()
		if err != nil {
			return flowOutcome{}, nil, err
		}
		raw, _ := values[ev.lead()+flowReposNode].([]any)
		picked = stringValues(raw)
	}
	args := connectAnswerArgs{Request: ev.step.Request, Seen: seen}
	for _, r := range repos {
		action := answerSkip
		if slices.Contains(picked, r.key()) {
			action = answerConnect
		}
		args.Answers = append(args.Answers, repoAnswer{Path: r.key(), Action: action})
	}
	if err := a.answerConnect(ctx, ev.id.Workspace, args); err != nil {
		return flowOutcome{}, nil, err
	}
	if len(picked) == 0 {
		return flowOutcome{Done: "You connected no repo"}, nil, nil
	}
	return flowOutcome{Done: "You connected " + counted(len(picked), "repo")}, nil, nil
}

func (a *app) answerLanding(ctx context.Context, ev flowEvent) (flowOutcome, any, error) {
	s, err := a.lookup(ev.id.Workspace, ev.step.Session)
	if err != nil {
		return flowOutcome{}, nil, err
	}
	p, ok := landPropsOf(s.snapshot(), ev.step.Request)
	if !ok {
		return flowOutcome{}, nil, errLandStale
	}
	action, tip, _ := strings.Cut(ev.option(), flowTipPart)
	i := slices.IndexFunc(p.Options, func(o sdui.PermissionOption) bool { return o.ID == action })
	if i < 0 || action == landActionReview {
		return flowOutcome{}, nil, errFlowAnswer
	}
	if err := a.landAct(ctx, ev.id.Workspace, landAnswerArgs{Request: ev.step.Request, Action: action, Tip: tip}); err != nil {
		return flowOutcome{}, nil, err
	}
	name := clipRunes(texts.FirstLine(p.Name), summaryRunes)
	if action == landActionMerge && !p.Gate {
		return flowOutcome{Done: "You landed " + name}, nil, nil
	}
	return flowOutcome{Done: strings.TrimSuffix(p.Options[i].Label, "…") + ": " + name}, nil, nil
}

func (a *app) answerText(ev flowEvent) (flowOutcome, any, error) {
	text, err := ev.text()
	if err != nil {
		return flowOutcome{}, nil, err
	}
	err = a.flowPrompt(ev, promptArgs{Text: text, question: ev.step.Request})
	return flowOutcome{Done: "You answered " + a.flowName(ev.step) + ": " + clipRunes(texts.FirstLine(text), summaryRunes)}, nil, err
}

func (a *app) flowPrompt(ev flowEvent, args promptArgs) error {
	s, err := a.lookup(ev.id.Workspace, ev.step.Session)
	if err != nil {
		return err
	}
	args.Session, args.User = ev.step.Session, true
	if err := a.prompt(ev.id.Workspace, args); err != nil {
		return err
	}
	s.userSpoke()
	return nil
}

func (a *app) answerWhy(ctx context.Context, ev flowEvent) (flowOutcome, any, error) {
	if ev.option() == askdoc.OpReopen {
		_, err := a.askHandle(ctx, ev.id.Workspace, ev.step.Session, ev.step.Request, askdoc.Event{Op: askdoc.OpReopen})
		return flowOutcome{Stay: true}, nil, err
	}
	text, err := ev.text()
	if err != nil {
		return flowOutcome{}, nil, err
	}
	err = a.flowPrompt(ev, promptArgs{Text: text, question: askWhyPart + ev.step.Request})
	return flowOutcome{Done: "You sent your reason to " + a.flowName(ev.step)}, nil, err
}

func (a *app) takeBrowser(ev flowEvent) (flowOutcome, any, error) {
	if ev.id.Client == flowPhone {
		return flowOutcome{}, nil, errFlowMac
	}
	s, err := a.lookup(ev.id.Workspace, ev.step.Session)
	if err != nil {
		return flowOutcome{}, nil, err
	}
	_, offer := s.browserOffer()
	if offer == "" {
		return flowOutcome{}, nil, errFlowElsewhere
	}
	return flowOutcome{Stay: true}, flowReply{Take: &offerTakeArgs{Session: ev.step.Session, Offer: offer}}, nil
}

func (a *app) answerRun(ctx context.Context, ev flowEvent) (flowOutcome, any, error) {
	n := *ev.step.Need
	command, args := graphCommandPrefix+"continue", map[string]any{"id": n.Run, "edge": n.Edge, "move": n.Move}
	done := "You continued " + runTitle(n)
	if n.Kind == needStep {
		command, args = graphCommandPrefix+"approve", map[string]any{"id": n.Run, "node": n.Node, "decision": ev.option(), "move": n.Move}
		done = map[string]string{"once": "You allowed once: ", "always": "You always allow: ", "reject": "You rejected: "}[ev.option()] + texts.FirstLine(n.Command)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return flowOutcome{}, nil, err
	}
	_, err = a.graphs.Command(ctx, pluginsdk.CommandRun{ID: command, WorkspaceID: ev.id.Workspace, Args: raw})
	if err == nil || errors.Is(err, graphs.ErrStepAnswered) {
		a.runNeedAnswered(ctx, ev.id.Workspace, keyOfRun(n))
	}
	return flowOutcome{Done: done}, nil, err
}

func (a *app) answerCardGate(ctx context.Context, ev flowEvent) (flowOutcome, any, error) {
	e := *ev.step.Entry
	number := cardNumber(e)
	args := map[string]string{"card": e.ID, "request": ev.step.Request, "verdict": verdictApprove}
	out := flowOutcome{Done: "You approved " + number}
	option, shown, _ := strings.Cut(ev.option(), approveShownMark)
	switch {
	case ev.Action == actFlowOption && option == verdictApprove:
		if shown != "" {
			args["shown"] = shown
		}
	case ev.Action == actFlowAnswer:
		text, err := ev.text()
		if err != nil {
			return flowOutcome{}, nil, err
		}
		args["notes"] = text
		switch strings.TrimPrefix(ev.part, "/send/") {
		case "ask":
			args["verdict"], out = verdictAsk, flowOutcome{Done: "You asked about " + number, Later: true}
		case "back":
			args["verdict"], out.Done = verdictSendBack, "You sent "+number+" back"
			if args["step"], err = a.backStep(ctx, ev); err != nil {
				return flowOutcome{}, nil, err
			}
		case "revise":
			args["verdict"], out.Done = verdictRevise, "You asked to revise "+number
		default:
			return flowOutcome{}, nil, errFlowAnswer
		}
	default:
		return flowOutcome{}, nil, errFlowAnswer
	}
	return out, nil, a.tellFactory(ctx, ev, cmdid.FactoryGateAnswer, args, !out.Later)
}

func (a *app) backStep(ctx context.Context, ev flowEvent) (string, error) {
	d, err := a.decision(ctx, ev.id.Workspace, ev.step.Entry.ID, ev.step.Request)
	if err != nil {
		return "", err
	}
	values, err := ev.values()
	if err != nil {
		return "", err
	}
	picked, _ := values[ev.lead()+flowStepsNode].(string)
	if picked == "" && len(d.BackSteps) == 1 {
		picked = d.BackSteps[0].ID
	}
	if !slices.ContainsFunc(d.BackSteps, func(s agentsapi.DecisionStep) bool { return s.ID == picked }) {
		return "", errFlowAnswer
	}
	return picked, nil
}

func (a *app) answerCap(ctx context.Context, ev flowEvent) (flowOutcome, any, error) {
	e := *ev.step.Entry
	done, ok := map[string]string{
		"moreRounds": "You gave more rounds to ", "byHand": "You took by hand: ", "toAnalyst": "To the Analyst: ", "wontDo": "Won’t do: ",
	}[ev.option()]
	if !ok {
		return flowOutcome{}, nil, errFlowAnswer
	}
	args := map[string]string{"card": e.ID, "request": ev.step.Request, "act": ev.option()}
	return flowOutcome{Done: done + cardNumber(e)}, nil, a.tellFactory(ctx, ev, cmdid.FactoryBroken, args, true)
}

func (a *app) tellFactory(ctx context.Context, ev flowEvent, command string, args map[string]string, closes bool) error {
	err := a.host.RunCommand(ctx, command, ev.id.Workspace, args, nil)
	if err != nil && ctx.Err() != nil {
		return context.DeadlineExceeded
	}
	if err != nil {
		if d, rerr := a.decision(ctx, ev.id.Workspace, ev.step.Entry.ID, ev.step.Request); rerr != nil || !d.Decided {
			return err
		}
		err, closes = errFlowElsewhere, true
	}
	if closes {
		a.cardNeedAnswered(ctx, ev.id.Workspace, ev.step.Home, cardKey{Card: ev.step.Entry.ID, Request: ev.step.Request})
	}
	return err
}

func (a *app) flowDoc(ctx context.Context, ev flowEvent) (any, error) {
	switch ev.Action {
	case actOpenDoc, actAskOpenFile:
		return nil, a.askPageLink(ctx, ev.UIEvent)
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
		return a.flowClaimed(ctx, ev, func(ctx context.Context) (flowOutcome, any, error) {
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
			return flowOutcome{Done: done + a.flowName(ev.step)}, nil, nil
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
		a.flows.PutOff(ev.id, ev.step.Key)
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
	_, err = a.flowClaimed(ctx, ev, func(ctx context.Context) (flowOutcome, any, error) {
		out := flowOutcome{Done: "You closed the open items of " + a.flowName(ev.step)}
		var err error
		switch {
		case sends:
			out.Done = "You sent " + counted(picked(), "answer") + " to " + a.flowName(ev.step)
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

func (a *app) flowOpenDoc(ctx context.Context, ev flowEvent) (any, error) {
	index, err := strconv.Atoi(strings.TrimPrefix(ev.part, flowDocNode))
	if err != nil {
		return nil, asking.ErrStale
	}
	path := ""
	if ev.step.Kind == flowQuestion {
		if s := a.session(ev.step.Session); s != nil {
			path, _ = s.askDoc(ev.step.Request, strconv.Itoa(index))
		}
	} else if ev.step.Entry != nil {
		if d, ready, _ := a.readDecision(ev.id.Workspace, ev.step); ready && index >= 0 && index < len(d.Docs) {
			path = d.Docs[index].Path
		}
	}
	if path == "" {
		return nil, asking.ErrStale
	}
	if ev.id.Client == flowPhone {
		return flowReply{Open: flowOpens{Doc: path}}, nil
	}
	return nil, a.host.RunCommand(ctx, docsOpenCmd, ev.id.Workspace, docsOpenArgs{Path: path, Session: ev.step.Session}, nil)
}

func (a *app) flowReview(ctx context.Context, ev flowEvent) error {
	if ev.id.Client == flowPhone {
		return errFlowMac
	}
	if ev.step.Kind == flowLand {
		return a.landAct(ctx, ev.id.Workspace, landAnswerArgs{Request: ev.step.Request, Action: landActionReview})
	}
	if ev.step.Entry == nil {
		return errFlowAnswer
	}
	return a.host.RunCommand(ctx, cmdid.FactoryReviewOpen, ev.id.Workspace, map[string]string{"card": ev.step.Entry.ID, "request": ev.step.Request}, nil)
}

func (a *app) flowReveal(ctx context.Context, ev flowEvent, p asking.Pass) (any, error) {
	phone := ev.id.Client == flowPhone
	st := ev.step
	if st.Key == "" {
		st.Session = p.Shown.Session
		if p.Shown.Card != "" && p.Shown.Opens != "" {
			st.Entry = &needEntry{ID: p.Shown.Card}
		}
	}
	switch {
	case st.Entry != nil && st.Entry.Settings != "" && phone:
		return nil, errFlowMac
	case st.Entry != nil && st.Entry.Settings != "":
		return flowReply{Open: flowOpens{Settings: st.Entry.Settings}}, nil
	case (&flowView{step: st}).opensCard():
		if phone {
			return flowReply{Open: flowOpens{Card: st.Entry.ID}}, nil
		}
		return nil, a.revealCard(ctx, ev.id.Workspace, st.Entry.ID)
	case st.Kind == flowRun:
		return a.flowPlace(ctx, ev, runPrefix+st.Need.Run)
	case st.Kind == flowTrust:
		return a.flowPlace(ctx, ev, gatePrefix+st.Request)
	case st.Session == "":
		return nil, asking.ErrStale
	case phone:
		return agentcall.Open(st.Session, 0), nil
	}
	return nil, a.reveal(ctx, ev.id.Workspace, st.Session)
}

func (a *app) flowPlace(ctx context.Context, ev flowEvent, page string) (any, error) {
	if ev.id.Client == flowPhone {
		return flowReply{Open: flowOpens{Page: page}}, nil
	}
	if err := a.open(ctx, ev.id.Workspace, page); err != nil {
		return nil, err
	}
	return nil, a.host.Focus(ctx, ev.id.Workspace, sectionID, pageViewSlot(page))
}
