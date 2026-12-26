package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
)

const (
	actFlowAnswer = "flowAnswer"
	actFlowPick   = "flowPick"
	actFlowOption = "flowOption"
	actFlowReject = "flowReject"
	actFlowLater  = "flowLater"
	actFlowOpen   = "flowOpen"
	actFlowNext   = "flowNext"
	actFlowForm   = "flowForm"
	actFlowDoc    = "flowDoc"
	actFlowReview = "flowReview"
	actFlowView   = "flowReviewView"
	actFlowCard   = "flowCard"
	actFlowRead   = "flowRead"
	actFlowAgain  = "flowAgain"
	actFlowItems  = "flowItems"
	actFlowOther  = "flowOther"
	actFlowBack   = "flowBack"
	actFlowWhole  = "flowWhole"
	actFlowTalk   = "flowTalk"

	flowPageNode   = "/page"
	flowLaterNode  = "/later"
	flowOpenNode   = "/open"
	flowNextNode   = "/next"
	flowCopyNode   = "/copy"
	flowReviewNode = "/review"
	flowViewNode   = "/review/"
	flowReadNode   = "/read"
	flowFormNode   = "/form/"
	flowOptionNode = "/option/"
	flowDocNode    = "/doc/"
	flowCardNode   = "/card/"
	flowTipPart    = "/tip/"
	flowTextNode   = "/text"
	flowStepsNode  = "/steps"
	flowReposNode  = "/repos"
	flowRunsNode   = "/runs"
	flowWholeNode  = "/whole/"
	flowOtherNode  = decideLead + "other/"

	flowTitle      = "Needs you"
	flowItemsTitle = "Open items"
	flowBackWord   = "Back"
	flowCancelKey  = "esc"
	flowLaterKey   = "cmd+opt+l"
	flowOpenKey    = "cmd+opt+o"
	flowSendKey    = "cmd+return"
	flowNextKey    = "return"
	flowPlaceGap   = " · "

	flowShortText  = 120
	flowFormGap    = 12
	flowButtonGap  = 8
	flowNoteLines  = 6
	flowGoneAfter  = 2
	flowCommitsMax = 6
	flowOthersMax  = 2

	flowAskWord     = "Ask"
	flowAgainOption = "again"

	flowFormAsk  = "ask"
	flowFormBack = "back"
	flowFormElse = "else"
	flowFormTalk = "discuss"
	flowFormList = "review"
	flowTalkPart = "agents"

	flowDiscussSend = "/send/" + flowFormTalk
	flowGonePart    = "gone"

	flowIconAsk     = "questionmark.bubble"
	flowIconAllow   = "exclamationmark.circle"
	flowIconGate    = "checkmark.seal"
	flowIconCap     = "exclamationmark.triangle"
	flowIconLand    = "arrow.down.to.line"
	flowIconRepo    = "folder.badge.plus"
	flowIconBrowser = "globe"
	flowIconItems   = "list.bullet"
	flowIconOther   = "person.crop.circle"
	flowIconDone    = "checkmark"
	flowIconLater   = "clock"
	flowIconReview  = "arrow.triangle.branch"
	flowIconSpace   = "folder"

	flowPickedWord = "{n} picked"
	flowReviewWord = "Review changes"
	flowOnMac      = "on your Mac"

	flowNotSent     = "Not sent: %s"
	flowTextKept    = " Your text is still here."
	flowElsewhereIs = "Answered elsewhere: %s"
	flowElsewhereNo = "Answered elsewhere"
	flowClosedWord  = "This request is closed"

	flowTrustQuestion = "%s changed: trust the new version?"
	flowBrowserText   = "The agent waits in its browser window. Take over, do this step there, then click Done."
	flowBrowserPhone  = "This step is on your Mac. The agent waits there in its browser window."
	flowOnlyMac       = "This step is on your Mac."
	flowBrowserLeft   = "%s left, then the agent goes on without you"

	flowAlwaysTitle = "Always allow this command?"
	flowAlwaysText  = "%s\n\nMatching commands will run without asking %s, until you remove the rule from the allow list."
	flowAlwaysPlain = "Always allow?"
)

type flowFacts struct {
	Session    *flowSession
	Branch     string
	Decision   agentsapi.Decision
	Land       landCommitsResult
	Read       bool
	ReadErr    error
	GaveUp     bool
	Graph      string
	Doc        sdui.Node
	DocTitle   string
	DocErr     error
	OpenCard   openCardData
	OpenDraft  openDraft
	Workspaces []otherSpace
	Editors    editorapi.State
	Agents     agentpick.Catalog
}

type flowView struct {
	flowFacts

	id   asking.FlowID
	ws   pluginsdk.Workspace
	pass asking.Pass
	step flowStep
	lead string
	now  time.Time

	head    sdui.DecisionProps
	place   []string
	opens   string
	body    []sdui.Node
	actions []sdui.Node
	submit  string
	needs   []string
	typed   []string
	counter *sdui.FormCounter
	typing  bool
	still   bool
	wrap    func(sdui.Node) sdui.Node
}

func (a *app) flowPage(ctx context.Context, ws pluginsdk.Workspace, client string) (sdui.Node, bool) {
	id := asking.FlowID{Workspace: ws.ID, Client: client}
	if err := a.flows.Load(ctx, a.saved(), id); err != nil {
		return sdui.Empty(err.Error()), true
	}
	p, st, l := a.flowNow(id)
	a.flows.KeepReads(ws.ID)
	a.workspaceState(ws.ID).tick.arm()
	facts := a.flowFacts(ctx, id, p, st, l.infos)
	if p.Current != "" && !p.Gone && st.Key == "" {
		return sdui.Node{}, false
	}
	v := &flowView{flowFacts: facts, id: id, ws: ws, pass: p, step: st, lead: flowNode(p.Page()), now: time.Now()}
	v.page(l.steps, l.items)
	if st.Key != "" && !p.Gone {
		a.flows.Remember(id, st.Key, v.shown())
	}
	return v.node(), true
}

