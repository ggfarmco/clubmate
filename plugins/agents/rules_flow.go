package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

const (
	needIconAllow = "hand.raised"
	needIconStep  = "dollarsign"
	needIconOther = "exclamationmark"
)

type flowSession struct {
	Rec      record
	Entry    *entry
	Prefill  map[int]elicitPrefill
	Pending  bool
	Offer    offerCard
	OfferID  string
	Reply    string
	Rejected *askDocState
}

func (s flowSession) docs() []sdui.DocCard {
	if s.Entry == nil {
		return nil
	}
	return s.Entry.AskDocs
}

func (s flowSession) rejected(request string) bool {
	return s.Rejected != nil && s.Rejected.Request == request
}

type flowAsked struct {
	Session     flowSession
	NoSession   error
	Decision    agentsapi.Decision
	DecisionErr error
	Pass        asking.Pass
}

type flowPlan struct {
	Out     flowOutcome
	Reply   any
	Choose  *flowChoice
	Open    string
	Respond *harness.Answer
	Connect *connectAnswerArgs
	Land    *landAnswerArgs
	Prompt  *promptArgs
	Reopen  bool
	Run     *flowCall
	Factory *flowCall
}

type flowChoice struct {
	Option string
	Asked  flowOutcome
}

type flowCall struct {
	Command string
	Args    map[string]any
	Closes  bool
}

type flowOpening struct {
	Reply   any
	Card    string
	Page    string
	Session string
}

func planFlow(ev flowEvent, f flowAsked) (flowPlan, error) {
	st := ev.step
	switch st.Kind {
	case flowRun:
		return planRun(ev), nil
	case flowGate:
		return planGate(ev, f)
	case flowCap:
		return planCap(ev)
	case flowText:
		text, err := ev.text()
		return flowPlan{
			Out:    flowOutcome{Done: "You answered " + flowName(st) + ": " + clipRunes(texts.FirstLine(text), summaryRunes)},
			Prompt: &promptArgs{Text: text, question: st.Request},
		}, cmp.Or(err, f.NoSession)
	case flowAskDoc:
		return planWhy(ev, f)
	case flowBrowser:
		if err := ev.away(); err != nil {
			return flowPlan{}, err
		}
	case flowPermission, flowQuestion, flowConnect, flowLand:
	default:
		return flowPlan{}, errFlowAnswer
	}
	if f.NoSession != nil {
		return flowPlan{}, f.NoSession
	}
	switch st.Kind {
	case flowPermission:
		return planPermission(ev, f.Session)
	case flowQuestion:
		return planForm(ev, f.Session)
	case flowConnect:
		return planRepos(ev, f.Session.Rec)
	case flowLand:
		return planLanding(ev, f.Session.Rec)
	}
	if f.Session.OfferID == "" {
		return flowPlan{}, errFlowElsewhere
	}
	return flowPlan{Out: flowOutcome{Stay: true}, Reply: flowReply{Take: &offerTakeArgs{Session: st.Session, Offer: f.Session.OfferID}}}, nil
}

func flowName(st flowStep) string {
	if st.Entry != nil {
		return cardNumber(*st.Entry)
	}
	return clipRunes(texts.FirstLine(st.Row.Title), summaryRunes)
}

func planPermission(ev flowEvent, s flowSession) (flowPlan, error) {
	if s.Entry == nil {
		return flowPlan{}, errUnknownRequest
	}
	c := permissionContentOf(s.Rec, s.Entry, "")
	what := texts.FirstLine(c.Command)
	if what == "" {
		what = c.Text
	}
	plan := flowPlan{Out: flowOutcome{Done: "You rejected: " + what}, Choose: &flowChoice{Option: ev.option()}}
	if len(c.Options) == 0 {
		return plan, nil
	}
	i := slices.IndexFunc(c.Options, func(o sdui.PermissionOption) bool { return o.ID == ev.option() })
	plan.Choose.Asked = flowOutcome{Done: "You answered: " + c.Options[max(i, 0)].Label}
	done := map[string]string{"allow_once": "You allowed once: ", "allow_always": "You always allow: "}
	for _, o := range c.Options {
		switch {
		case o.ID != ev.option() || strings.HasPrefix(o.Kind, rejectPrefix):
		case done[o.Kind] != "":
			plan.Out.Done = done[o.Kind] + what
			return plan, nil
		default:
			plan.Out.Done = "You answered: " + o.Label
			return plan, nil
		}
	}
	return plan, nil
}