func (a *app) flowFacts(ctx context.Context, id asking.FlowID, p asking.Pass, st flowStep, infos []sessionInfo) flowFacts {
	workspace := id.Workspace
	f := flowFacts{Workspaces: a.flowOthers(workspace), Editors: a.editors.State()}
	if p.Gone {
		st = goneStep(p)
	}
	key := asking.ReadKey{Workspace: workspace, Step: st.Key}
	s := a.session(st.Session)
	if s != nil {
		f.Session = new(s.flowSession(st))
	}
	switch {
	case p.Gone && st.Kind == flowGate:
		key.Part = flowGonePart
		value, _ := a.readFlow(key, func(ctx context.Context) (any, bool, error) {
			d, err := decisionOf(ctx, a.host, workspace, st.Entry.ID, st.Request)
			return d, false, err
		})
		f.Decision, f.Read = value.(agentsapi.Decision)
	case p.Gone:
	case st.Kind == flowGate || st.Kind == flowCap:
		f.Decision, f.Read, f.ReadErr = a.readDecision(workspace, st)
		f.GaveUp = f.Decision.DiffPending && a.flows.GaveUp(key)
		if p.Form == flowFormTalk {
			f.Agents = a.talkCatalog(workspace, st.Key)
		}
	case st.Kind == flowTrust:
		if g := a.gateByID(ctx, st.Request); g != nil {
			f.Graph = g.Graph
		}
	case s == nil:
	case st.Kind == flowLand:
		if _, ok := landPropsOf(f.Session.Rec, st.Request); !ok {
			break
		}
		var value any
		value, f.ReadErr = a.readFlow(key, func(ctx context.Context) (any, bool, error) {
			out, err := a.landCommits(ctx, workspace, st.Request)
			return out, false, err
		})
		f.Land, f.Read = value.(landCommitsResult)
	case st.Kind == flowAskDoc && !f.Session.rejected(st.Request):
		var d *askDocState
		if f.Doc, d, f.DocErr = a.askDocument(ctx, workspace, askNodeID(st.Session, st.Request), infos, false); d != nil {
			f.DocTitle = d.Title
		}
	case st.Kind == flowOpenItems:
		f.OpenCard = s.openCard()
		state := a.sessionState(workspace, st.Session)
		a.withDraft(state, func(d *openDraft) {
			d.prune(f.OpenCard.Items)
			f.OpenDraft = d.clone()
		})
	}
	if s != nil && !p.Gone && st.Entry == nil {
		f.Branch = a.branchOf(ctx, f.Session.Rec)
	}
	return f
}

func goneStep(p asking.Pass) flowStep {
	return flowStep{Key: p.Current, Kind: p.Shown.Kind, Session: p.Shown.Session, Request: p.Shown.Request, Entry: &needEntry{ID: p.Shown.Card}}
}

func (s *session) flowSession(st flowStep) flowSession {
	defer s.lockLoaded()()
	out := flowSession{Rec: s.rec, Prefill: maps.Clone(s.prefills[st.Request])}
	kind := entryPermission
	switch st.Kind {
	case flowQuestion:
		kind = entryElicitation
		_, out.Pending = s.perms[st.Request]
	case flowText:
		out.Reply = s.replyLocked()
	case flowAskDoc:
		if i := slices.IndexFunc(s.askDocs, func(d *askDocState) bool { return d.State == askdoc.Rejected }); i >= 0 {
			out.Rejected = s.askDocs[i].Clone()
		}
	case flowBrowser:
		for _, en := range slices.Backward(s.offers) {
			if en.Offer.Tool == contract.OfferBrowser && en.Offer.waits() {
				out.Offer, out.OfferID = *en.Offer, en.ID
				break
			}
		}
	}
	if i, ok := s.index[key(kind, st.Request)]; ok {
		out.Entry = new(*s.entries[i])
	}
	return out
}

func (v *flowView) page(steps, items []flowStep) {
	p := v.pass
	v.head = sdui.DecisionProps{Key: flowHash(p.Page()), Title: flowTitle, Back: cmp.Or(p.From, flowBackWord), Tone: toneWarning}
	if p.Current == "" {
		v.rest(steps, items)
		return
	}
	v.count(steps, items)
	if p.Gone {
		v.gone()
		return
	}
	v.fill()
}

func (v *flowView) count(steps, items []flowStep) {
	if v.pass.Items {
		v.head.Title, v.head.Count = flowItemsTitle, counted(len(items), "session")+" left"
		return
	}
	if len(steps) > 0 {
		v.head.Count = counted(len(steps), "request") + " left"
	}
}

func (v *flowView) fill() {
	st := v.step
	if st.Entry != nil {
		v.cardPlace(*st.Entry)
	}
	switch st.Kind {
	case flowPermission:
		v.permission()
	case flowQuestion:
		v.question()
	case flowAskDoc:
		v.askDoc()
	case flowConnect:
		v.connect()
	case flowLand:
		v.land()
	case flowText:
		v.textQuestion()
	case flowBrowser:
		v.browser()
	case flowRun:
		v.run()
	case flowTrust:
		v.trust()
	case flowGate, flowCap:
		v.gate()
	case flowOpenItems:
		v.openItems()
	default:
		v.elsewhereOnly()
	}
	if v.Session != nil && st.Entry == nil {
		v.sessionPlace()
	}
	v.head.Later = &sdui.DecisionLink{ID: v.lead + flowLaterNode, Label: "Later", Action: actFlowLater, Key: flowLaterKey}
	if v.id.Client != flowPhone || st.Entry == nil || st.Entry.Settings == "" {
		v.head.Open = &sdui.DecisionLink{ID: v.lead + flowOpenNode, Label: v.openWord(), Action: actFlowOpen, Key: flowOpenKey}
	}
	if v.pass.Err != "" {
		v.head.Error = fmt.Sprintf(flowNotSent, v.pass.Err)
		if (v.typing || len(v.needs) > 0) && !agentsapi.KeepsDraft(v.pass.Err) {
			v.head.Error += flowTextKept
		}
	}
}

func (v *flowView) shown() asking.Shown {
	st := v.step
	shown := asking.Shown{Kind: st.Kind, Session: st.Session, Request: st.Request, Icon: v.head.Icon, Place: strings.Join(v.place, flowPlaceGap), Crumb: cmp.Or(v.head.Crumb, v.head.Heading), Opens: v.opens, Fields: v.textFields()}
	if st.Entry != nil {
		shown.Card = st.Entry.ID
	}
	return shown
}

func (v *flowView) rec() record {
	if v.Session == nil {
		return record{}
	}
	return v.Session.Rec
}

func (v *flowView) reply() string {
	if v.Session == nil {
		return ""
	}
	return v.Session.Reply
}

func (v *flowView) textFields() []string {
	if v.step.Kind == flowQuestion {
		return v.typed
	}
	return []string{v.lead + flowTextNode}
}

func (v *flowView) cardPlace(e needEntry) {
	v.head.Crumb, v.opens = e.Title, opensOf(e)
	v.place = nonEmpty(e.Label)
	if e.Card != nil {
		v.place = nonEmpty(cmp.Or(e.Card.BoardTitle, e.Label), cmp.Or(e.Card.Role, e.Card.StepTitle))
	}
}

func opensOf(e needEntry) string {
	if e.Card == nil && e.Settings == "" {
		return flowJoin
	}
	return flowCard
}

func (v *flowView) sessionPlace() {
	title := cmp.Or(texts.FirstLine(v.Session.Rec.Title), "New session")
	v.place = nonEmpty(v.Branch)
	if v.step.Kind == flowOpenItems {
		v.head.Heading = title
		return
	}
	v.head.Crumb = title
}

func (v *flowView) openWord() string {
	switch {
	case v.step.Entry != nil && v.step.Entry.Settings != "":
		return "Open settings"
	case v.step.Kind == flowRun:
		return "Open run"
	case v.step.Kind == flowTrust:
		return "Open gate"
	case v.step.opensCard():
		return "Open " + opensOf(*v.step.Entry)
	}
	return "Open session"
}

func (v *flowView) node() sdui.Node {
	h := v.head
	h.Typing = v.typing
	if v.id.Client == flowPhone && v.step.Key != "" {
		h.Row = v.step.Row.ID
	}
	place := v.place
	if v.step.Kind == flowOpenItems && !v.pass.Gone {
		if !v.step.Since.IsZero() {
			place = append(place, dayTime(v.step.Since, v.now))
		}
		place = append(place, "no agent waits")
	} else if !v.still && !v.step.Since.IsZero() {
		place = append(place, waitWords(v.now.Sub(v.step.Since)))
	}
	h.Place = strings.Join(nonEmpty(place...), flowPlaceGap)
	n := sdui.Form(v.lead, sdui.Decision(v.lead+flowPageNode, h, sdui.VStack(v.body...), sdui.HStack(v.actions...), v.foot()))
	if v.submit != "" {
		n = sdui.WithAction(n, v.submit)
	}
	if len(v.needs) > 0 {
		n = sdui.WithNeedsAny(n, v.needs)
	}
	if v.counter != nil {
		n = sdui.WithCounter(n, *v.counter)
		if v.counter.Send != "" {
			n = sdui.WithAccordion(n)
		}
	}
	if v.wrap != nil {
		n = v.wrap(n)
	}
	return n
}

func (v *flowView) foot() sdui.Node {
	var row []sdui.Node
	if v.pass.Last != "" && v.pass.Current != "" && !v.pass.Gone {
		row = append(row, sdui.Icon(flowIconDone), sdui.WithLines(sdui.MutedText(v.pass.Last), 1))
	}
	row = append(row, sdui.Spacer())
	if v.pass.Current != "" || len(v.pass.Later) > 0 {
		for _, o := range v.Workspaces[:min(len(v.Workspaces), flowOthersMax)] {
			row = append(row, otherLink(o, fmt.Sprintf("%d waiting in %s", o.Waits, o.Name)))
		}
	}
	return sdui.HStack(row...)
}

func otherLink(o otherSpace, label string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(flowOtherNode+o.Workspace, label, ""), actFlowOther), sdui.VariantGhost)
}

func (v *flowView) rest(steps, items []flowStep) {
	v.still = true
	v.head.Tone = ""
	if n := len(v.pass.Later); n > 0 {
		v.head.Icon, v.head.Heading = flowIconLater, "You put off "+counted(n, "request")
		if v.pass.Items {
			v.head.Heading = "You put off " + counted(n, "session")
		}
		v.body = []sdui.Node{sdui.Text(plural(n, "It still waits for you.", "They still wait for you."))}
		v.actions = []sdui.Node{v.enter(v.button("/again", plural(n, "Review it now", "Review them now"), actFlowAgain, "", sdui.VariantPrimary))}
		return
	}
	v.head.Icon, v.head.Heading = flowIconDone, "Nothing waits for you in "+v.ws.Name
	if v.pass.Answered > 0 {
		v.body = append(v.body, sdui.Text("You answered "+counted(v.pass.Answered, "request")+"."))
	}
	var rows []sdui.Node
	if len(items) > 0 {
		open := 0
		for _, st := range items {
			open += st.Row.OpenCount
		}
		label := counted(open, "open item") + " in " + counted(len(items), "session")
		row := sdui.WithDetail(sdui.WithAction(sdui.Button(v.lead+"/items", label, flowIconItems), actFlowItems), "no agent waits for them")
		rows = append(rows, sdui.WithFill(row))
	}
	for _, o := range v.Workspaces {
		row := sdui.WithDetail(sdui.WithAction(sdui.Button(flowOtherNode+o.Workspace, o.Name, flowIconSpace), actFlowOther), strconv.Itoa(o.Waits)+" waiting")
		rows = append(rows, sdui.WithFill(row))
	}
	if len(rows) > 0 {
		rows[0] = v.enter(rows[0])
	}
	v.body = append(v.body, ruled(rows)...)
}

func (v *flowView) gone() {
	sh := v.pass.Shown
	v.still = true
	v.head.Icon, v.head.Tone, v.head.Crumb, v.place, v.opens = sh.Icon, "", sh.Crumb, nonEmpty(sh.Place), sh.Opens
	v.head.Heading = goneWords(sh, v.flowFacts)
	v.head.Gone = &sdui.DecisionGone{ID: v.lead + flowNextNode, Action: actFlowNext, After: flowGoneAfter, Fields: sh.Fields}
	if sh.Session != "" || sh.Card != "" {
		v.head.Open = &sdui.DecisionLink{ID: v.lead + flowOpenNode, Label: "Open " + cmp.Or(sh.Opens, "session"), Action: actFlowOpen, Key: flowOpenKey}
	}
	v.actions = []sdui.Node{v.enter(v.button(flowNextNode, "Next", actFlowNext, "", sdui.VariantSecondary))}
}

func goneWords(sh asking.Shown, f flowFacts) string {
	answer := ""
	switch sh.Kind {
	case flowPermission, flowQuestion:
		if f.Session == nil || f.Session.Rec.closed() {
			return flowClosedWord
		}
		if f.Session.Entry != nil {
			answer = answeredWords(f.Session.Rec, *f.Session.Entry)
		}
	case flowGate:
		if f.Read && !f.Decision.Decided {
			return flowClosedWord
		}
		answer = strings.Join(nonEmpty(f.Decision.Verdict, f.Decision.DecidedBy), flowPlaceGap)
	}
	if answer == "" {
		return flowElsewhereNo
	}
	return fmt.Sprintf(flowElsewhereIs, answer)
}

func answeredWords(rec record, en entry) string {
	if en.Kind == entryElicitation {
		if en.Response == nil {
			return ""
		}
		return elicitationOutcome(&en)
	}
	if en.Outcome == nil || en.Outcome.Outcome != acp.OutcomeSelected {
		return ""
	}
	for _, o := range permissionContentOf(rec, &en, "").Options {
		if o.ID == en.Outcome.OptionID {
			return strings.TrimSuffix(o.Label, "…")
		}
	}
	return ""
}