func planForm(ev flowEvent, s flowSession) (flowPlan, error) {
	if s.Entry == nil || s.Entry.Elicitation == nil {
		return flowPlan{}, errNotAnElicitation
	}
	el, to := *s.Entry.Elicitation, flowName(ev.step)
	if el.Mode == harness.QuestionURL {
		switch {
		case ev.option() == harness.AnswerDecline:
			return flowPlan{Out: flowOutcome{Done: "You declined: " + to}, Respond: &harness.Answer{Action: harness.AnswerDecline}}, nil
		case ev.away() != nil:
			return flowPlan{}, ev.away()
		case !s.Pending:
			return flowPlan{}, errNotAnElicitation
		}
		return flowPlan{Out: flowOutcome{Done: "You opened the browser for " + to}, Open: el.URL, Respond: &harness.Answer{Action: harness.AnswerAccept}}, nil
	}
	values, err := ev.values()
	if err != nil {
		return flowPlan{}, err
	}
	resp := harness.Answer{Action: harness.AnswerAccept, Content: formContent(ev.lead(), el, values)}
	answered := 0
	for _, f := range el.Fields {
		if !isCustom(el.Fields, f) && (answerText(f, resp.Content[f.Key]) != "" || answerText(f, resp.Content[f.Key+customSuffix]) != "") {
			answered++
		}
	}
	done := "You sent " + counted(answered, "answer") + " to " + to
	if answered <= 1 {
		done = "You answered " + to + ": " + elicitationOutcome(&entry{Elicitation: &el, Response: &resp})
	}
	return flowPlan{Out: flowOutcome{Done: done}, Respond: &resp}, nil
}