func (v *flowView) button(node, label, action, combo, variant string) sdui.Node {
	b := sdui.WithVariant(sdui.WithAction(sdui.Button(v.lead+node, label, ""), action), variant)
	if combo == "" {
		return b
	}
	return sdui.WithShortcut(b, combo)
}

func (v *flowView) enter(b sdui.Node) sdui.Node {
	v.head.Enter = b.ID
	return sdui.WithHint(b, flowNextKey)
}

func (v *flowView) send(label string) sdui.Node {
	return sdui.WithShortcut(sdui.WithVariant(sdui.Button(v.lead+"/send", label, ""), sdui.VariantPrimary), flowSendKey)
}

func (v *flowView) row(node, label, detail, icon, action, combo string) sdui.Node {
	b := sdui.WithFill(sdui.WithAction(sdui.Button(v.lead+node, label, icon), action))
	if detail != "" {
		b = sdui.WithDetail(b, detail)
	}
	if combo == "" {
		return b
	}
	return sdui.WithShortcut(b, combo)
}

func (v *flowView) review(diff string, list *agentsapi.ReviewList) []sdui.Node {
	word, _, ok := v.Editors.ReviewLabel(flowReviewWord)
	if !ok {
		return nil
	}
	if list != nil && v.id.Client != flowPhone {
		word = flowReviewWord
	}
	if v.id.Client != flowPhone {
		return []sdui.Node{v.row(flowReviewNode, word, diff, flowIconReview, actFlowReview, "r")}
	}
	return []sdui.Node{sdui.WithDisabled(v.row(flowReviewNode, word, strings.Join(nonEmpty(diff, flowOnMac), flowPlaceGap), flowIconReview, actFlowReview, ""))}
}

func (v *flowView) reviews(diff string, list *agentsapi.ReviewList) []sdui.Node {
	row := v.review(diff, list)
	if len(row) == 0 || list == nil || v.id.Client == flowPhone || v.pass.Form != flowFormList {
		return row
	}
	v.head.Cancel = &sdui.DecisionLink{ID: v.lead + flowFormNode, Label: agentsapi.LabelHideReviews, Action: actFlowForm}
	views := make([]sdui.Node, 0, len(list.Rows))
	for _, r := range list.Rows {
		view := v.row(flowViewNode+r.View, r.Name, r.Detail, r.Icon, actFlowView, "")
		if r.Picked {
			view = v.enter(view)
		}
		views = append(views, view)
	}
	nodes := append(row, sdui.WithInset(sdui.WithGap(sdui.VStack(views...), 0), sdui.InsetIcon))
	for _, line := range nonEmpty(list.Outside, list.Foot) {
		nodes = append(nodes, sdui.WithInset(sdui.VStack(sdui.MutedText(line)), sdui.InsetIcon))
	}
	return []sdui.Node{sdui.WithGap(sdui.VStack(nodes...), 0)}
}

func ruled(rows []sdui.Node) []sdui.Node {
	if len(rows) == 0 {
		return nil
	}
	out := []sdui.Node{sdui.Divider()}
	for _, row := range rows {
		out = append(out, row, sdui.Divider())
	}
	return []sdui.Node{sdui.WithGap(sdui.VStack(out...), 0)}
}

func (v *flowView) options(options []sdui.PermissionOption, confirm string) {
	n := 0
	for _, o := range options {
		if o.Menu {
			continue
		}
		n++
		variant := sdui.VariantSecondary
		switch {
		case strings.HasPrefix(o.Kind, rejectPrefix) && v.step.Kind == flowPermission:
			variant = sdui.VariantDanger
		case n == 1:
			variant = sdui.VariantPrimary
		}
		b := v.button(flowOptionNode+o.ID, o.Label, actFlowOption, "opt+"+strconv.Itoa(n), variant)
		switch {
		case o.ConfirmTitle != "":
			b = sdui.WithConfirmMessage(b, o.ConfirmTitle, o.ConfirmText)
		case o.Kind == "allow_always" && o.Rule != "":
			where := cmp.Or(o.Scope, "in "+o.Workspace)
			b = sdui.WithConfirmMessage(b, flowAlwaysTitle, fmt.Sprintf(flowAlwaysText, o.Rule, where))
		case o.Kind == "allow_always":
			b = sdui.WithConfirmMessage(b, flowAlwaysPlain, o.Label)
		case strings.HasPrefix(o.Kind, rejectPrefix) && confirm != "":
			b = sdui.WithConfirm(b, confirm)
		}
		v.actions = append(v.actions, b)
	}
}

func (v *flowView) permission() {
	if v.Session == nil || v.Session.Entry == nil {
		v.elsewhereOnly()
		return
	}
	c := permissionContentOf(v.Session.Rec, v.Session.Entry, v.ws.Name)
	v.head.Icon, v.head.Heading = flowIconAllow, c.Title
	switch {
	case c.Command != "":
		v.body = append(v.body, sdui.BlockText(c.Command))
	case c.Title != c.Text:
		v.body = append(v.body, sdui.Text(c.Text))
	}
	if c.Caption != "" {
		v.body = append(v.body, sdui.Text(c.Caption))
	}
	v.options(c.Options, "")
}

func (v *flowView) question() {
	if v.Session == nil || v.Session.Entry == nil || v.Session.Entry.Elicitation == nil {
		v.elsewhereOnly()
		return
	}
	el := *v.Session.Entry.Elicitation
	v.head.Icon = flowIconAsk
	if el.Mode == acp.ElicitationURL {
		v.head.Heading = shortOr(el.Message, "Sign in in the browser?")
		v.body = nonEmptyText(longOnly(el.Message), el.URL)
		v.actions = []sdui.Node{
			v.button(flowOptionNode+acp.ElicitationAccept, "Open in browser", actFlowOption, "opt+1", sdui.VariantPrimary),
			v.button(flowOptionNode+acp.ElicitationDecline, "Decline", actFlowOption, "opt+2", sdui.VariantSecondary),
		}
		if v.id.Client == flowPhone {
			v.body, v.actions = append(v.body, sdui.Text(flowOnlyMac)), v.actions[1:]
		}
		return
	}
	fields := el.asked()
	v.submit, v.needs = actFlowAnswer, fieldIDs(v.lead, el.Fields)
	message := agentsapi.AskLead(el.Message, fieldsAsk(fields))
	single := len(fields) == 1 && isChoice(fields[0])
	switch {
	case len(fields) > 1:
		v.head.Heading = counted(len(fields), "question")
	case single:
		ask := cmp.Or(fields[0].Description, fields[0].label())
		v.head.Heading = cmp.Or(fields[0].Title, shortOr(ask, agentsapi.AskHeading))
		if message == ask {
			message = ""
		}
	default:
		v.head.Heading = shortOr(message, agentsapi.AskHeading)
		message = longOnly(message)
	}
	if message != "" && message != v.head.Heading {
		v.body = append(v.body, sdui.Text(message))
	}
	for i, d := range v.Session.docs() {
		v.body = append(v.body, ruled([]sdui.Node{v.row(flowDocNode+strconv.Itoa(i), d.Title, "", docIcon(d.Kind), actFlowDoc, docKey(i))})...)
	}
	number := 0
	var rows []sdui.Node
	for i, f := range el.Fields {
		if isCustom(el.Fields, f) {
			v.typed = append(v.typed, fieldNode(v.lead, i))
			continue
		}
		fid := fieldNode(v.lead, i)
		if !isChoice(f) {
			v.typed = append(v.typed, fid)
			v.typing = true
			rows = append(rows, fieldRow(fid, f))
			continue
		}
		number++
		p := choiceProps(f, otherField(v.lead, el.Fields, f), true)
		if pf, ok := v.Session.Prefill[i]; ok {
			markPrefill(&p, pf)
		}
		if single {
			p.Title = ""
			if p.Text == v.head.Heading {
				p.Text = ""
			}
		} else {
			p.Number, p.Open, p.Change = number, number == 1, agentsapi.AskChange
		}
		c := sdui.Choice(fid, p)
		if single && f.Type == fieldChoice {
			c = sdui.WithAction(c, actFlowPick)
		}
		rows = append(rows, c)
	}
	v.body = append(v.body, sdui.WithGap(sdui.VStack(rows...), 0))
	send := v.send(formLabels.Send)
	switch {
	case single && fields[0].Type == fieldChoice:
		other := otherField(v.lead, el.Fields, fields[0])
		if other == nil {
			return
		}
		send = sdui.WithShowsWith(send, other.ID)
	case single:
		v.counter = &sdui.FormCounter{Fields: v.needs, Picked: flowPickedWord}
	case len(fields) > 1:
		v.counter = &sdui.FormCounter{Fields: v.questionIDs(el.Fields), Send: agentsapi.AskSendSome}
	}
	v.actions = []sdui.Node{send}
}

func (v *flowView) questionIDs(fields []elicitField) []string {
	var ids []string
	for i, f := range fields {
		if !isCustom(fields, f) {
			ids = append(ids, fieldNode(v.lead, i))
		}
	}
	return ids
}

func (v *flowView) askDoc() {
	if v.Session != nil && v.Session.rejected(v.step.Request) {
		v.askWhy(v.Session.Rejected, v.Session.Rec)
		return
	}
	if v.DocErr != nil {
		v.body = []sdui.Node{sdui.Text(v.DocErr.Error())}
		return
	}
	v.head.Icon, v.head.Fill, v.typing = flowIconAsk, true, true
	if v.head.Crumb == "" {
		v.head.Crumb = v.DocTitle
	}
	if v.id.Client == flowPhone {
		v.head.AskDoc = &sdui.DecisionAskDoc{ID: v.Doc.ID, Session: v.step.Session, Request: v.step.Request}
		return
	}
	v.body = []sdui.Node{v.Doc}
}

func (v *flowView) askWhy(d *askDocState, rec record) {
	v.head.Icon, v.head.Heading = flowIconAsk, "Why not this approach?"
	if v.head.Crumb == "" {
		v.head.Crumb = d.Title
	}
	v.body = []sdui.Node{sdui.Text("Your answers were not sent. " + agentLabel(rec.Agent) + " waits for your reason.")}
	v.typing, v.submit = true, actFlowAnswer
	v.needs = []string{v.lead + flowTextNode}
	reopen := v.button(flowOptionNode+askdoc.OpReopen, askReopenWord, actFlowOption, "", sdui.VariantSecondary)
	v.actions = []sdui.Node{flowForm(v.field(formLabels.Answer), sdui.WithGap(sdui.HStack(v.send(formLabels.Send), reopen), flowButtonGap))}
}

func (v *flowView) connect() {
	rec := v.rec()
	i := slices.IndexFunc(rec.ConnectRequests, func(r connectRequest) bool { return r.ID == v.step.Request })
	if i < 0 {
		v.elsewhereOnly()
		return
	}
	req := rec.ConnectRequests[i]
	repos := req.pending()
	p := connectProps(screen{View: transcriptView{Session: rec}, Workspace: v.ws.Name, Folders: v.ws, Now: v.now}, req, repos)
	v.head.Icon, v.head.Heading = flowIconRepo, p.Title
	v.body = nonEmptyText(p.Caption)
	if len(repos) == 1 {
		row := p.Repos[0]
		v.body = append(v.body, sdui.StrongText(row.Name), sdui.MutedText(strings.Join(nonEmpty(row.Path, row.State), flowPlaceGap)))
		v.body = append(v.body, nonEmptyText(row.Reason, row.Brings, row.LandsBy)...)
		for _, e := range p.Effects {
			v.body = append(v.body, sdui.MutedText(e.Text))
		}
	} else {
		c := sdui.ChoiceProps{Style: "check"}
		for i, row := range p.Repos {
			c.Options = append(c.Options, sdui.ChoiceOption{Value: row.Key, Label: row.Name, Description: strings.Join(nonEmpty(row.Reason, row.Path, row.State), flowPlaceGap), On: true, Shortcut: pickKey(i)})
		}
		v.body = append(v.body, sdui.Choice(v.lead+flowReposNode, c))
		v.body = append(v.body, nonEmptyText(p.Effect, p.Hint)...)
	}
	v.body = append(v.body, nonEmptyText(p.Declined)...)
	v.submit = actFlowAnswer
	connect, skip := v.send(p.Connect), v.button("/skip/"+req.seen(), "Don't connect", actFlowReject, "", sdui.VariantSecondary)
	connect.ID = v.lead + "/send/" + req.seen()
	if len(repos) == 1 {
		connect, skip = sdui.WithShortcut(connect, "opt+1"), sdui.WithShortcut(skip, "opt+2")
	}
	v.actions = []sdui.Node{sdui.WithForm(sdui.WithAction(connect, actFlowAnswer)), skip}
}