func planRepos(ev flowEvent, rec record) (flowPlan, error) {
	i := slices.IndexFunc(rec.ConnectRequests, func(r connectRequest) bool { return r.ID == ev.step.Request })
	if i < 0 {
		return flowPlan{}, errConnectStale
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
			return flowPlan{}, err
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
	done := "You connected " + counted(len(picked), "repo")
	if len(picked) == 0 {
		done = "You connected no repo"
	}
	return flowPlan{Out: flowOutcome{Done: done}, Connect: &args}, nil
}

func planLanding(ev flowEvent, rec record) (flowPlan, error) {
	p, ok := landPropsOf(rec, ev.step.Request)
	if !ok {
		return flowPlan{}, errLandStale
	}
	action, tip, _ := strings.Cut(ev.option(), flowTipPart)
	i := slices.IndexFunc(p.Options, func(o sdui.PermissionOption) bool { return o.ID == action })
	if i < 0 || action == landActionReview {
		return flowPlan{}, errFlowAnswer
	}
	name := clipRunes(texts.FirstLine(p.Name), summaryRunes)
	done := p.Options[i].Label + ": " + name
	if action == landActionMerge && !p.Gate {
		done = "You landed " + name
	}
	return flowPlan{Out: flowOutcome{Done: done}, Land: &landAnswerArgs{Request: ev.step.Request, Action: action, Tip: tip}}, nil
}

func planWhy(ev flowEvent, f flowAsked) (flowPlan, error) {
	if ev.option() == askdoc.OpReopen {
		return flowPlan{Out: flowOutcome{Stay: true}, Reopen: true}, f.NoSession
	}
	text, err := ev.text()
	return flowPlan{
		Out:    flowOutcome{Done: "You sent your reason to " + flowName(ev.step)},
		Prompt: &promptArgs{Text: text, question: askWhyPart + ev.step.Request},
	}, cmp.Or(err, f.NoSession)
}

func planRun(ev flowEvent) flowPlan {
	n := *ev.step.Need
	if n.Kind == needStep {
		done := map[string]string{"once": "You allowed once: ", "always": "You always allow: ", "reject": "You rejected: "}[ev.option()] + texts.FirstLine(n.Command)
		args := map[string]any{"id": n.Run, "node": n.Node, "decision": ev.option(), "move": n.Move}
		return flowPlan{Out: flowOutcome{Done: done}, Run: &flowCall{Command: graphCommandPrefix + "approve", Args: args}}
	}
	args := map[string]any{"id": n.Run, "edge": n.Edge, "move": n.Move}
	return flowPlan{Out: flowOutcome{Done: "You continued " + runTitle(n)}, Run: &flowCall{Command: graphCommandPrefix + "continue", Args: args}}
}

func (ev flowEvent) asksAgain() bool {
	return ev.Action == actFlowOption && ev.option() == flowAgainOption || ev.Action == actFlowAnswer && ev.part == "/send/else"
}

func (ev flowEvent) readsDecision() bool {
	return ev.step.Kind == flowGate && (ev.asksAgain() || ev.sendsBack())
}

func planGate(ev flowEvent, f flowAsked) (flowPlan, error) {
	e := *ev.step.Entry
	number := cardNumber(e)
	args := map[string]any{"card": e.ID, "request": ev.step.Request, "verdict": verdictApprove}
	out := flowOutcome{Done: "You approved " + number}
	mark, approves := strings.CutPrefix(ev.option(), verdictApprove)
	switch {
	case ev.Action == actFlowOption && approves:
		shown, rev := agentsapi.CutApproveMark(mark)
		if shown != "" {
			args["shown"] = shown
		}
		if rev > 0 {
			args["noteRev"] = rev
		}
	case ev.asksAgain():
		if f.DecisionErr != nil {
			return flowPlan{}, f.DecisionErr
		}
		asked, err := ev.askedPost(f.Decision)
		if err != nil {
			return flowPlan{}, err
		}
		return flowPlan{Out: flowOutcome{Done: "You asked about " + number, Later: true}, Factory: &flowCall{Command: cmdid.FactoryThreadAsk, Args: asked}}, nil
	case ev.Action == actFlowAnswer:
		text, err := ev.text()
		if err != nil {
			return flowPlan{}, err
		}
		args["notes"] = text
		switch strings.TrimPrefix(ev.part, "/send/") {
		case "ask":
			args["verdict"], out = verdictAsk, flowOutcome{Done: "You asked about " + number, Later: true}
			if args["run"], err = ev.pickedRun(); err != nil {
				return flowPlan{}, err
			}
		case "back":
			if f.DecisionErr != nil {
				return flowPlan{}, f.DecisionErr
			}
			to, err := ev.backStep(f.Decision, f.Pass)
			if err != nil {
				return flowPlan{}, err
			}
			args["verdict"], args["step"], out.Done = verdictSendBack, to.ID, "You sent "+number+" back to "+to.Title
			if f.Pass.Rev > 0 {
				args["noteRev"] = f.Pass.Rev
			}
		default:
			return flowPlan{}, errFlowAnswer
		}
	default:
		return flowPlan{}, errFlowAnswer
	}
	return flowPlan{Out: out, Factory: &flowCall{Command: cmdid.FactoryGateAnswer, Args: args, Closes: !out.Later}}, nil
}

func (ev flowEvent) sendsBack() bool {
	return ev.Action == actFlowAnswer && ev.part == "/send/back"
}

func (ev flowEvent) discusses() bool {
	return ev.step.Kind == flowGate && ev.Action == actFlowAnswer && ev.part == flowDiscussSend
}

func (ev flowEvent) discussArgs(form agentpick.TalkForm) (map[string]any, error) {
	values, err := ev.values()
	if err != nil {
		return nil, err
	}
	pick, about := form.Picked(values)
	return map[string]any{"card": ev.step.Entry.ID, "request": ev.step.Request, "agent": pick.Agent, "model": pick.Model, "effort": pick.Effort, "about": about}, nil
}

func backDraft(d agentsapi.Decision) asking.Draft {
	talk := d.Discuss
	if talk == nil || talk.Rev == 0 {
		return asking.Draft{}
	}
	out := asking.Draft{Note: talk.Note, Rev: talk.Rev}
	out.Step, out.Level = agentsapi.ReturnTo(d.BackSteps, d.Earlier, talk.Next)
	return out
}

func (ev flowEvent) pickedRun() (string, error) {
	values, err := ev.values()
	run, _ := values[ev.lead()+flowRunsNode].(string)
	return run, err
}

func (ev flowEvent) backStep(d agentsapi.Decision, p asking.Pass) (agentsapi.DecisionStep, error) {
	values, err := ev.values()
	if err != nil {
		return agentsapi.DecisionStep{}, err
	}
	to, ok := flowReturns(ev.lead(), d, p).Of(values)
	if !ok {
		return agentsapi.DecisionStep{}, errFlowAnswer
	}
	return to, nil
}

func (ev flowEvent) askedPost(d agentsapi.Decision) (map[string]any, error) {
	i := slices.IndexFunc(d.Talk, func(t agentsapi.DecisionTalk) bool { return t.Ask })
	if i < 0 {
		return nil, errFlowAnswer
	}
	run := d.Talk[i].Again
	if ev.Action == actFlowAnswer {
		var err error
		if run, err = ev.pickedRun(); err != nil {
			return nil, err
		}
	}
	if run == "" {
		return nil, errFlowAnswer
	}
	return map[string]any{"card": ev.step.Entry.ID, "request": ev.step.Request, "post": d.Talk[i].Post, "run": run}, nil
}

func planCap(ev flowEvent) (flowPlan, error) {
	e := *ev.step.Entry
	done, ok := map[string]string{
		"moreRounds": "You gave more rounds to ", "byHand": "You took by hand: ", "toAnalyst": "To the Analyst: ", "wontDo": "Won’t do: ",
	}[ev.option()]
	if !ok {
		return flowPlan{}, errFlowAnswer
	}
	args := map[string]any{"card": e.ID, "request": ev.step.Request, "act": ev.option()}
	return flowPlan{Out: flowOutcome{Done: done + cardNumber(e)}, Factory: &flowCall{Command: cmdid.FactoryBroken, Args: args, Closes: true}}, nil
}

func flowDocPath(ev flowEvent, asked []sdui.DocCard, decided []agentsapi.DecisionDoc) (string, error) {
	index, err := strconv.Atoi(strings.TrimPrefix(ev.part, flowDocNode))
	path := ""
	switch {
	case err != nil || index < 0:
	case ev.step.Kind == flowQuestion && index < len(asked):
		path = asked[index].Path
	case ev.step.Kind != flowQuestion && index < len(decided):
		path = decided[index].Path
	}
	if path == "" {
		return "", asking.ErrStale
	}
	return path, nil
}

func flowWaitCard(part string, waits []agentsapi.DecisionCard) (string, error) {
	i, err := strconv.Atoi(strings.TrimPrefix(part, flowCardNode))
	if err != nil || i < 0 || i >= len(waits) {
		return "", asking.ErrStale
	}
	return waits[i].Card, nil
}

func reviewRefused(ev flowEvent) error {
	switch {
	case ev.id.Client == flowPhone:
		return errFlowMac
	case ev.step.Kind != flowLand && ev.step.Entry == nil:
		return errFlowAnswer
	}
	return nil
}

// flowTarget gives the place of a request. `phone` counts only for what a phone opens in another way, or not at all.
func flowTarget(st flowStep, shown asking.Shown, phone bool) (flowOpening, error) {
	if st.Key == "" {
		st.Session = shown.Session
		if shown.Card != "" && shown.Opens != "" {
			st.Entry = &needEntry{ID: shown.Card}
		}
	}
	switch {
	case st.Entry != nil && st.Entry.Settings != "" && phone:
		return flowOpening{}, errFlowMac
	case st.Entry != nil && st.Entry.Settings != "":
		return flowOpening{Reply: flowReply{Open: flowOpens{Settings: st.Entry.Settings}}}, nil
	case st.opensCard():
		return flowOpening{Card: st.Entry.ID}, nil
	case st.Kind == flowRun:
		return flowOpening{Page: runPrefix + st.Need.Run}, nil
	case st.Kind == flowTrust:
		return flowOpening{Page: gatePrefix + st.Request}, nil
	case st.Session == "":
		return flowOpening{}, asking.ErrStale
	case phone:
		return flowOpening{Reply: agentcall.Open(st.Session, 0)}, nil
	}
	return flowOpening{Session: st.Session}, nil
}

func (st flowStep) opensCard() bool {
	return st.Entry != nil && (st.Session == "" || !slices.Contains([]string{flowPermission, flowAskDoc}, st.Kind))
}

// needCardOf gives the words of a request for its card. The title of the row stands under the question, so the question does not repeat it.
func needCardOf(info sessionInfo) *needCard {
	c := needCard{Question: needWordsUnder(info, ""), Icon: needIcon(info)}
	p := info.PendingSummary
	if p != nil && p.Kind == entryPermission && p.Tool == toolExecute {
		c.Command = p.Text
	}
	switch info.Kind {
	case kindGate:
		c.Since = knownTime(info.UpdatedAt)
	case kindRun:
		c.Who, c.Since = sourceWords[jobGraph], knownTime(info.UpdatedAt)
	case kindCard:
		e := info.entry
		c.Who, c.Since = strings.Join(nonEmpty(e.Reply, e.Wait), sdui.RowSeparator), knownTime(e.Since)
		if e.Question != "" {
			c.Question = e.Question
		}
		if e.Deadline != nil {
			c.Who, c.Deadline = e.Reply, &waitingDeadline{At: *e.Deadline, By: e.DeadlineBy}
		}
		if e.Talk != nil {
			c.Who, c.Since, c.Word = "", knownTime(e.Talk.Since), agentsapi.TalkRowWord
		}
	default:
		c.Who = agentLabel(info.Agent)
		switch {
		case p == nil && info.browserWaits():
			c.Since = knownTime(info.BrowserSince)
		case p != nil && !p.ageless:
			c.Since = knownTime(p.At)
		}
	}
	return &c
}

func needIcon(info sessionInfo) string {
	p := info.PendingSummary
	switch info.Kind {
	case kindGate:
		return needIconOther
	case kindRun:
		if p != nil && p.Kind == entryPermission {
			return needIconStep
		}
		return needIconOther
	case kindCard:
		return entryIcon(info.entry)
	}
	switch {
	case p == nil && info.browserWaits():
		return needIconAllow
	case p == nil, p.Kind == pendingQuestion, p.Kind == pendingAskDoc:
		return flowIconAsk
	case p.Kind == pendingConnect:
		return flowIconRepo
	}
	return needIconAllow
}

func entryIcon(e *needEntry) string {
	switch {
	case e.Talk != nil:
		return agentsapi.TalkIcon
	case agentsapi.NeedTitleFirst(e.Kind):
		return flowIconGate
	case e.Kind == agentsapi.DecideCap:
		return needIconOther
	case e.Closing:
		return agentsapi.CloseIcon
	}
	return flowIconAsk
}

func knownTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// answerEndsWait says if an answer ends the wait of its session at once: a list that is read between the two would show a
// wait with no question. A turn that ends after the answer keeps its wait until the harness closes the request.
func answerEndsWait(busy, held, ending bool) bool { return busy || !held && !ending }