func (v *flowView) land() {
	rec := v.rec()
	p, ok := landPropsOf(rec, v.step.Request)
	if !ok {
		v.elsewhereOnly()
		return
	}
	p = withReviewTool(p, v.Editors)
	v.head.Icon, v.head.Heading = flowIconLand, p.Title
	if p.Question != "" {
		v.head.Heading = p.Question
		v.body = append(v.body, sdui.Text(p.Title))
	}
	read, ready := v.Land, v.Read
	detail := p.Detail
	if ready {
		detail = cmp.Or(read.Detail, p.Detail)
	}
	v.body = append(v.body, nonEmptyText(p.Caption, detail)...)
	if ready {
		v.body = append(v.body, commitLines(read)...)
	}
	v.body = append(v.body, nonEmptyText(p.Rule, p.Hint)...)
	if slices.ContainsFunc(p.Options, func(o sdui.PermissionOption) bool { return o.ID == landActionReview }) {
		v.body = append(v.body, ruled(v.review("", nil))...)
	}
	if v.ReadErr != nil && !ready {
		v.readFailed("Couldn't read the commits.")
	}
	v.options(slices.DeleteFunc(slices.Clone(p.Options), func(o sdui.PermissionOption) bool { return o.ID == landActionReview }), p.Confirm)
	for i, b := range v.actions {
		if b.ID != v.lead+flowOptionNode+landActionMerge {
			continue
		}
		if !ready {
			v.actions[i] = sdui.WithDisabled(b)
			continue
		}
		v.actions[i].ID += flowTipPart + read.Tip
	}
}

func commitLines(read landCommitsResult) []sdui.Node {
	var out []sdui.Node
	for _, c := range read.Commits[:min(len(read.Commits), flowCommitsMax)] {
		out = append(out, sdui.WithLines(sdui.MutedText(c.Title), 1))
	}
	if more := read.More + len(read.Commits) - len(out); more > 0 && len(out) > 0 {
		out = append(out, sdui.MutedText(counted(more, "more commit")))
	}
	if len(out) == 0 {
		return nil
	}
	return []sdui.Node{sdui.WithGap(sdui.VStack(out...), 2)}
}

func (v *flowView) readFailed(text string) {
	v.body = append(v.body, sdui.HStack(sdui.WithTone(sdui.Text(text), toneDanger), v.button(flowReadNode, "Try again", actFlowRead, "", sdui.VariantSecondary)))
}

func (v *flowView) textQuestion() {
	rec := v.rec()
	v.head.Icon = flowIconAsk
	v.head.Heading = shortOr(rec.Question, agentLabel(rec.Agent)+" asks you")
	if text := strings.TrimSpace(v.reply()); text != "" && text != v.head.Heading {
		v.body = []sdui.Node{sdui.Markdown(text)}
	} else if longOnly(rec.Question) != "" {
		v.body = []sdui.Node{sdui.Text(rec.Question)}
	}
	v.typing, v.submit = true, actFlowAnswer
	v.needs = []string{v.lead + flowTextNode}
	v.actions = []sdui.Node{flowForm(v.field(formLabels.Answer), v.send(formLabels.Send))}
}

func (v *flowView) field(placeholder string) sdui.Node {
	return sdui.WithLines(sdui.TextField(v.lead+flowTextNode, "", placeholder), flowNoteLines)
}

func (v *flowView) browser() {
	var card offerCard
	if v.Session != nil {
		card = v.Session.Offer
	}
	v.head.Icon, v.head.Heading = flowIconBrowser, cmp.Or(card.Label, "The agent waits in its browser")
	if v.id.Client == flowPhone {
		v.browserLeft(card)
		v.body = nonEmptyText(card.Detail, flowBrowserPhone)
		return
	}
	if card.State == offerTaken {
		v.body = nonEmptyText(card.Detail, handoffTaken+": "+handoffTakenDetail+".")
		return
	}
	v.browserLeft(card)
	v.body = nonEmptyText(card.Detail, flowBrowserText)
	v.actions = []sdui.Node{v.button(flowOptionNode+"take", "Take over", actFlowOption, "opt+1", sdui.VariantPrimary)}
}

func (v *flowView) browserLeft(card offerCard) {
	if left := card.Until.Sub(v.now); card.State == offerOffered && left > 0 {
		v.head.Notice = fmt.Sprintf(flowBrowserLeft, spanText(left))
	}
}

func (v *flowView) run() {
	n := v.step.Need
	v.head.Icon, v.head.Crumb = flowIconAllow, runTitle(*n)
	v.place = nonEmpty("Graphs", n.Role)
	if n.Kind != needStep {
		v.head.Heading = "One more round?"
		v.body = nonEmptyText(n.Text)
		v.actions = []sdui.Node{v.button(flowOptionNode+"continue", "Continue", actFlowOption, "opt+1", sdui.VariantPrimary)}
		return
	}
	v.head.Heading = permTitles[toolExecute]
	v.body = []sdui.Node{sdui.BlockText(n.Command)}
	options := []sdui.PermissionOption{{ID: "once", Label: optionLabels["allow_once"], Kind: "allow_once"}}
	if n.Rule != "" {
		options = append(options, sdui.PermissionOption{ID: "always", Label: optionLabels["allow_always"], Kind: "allow_always", Rule: n.Rule, Scope: n.Scope})
	}
	v.options(append(options, sdui.PermissionOption{ID: "reject", Label: optionLabels["reject_once"], Kind: "reject_once"}), "")
}

func runTitle(n runNeed) string {
	if n.Number > 0 {
		return n.Title + " #" + strconv.Itoa(n.Number)
	}
	return n.Title
}

func (v *flowView) trust() {
	graph := cmp.Or(v.Graph, "The graph")
	v.head.Icon, v.head.Heading = flowIconGate, fmt.Sprintf(flowTrustQuestion, graph)
	v.place = nonEmpty("Land gates", v.step.Row.Title)
	v.body = []sdui.Node{sdui.Text(heldTrustText(v.step.Row.gatePoint))}
	v.actions = []sdui.Node{v.button(flowOptionNode+"open", "Review graph changes", actFlowOpen, "opt+1", sdui.VariantPrimary)}
}

func heldTrustText(point string) string {
	if point == gatePointTurn || point == gatePointTool {
		return trustText(point)
	}
	return gateTrustNothing
}

func (v *flowView) gate() {
	v.head.Icon = flowIconGate
	e := *v.step.Entry
	d := v.Decision
	if !v.Read {
		v.head.Heading = flowGateWords(e)
		if v.ReadErr != nil {
			v.readFailed(flowReadFailed)
		}
		return
	}
	wait := e.Wait
	if d.Timed || d.Paused {
		v.head.Notice, wait = e.Wait, ""
	}
	if e.Card != nil {
		v.place = nonEmpty(cmp.Or(e.Card.BoardTitle, e.Label), cmp.Or(d.Who, e.Card.StepTitle), wait)
	}
	switch {
	case v.step.Kind == flowCap:
		v.head.Icon = flowIconCap
		v.head.Heading = fmt.Sprintf("%s sent it back %s. What next?", cmp.Or(d.Who, d.Step), counted(d.Rounds, "time"))
	case d.Kind == agentsapi.DecideGivenBack:
		v.head.Heading = "Keep the card at “" + d.Next + "”?"
	case d.End != nil && d.End.Heading != "":
		v.head.Heading = d.End.Heading
	case d.Into != "":
		v.head.Heading = "Merge into " + d.Into + "?"
	case d.Next != "":
		v.head.Heading = "Move to “" + d.Next + "”?"
	default:
		v.head.Heading = flowGateWords(e)
	}
	v.body = append(v.body, nonEmptyText(d.Why)...)
	if d.End != nil {
		for _, l := range d.End.Lines {
			line := sdui.MutedText(l.Text)
			if l.Tone != "" {
				line = sdui.WithTone(sdui.Text(l.Text), l.Tone)
			}
			v.body = append(v.body, line)
		}
	}
	v.body = append(append(v.body, v.discussion(d, e)...), v.talk(d.Talk)...)
	var rows []sdui.Node
	for i, doc := range d.Docs {
		rows = append(rows, v.row(flowDocNode+strconv.Itoa(i), doc.Title, doc.Rel, askDocIcon, actFlowDoc, docKey(i)))
	}
	if d.Review {
		diff := d.Diff
		if d.DiffPending {
			diff = "reading the diff…"
			if v.GaveUp {
				diff = "Diff isn't ready"
			}
		}
		rows = append(rows, v.reviews(diff, d.Reviews)...)
	}
	v.body = append(v.body, ruled(rows)...)
	v.body = append(v.body, nonEmptyText(d.Note)...)
	if d.Summary != "" {
		v.body = append(v.body, sdui.MutedText(d.SummaryBy), sdui.Markdown(d.Summary))
	}
	if len(d.Waits) > 0 {
		cards := make([]sdui.Node, 0, len(d.Waits))
		for i, c := range d.Waits {
			cards = append(cards, v.row(flowCardNode+strconv.Itoa(i), c.Title, c.Text, c.Icon, actFlowCard, ""))
		}
		v.body = append(append(v.body, sdui.MutedText("Waits for")), ruled(cards)...)
	}
	v.gateActions(d, e)
}

func flowGateWords(e needEntry) string {
	step := e.Text
	if e.Card != nil {
		step = cmp.Or(e.Card.StepTitle, e.Card.Step)
	}
	return "Approve “" + step + "”?"
}

func cardNumber(e needEntry) string {
	if e.Card == nil {
		return e.Title
	}
	return cmp.Or(e.Card.Ref(), e.Title)
}

func (v *flowView) gateActions(d agentsapi.Decision, e needEntry) {
	switch {
	case v.step.Kind == flowCap:
		v.capActions(d)
	case v.pass.Form == flowFormAsk:
		v.ask(d)
	case v.pass.Form == flowFormElse && len(d.AskRuns) > 0:
		ask := v.formButton("else", flowAskWord, flowSendKey, sdui.VariantPrimary)
		v.actions = []sdui.Node{flowForm(agentsapi.AskTitle(flowAskedAgain(d.Talk)), agentsapi.RunChoice(v.lead+flowRunsNode, d.AskRuns), flowSends(ask, v.cancel()))}
	case v.pass.Form == flowFormBack && len(d.BackSteps) > 0:
		v.sendBack(d)
	case v.pass.Form == flowFormTalk && d.Discuss != nil && d.Discuss.Can:
		v.discuss(d, e)
	default:
		label, shown, rev := "Approve "+cardNumber(e), "", 0
		if d.End != nil {
			label, shown = cmp.Or(d.End.Approve, label), d.End.Shown
		}
		talk := cmp.Or(d.Discuss, &agentsapi.DecisionDiscuss{})
		rev = talk.Rev
		option := flowOptionNode + verdictApprove + agentsapi.ApproveMark(shown, rev)
		if talk.Open {
			open := v.button("/talk", agentsapi.LabelTalk, actFlowTalk, agentsapi.DiscussKey, sdui.VariantPrimary)
			open.Props["icon"] = agentsapi.TalkIcon
			v.actions = []sdui.Node{open, v.button(option, label, actFlowOption, "a", sdui.VariantSecondary)}
		} else {
			approve := v.button(option, label, actFlowOption, "a", sdui.VariantPrimary)
			approve.Props["icon"] = flowIconDone
			v.actions = []sdui.Node{approve}
		}
		if talk.Can {
			v.actions = append(v.actions, v.button(flowFormNode+flowFormTalk, agentsapi.LabelDiscuss, actFlowForm, agentsapi.DiscussKey, sdui.VariantSecondary))
		}
		v.actions = append(v.actions, v.button(flowFormNode+flowFormAsk, agentsapi.LabelAsk, actFlowForm, "q", sdui.VariantSecondary))
		if len(d.BackSteps) > 0 {
			v.actions = append(v.actions, v.button(flowFormNode+flowFormBack, agentsapi.SendBack, actFlowForm, "b", sdui.VariantSecondary))
		}
	}
}

func flowAskedAgain(talk []agentsapi.DecisionTalk) string {
	i := max(0, slices.IndexFunc(talk, func(t agentsapi.DecisionTalk) bool { return t.Ask }))
	return talk[i].Again
}

func (v *flowView) ask(d agentsapi.Decision) {
	v.typing, v.needs = true, []string{v.lead + flowTextNode}
	v.actions = []sdui.Node{flowForm(append(d.Ask.Rows(v.lead+flowRunsNode, ""), v.field(d.Ask.Hint), flowSends(v.formButton("ask", flowAskWord, flowSendKey, sdui.VariantPrimary), v.cancel()))...)}
}

func (v *flowView) sendBack(d agentsapi.Decision) {
	v.typing, v.needs = true, []string{v.lead + flowTextNode}
	list, _ := flowReturns(v.lead, d, v.pass).Node()
	rows := append([]sdui.Node{sdui.StrongText(agentsapi.SendBackTo), list}, agentsapi.NoteField(v.field(""), v.pass.Note)...)
	v.actions = []sdui.Node{flowForm(append(rows, flowSends(v.formButton("back", agentsapi.SendBack, flowSendKey, sdui.VariantPrimary), v.cancel()))...)}
}

func flowReturns(lead string, d agentsapi.Decision, p asking.Pass) agentsapi.ReturnList {
	return agentsapi.ReturnList{ID: lead + flowStepsNode, Places: d.BackSteps, Earlier: d.Earlier, Level: p.More, Picked: p.Back, Action: actFlowBack}
}

func (v *flowView) talk(talk []agentsapi.DecisionTalk) []sdui.Node {
	if len(talk) == 0 {
		return nil
	}
	return []sdui.Node{agentsapi.TalkBlock(talk, agentsapi.TalkLook{
		Narrow: v.id.Client == flowPhone,
		Whole:  v.pass.Whole,
		At:     func(at time.Time) string { return strings.TrimPrefix(dayTime(at, v.now), dayToday+", ") },
		All: func(i int) sdui.Node {
			return v.button(flowWholeNode+strconv.Itoa(i), "Show all", actFlowWhole, "", sdui.VariantGhost)
		},
		Ask: func(string) agentsapi.AskLook {
			return agentsapi.AskLook{
				Again: agentsapi.AskButton{ID: v.lead + flowOptionNode + flowAgainOption, Action: actFlowOption},
				Other: agentsapi.AskButton{ID: v.lead + flowFormNode + flowFormElse, Action: actFlowForm},
				Key:   sdui.WithShortcut,
			}
		},
	})}
}

func (v *flowView) formButton(what, label, combo, variant string) sdui.Node {
	return sdui.WithForm(v.button("/send/"+what, label, actFlowAnswer, combo, variant))
}

func (v *flowView) cancel() sdui.Node {
	v.head.Cancel = &sdui.DecisionLink{ID: v.lead + flowFormNode, Label: "Cancel", Action: actFlowForm}
	return sdui.WithHint(v.button(flowFormNode, "Cancel", actFlowForm, "", sdui.VariantGhost), flowCancelKey)
}

func flowForm(rows ...sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.VStack(rows...), flowFormGap)
}

func flowSends(buttons ...sdui.Node) sdui.Node {
	last := len(buttons) - 1
	return sdui.WithAlign(sdui.WithGap(sdui.HStack(append(buttons[:last:last], sdui.Spacer(), buttons[last])...), flowFormGap), "top")
}

var capWords = map[string]string{"moreRounds": "More rounds", "byHand": "Take it by hand", "toAnalyst": "To the Analyst", "wontDo": "Won’t do"}

func (v *flowView) capActions(d agentsapi.Decision) {
	n := 0
	for _, act := range d.Choices {
		combo, variant := "w", sdui.VariantGhost
		if act != "wontDo" {
			n++
			combo, variant = "opt+"+strconv.Itoa(n), sdui.VariantSecondary
		}
		if n == 1 && act != "wontDo" {
			variant = sdui.VariantPrimary
		}
		v.actions = append(v.actions, v.button(flowOptionNode+act, cmp.Or(capWords[act], act), actFlowOption, combo, variant))
	}
}

func (v *flowView) elsewhereOnly() {
	v.head.Icon = flowIconOther
	st := v.step
	text := st.Row.RowDetail
	v.head.Heading = "This waits for you"
	if st.Entry == nil && st.Row.PendingSummary != nil && st.Row.PendingSummary.Text != "" {
		v.head.Heading = st.Row.PendingSummary.Text
	}
	if st.Entry != nil {
		v.head.Icon, text = flowIconAsk, cardWords(st.Entry.Text)
		if v.opens == flowJoin {
			v.head.Heading, v.head.Crumb = v.head.Crumb, ""
		} else if short := shortOr(text, ""); short != "" {
			v.head.Heading, text = upperFirst(short), ""
		}
	}
	v.body = nonEmptyText(text)
	if st.Entry != nil && st.Entry.Settings != "" && v.id.Client == flowPhone {
		v.body = append(v.body, sdui.Text(flowOnlyMac))
		return
	}
	v.actions = []sdui.Node{v.button(flowOptionNode+"open", v.openWord(), actFlowOpen, "opt+1", sdui.VariantPrimary)}
}

func (v *flowView) openItems() {
	sid, data, draft := v.step.Session, v.OpenCard, v.OpenDraft
	v.head.Icon, v.head.Tone = flowIconItems, ""
	rows := openRows(sid, data, draft, draft.current(data.Items))
	for i := range rows {
		rows[i].Props["change"] = agentsapi.AskChange
	}
	v.body = []sdui.Node{sdui.WithGap(sdui.VStack(rows...), 0)}
	picked, all := draft.args(sid, data.Items).picked(), len(data.Items)
	id := openFormNode(sid)
	send := sdui.WithHint(sdui.WithVariant(sdui.WithForm(sdui.WithAction(sdui.Button(id+"/send", "Send "+counted(picked, "answer"), ""), actOpenSend)), sdui.VariantPrimary), flowSendKey)
	if picked == 0 {
		send.Props["label"] = "Send answers"
		send = sdui.WithDisabled(send)
	}
	toBacklog, toAll := "To backlog", "No"
	if all > 1 {
		toBacklog, toAll = fmt.Sprintf("All %d to backlog", all), fmt.Sprintf("No to all %d", all)
	}
	backlog := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/backlog", toBacklog, ""), actOpenBacklog), sdui.VariantGhost), openBacklogKey)
	no := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/no", toAll, ""), actOpenNoAll), sdui.VariantGhost), "shift+delete")
	keys := slices.DeleteFunc(slices.Clone(openSessionKeys), func(k string) bool { return k == openAsideKey || data.Night && k == openBacklogKey })
	v.actions = []sdui.Node{send, backlog, no}
	if data.Night {
		v.actions = []sdui.Node{send, no}
	}
	v.wrap = func(form sdui.Node) sdui.Node {
		form.ID = id
		form = sdui.WithAccordion(sdui.WithAction(sdui.WithAutosave(form), actOpenDraft))
		return sdui.WithPaneFocus(sdui.WithAction(sdui.Keys(openKeysID(sid), keys, form), actOpenKey))
	}
}

func docKey(i int) string {
	switch {
	case i == 0:
		return "v"
	case i < maxOptionShortcut:
		return strconv.Itoa(i + 1)
	}
	return ""
}

func pickKey(i int) string {
	return optionKey(true, i)
}

func shortOr(text, long string) string {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > flowShortText || strings.Contains(text, "\n") {
		return long
	}
	return text
}

func longOnly(text string) string {
	if shortOr(text, "") != "" {
		return ""
	}
	return strings.TrimSpace(text)
}

func nonEmptyText(texts ...string) []sdui.Node {
	var out []sdui.Node
	for _, text := range texts {
		if text != "" {
			out = append(out, sdui.Text(text))
		}
	}
	return out
}

func waitWords(d time.Duration) string {
	return "waits " + spanText(d)
}

func spanText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under 1 min"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h"
	}
	return counted(int(d/(24*time.Hour)), "day")
}

func dayTime(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	day := t.Format("Jan 2")
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		day = dayToday
	}
	return day + ", " + t.Format(clockForm)
}

func upperFirst(text string) string {
	if text == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(text)
	return strings.ToUpper(string(r)) + text[size:]
}
