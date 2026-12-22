package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
)

const (
	pickSession      = "Start an agent session with + New"
	homePickTitle    = "Start a session about anything"
	pickIcon         = "sparkles"
	setupIcon        = "exclamationmark.circle"
	signInIcon       = "key"
	setupButtonGap   = 8
	homePickText     = "Agents in Home can read every workspace's backlog, sessions and wiki, and never change them. Try \"What waits for me today?\""
	newSessionNode   = "main/new"
	newSessionText   = "New session"
	starterPrefix    = "starter/"
	starterNote      = "It sees the file and selection you're on. Ask anything, or start from one of these."
	commandRunes     = 300
	waitingBadge     = "waiting for you"
	installingNote   = "Installing %s adapter…"
	signInFailedWord = "Sign-in failed"
	queuedNote       = "Queued, sent when the turn ends"
	heldNote         = "Queued, not sent"
	afterToolNote    = "After the tool call"
	queuePrefix      = "queue/"

	advisorHelp = "Advisor model for new sessions in this worktree"
	finishHelp  = "What the agent does once the task is done"
	afkLabel    = "AFK"
	afkHelp     = "Away mode: the agent works without asking you and reports when done; child sessions follow it"
)

var (
	advisorChoices = []advisorChoice{
		{label: "Default"},
		{value: "fable", label: "Fable"},
		{value: "opus", label: "Opus"},
		{value: "sonnet", label: "Sonnet"},
	}
	toggleOptions = []sdui.Option{{Value: "true", Label: "On"}, {Value: "false", Label: "Off"}}
	finishChoices = []advisorChoice{
		{value: finishAsk, label: "Ask"},
		{value: finishMerge, label: "Merge to main"},
	}
)

type screen struct {
	View         transcriptView
	Chips        []contextChip
	HandoffLimit int
	Workspace    string
	Pending      map[string]bool
	OnCard       string
	WindowFirst  string
	RestoreNote  string
	Anchor       string
	AnchorRev    int
	Expanded     map[string]bool
	Repos        reposScreenData
	Attachments  []pendingAttachment
	Queue        []queuedPrompt
	Sending      *entry
	Composer     string
	Steers       bool
	NeedsAuth    bool
	SignInLabel  string
	Browsing     bool
	SignInFailed string
	Continue     bool
	Continued    *handoffNext
	Chain        []chainEntry
	SignIn       string
	NodeProblem  string
	Installing   bool
	EditorReview string
	Advisor      string
	Branch       string
	Parent       string
	Below        []record
	Crumb        *repoCrumb
	Place        *sdui.HeaderBadge
	Folders      pluginsdk.Workspace
	Children     string
	Row          sessionRow
	Share        map[string]float64
	WeekResets   int64
	QueueLine    string
	Linked       bool
	Defaults     sessionDefaults
	Now          time.Time
	FromTitles   map[string]string
	Context      *contextScreen
	Code         *codePanel
	Review       *reviewProgress
	ReviewStates map[string]map[int64]string
	ReviewsOpen  map[string]bool
	Open         openCardData
	OpenDraft    openDraft
	Prefills     map[string]map[int]elicitPrefill
	Pinned       *sdui.Node
	Asides       optionAsides
	GateReview   *reviewHead
	Held         *heldBlock
	Calls        map[string]map[string]callLive
	Slot         *slotWaitView
	Back         string
	SendBack     *sendBackView
	CloseAsk     string
	AsideCount   int
	ForkedFrom   string
	Beside       bool
	BesideDoc    bool
	Guide        guideView
	Suggestion   string
	NeedsYou     string
	DiscussBoard string
	OfferTurn    int
	Notes        map[int]string
}

type codePanel struct {
	Wiki     bool
	Back     sdui.Node
	Worktree string
	File     string
	Chips    []contextChip
	Sessions []sdui.HeaderSession
}

type starter struct {
	label  string
	prompt string
	attach bool
}

type pendingAttachment struct {
	ID string
	attachment
}

type advisorChoice struct {
	value string
	label string
}

func mainView(sc screen) sdui.Node {
	rec := sc.View.Session
	sid := rec.ID
	var children []sdui.Node
	if sc.Crumb != nil {
		children = append(children, crumbNode(sid, *sc.Crumb))
	}
	if sc.Back != "" {
		children = append(children, backBar(sc.Back))
	}
	children = append(children, header(sc))
	if sc.Installing {
		children = append(children, sdui.MutedText(fmt.Sprintf(installingNote, agentLabel(rec.Agent))))
	}
	if sc.NodeProblem != "" && rec.Status == statusError {
		return sdui.VStack(append(children, sdui.Empty(sc.NodeProblem))...)
	}
	if sc.SignIn != "" {
		children = append(children, sdui.MutedText("Sign in to "+agentLabel(rec.Agent)+" in the terminal below; the session retries when it exits."), sdui.Surface(sc.SignIn))
		return sdui.VStack(children...)
	}
	if sc.Browsing && sc.NeedsAuth && rec.Status == statusError {
		children = append(children, sdui.HStack(sdui.MutedText(fmt.Sprintf(browserSignInNote, agentLabel(rec.Agent))), sdui.WithAction(sdui.Button(sid+"/"+recoverSignIn+"/cancel", "Cancel", "xmark"), actSignInCancel)))
		return sdui.VStack(children...)
	}
	if sc.SignInFailed != "" && sc.NeedsAuth && rec.Status == statusError {
		children = append(children, sdui.WithTone(sdui.Text(signInFailedWord+": "+sc.SignInFailed), toneDanger))
	}
	if sc.Pinned != nil {
		children = append(children, *sc.Pinned)
	}
	switch {
	case sc.Context != nil:
		children = append(children, contextView(sc))
	case startable(sc):
		children = append(children, starterView(sc))
	default:
		children = append(children, transcript(sc))
	}
	if sc.Continued != nil {
		children = append(children, continuedFooter(sid, *sc.Continued, sc.Code != nil))
		return sdui.VStack(children...)
	}
	if rec.closed() {
		reopen := failureButton(sid, reopenAction(sid, sc.Continue, ownsTask(rec)))
		closed := "The session is closed; its transcript stays readable."
		if rec.AutoClosed {
			closed = "Closed automatically after it finished; its transcript stays readable."
		}
		children = append(children, sdui.HStack(sdui.MutedText(closed), reopen))
		if sc.RestoreNote != "" {
			children = append(children, sdui.WithTone(sdui.Text(sc.RestoreNote), "danger"))
		}
		return sdui.VStack(children...)
	}
	card, docked := dockedPermission(sc)
	if next, ok := discussCard(sc, docked || sc.View.AskDock != nil || sc.View.AskBar != nil); ok {
		children = append(children, next)
	}
	if docked {
		children = append(children, card)
	}
	if d := sc.View.AskDock; d != nil {
		children = append(children, askDockNode(sid, *d, sc.Now))
	} else if b := sc.View.AskBar; b != nil {
		children = append(children, askBarNode(sid, *b, !docked))
	}
	if len(sc.Queue) > 0 {
		children = append(children, queueView(sc))
	}
	if sc.SendBack != nil {
		children = append(children, sendBackPanel(sid, *sc.SendBack))
	}
	return sdui.VStack(append(children, composer(sc))...)
}

func pickSessionView(home bool, setup setupState, first bool) sdui.Node {
	add := sdui.WithShortcut(sdui.WithVariant(sdui.WithOpens(sdui.WithAction(sdui.Button(newSessionNode, newSessionText, "plus"), actNew), sdui.OpensSession), sdui.VariantPrimary), "cmd+n")
	if n, ok := setupEmpty(setup, add); ok {
		return n
	}
	if home {
		return sdui.EmptyState(homePickText, sdui.EmptyProps{Title: homePickTitle, Icon: pickIcon, Action: &add, Center: true})
	}
	if first {
		return sdui.EmptyState(firstRunText, sdui.EmptyProps{Title: firstRunTitle, Icon: pickIcon, Action: &add, Note: setupCaption(setup)})
	}
	return sdui.EmptyState(pickSession, sdui.EmptyProps{Icon: pickIcon, Action: &add, Center: true})
}

func setupEmpty(st setupState, add sdui.Node) (sdui.Node, bool) {
	var p sdui.EmptyProps
	text := ""
	p.Icon = setupIcon
	switch st.State {
	case setupNodeMissing, setupNodeOld:
		p.Title, text, p.Note = nodeTitle, nodeNeedText, nodeBrewHint
		if st.State == setupNodeOld {
			text = "Found Node " + shortVersion(st.Found.Node) + " at " + st.path + ". " + nodeNeedText
		}
		if st.Fix != nil && st.Fix.URL != "" {
			p.Note = nodeURLHint
		}
	case setupSignedOut:
		p.Title, text, p.Note, p.Icon = signInEmpty, signInText, signInHint, signInIcon
	case setupGitMissing:
		p.Title, text, p.Note = gitTitle, gitText, gitHint
	default:
		return sdui.Node{}, false
	}
	if st.Fix != nil {
		fix := sdui.WithVariant(sdui.WithAction(sdui.Button(setupFixNode, st.Fix.Label, ""), actSetupFix), sdui.VariantPrimary)
		if st.State == setupGitMissing {
			fix = sdui.WithGap(sdui.HStack(add, sdui.WithVariant(sdui.WithAction(sdui.Button(setupFixNode, st.Fix.Label, ""), actSetupFix), sdui.VariantSecondary)), setupButtonGap)
		}
		p.Action = &fix
	}
	return sdui.EmptyState(text, p), true
}

func setupCaption(st setupState) string {
	switch st.State {
	case setupChecking:
		return checkingText
	case setupOK:
		parts := []string{"Claude Code"}
		if st.Found.Node != "" {
			parts = append(parts, "Node "+shortVersion(st.Found.Node))
		}
		if st.Found.Git != "" {
			parts = append(parts, "git "+shortVersion(st.Found.Git))
		}
		return strings.Join(parts, " · ")
	}
	return ""
}

func codeView(recs []record, sc screen, panel codePanel) sdui.Node {
	sc.Code = &panel
	if unstartedStep(sc) {
		return sdui.VStack(header(sc), stepView(sc, recs), stepComposer(sc))
	}
	return mainView(sc)
}

func startable(sc screen) bool {
	rec := sc.View.Session
	return sc.Code != nil && rec.Card == nil && len(sc.View.Entries) == 0 && len(sc.Queue) == 0 && !rec.closed() && rec.Status != statusError && !turnActive(rec)
}

func newChatTitle(branch string) string {
	if branch == "" {
		return newChat
	}
	return newChat + " in " + branch
}

func starters(file string) []starter {
	if file == "" {
		return []starter{
			{label: "Explain how this worktree is laid out", prompt: "Explain how this worktree is laid out."},
			{label: "Review the last commit", prompt: "Review the last commit."},
			{label: "Review the uncommitted changes", prompt: "Review the uncommitted changes."},
		}
	}
	name := filepath.Base(file)
	return []starter{
		{label: "Explain " + name, prompt: "Explain this file.", attach: true},
		{label: "Review the last commit", prompt: "Review the last commit."},
		{label: "Write a test for " + name, prompt: "Write a test for this file.", attach: true},
	}
}

func starterView(sc screen) sdui.Node {
	rec := sc.View.Session
	sid := rec.ID
	nodes := []sdui.Node{sdui.VStack(
		sdui.Node{Type: "text", Props: map[string]any{"text": newChatTitle(sc.Branch), "style": "title"}},
		sdui.MutedText(starterNote),
	)}
	if sc.Code.File != "" {
		nodes = append(nodes, sdui.HStack(sdui.Icon("doc"), sdui.Badge(filepath.Base(sc.Code.File), "")))
	}
	var buttons []sdui.Node
	for i, s := range starters(sc.Code.File) {
		n := strconv.Itoa(i + 1)
		buttons = append(buttons, sdui.WithVariant(sdui.WithAction(sdui.Button(sid+"/"+starterPrefix+n, s.label, ""), actStarter), "ghost"))
	}
	return sdui.CenteredTranscript(sid+"/transcript", append(nodes, sdui.VStack(buttons...))...)
}

func header(sc screen) sdui.Node {
	rec := sc.View.Session
	sid := rec.ID
	display := displayStatus(rec, sc.Children)
	row := sc.Row
	row.Rec, row.Children, row.Review = &rec, sc.Children, sc.Review
	activity := rowActivity(row, sc.Now)
	if needsYou(rec) || rec.Status == statusError || reviewRow(row) || askHolding(rec) {
		activity = ""
	}
	notify := notifyLabels[row.Notify]
	var head []string
	if h := sc.GateReview; h != nil {
		notify, head = "", h.meta()
	}
	meta := append(head, nonEmpty(afkDetail(rec), notify, activity)...)
	meta = append(meta, nonEmpty(usageLabel(sc.View.Usage, sc.handoffEnd()))...)
	meta = append(meta, shareParts(sc.Share)...)
	var buttons []sdui.Node
	if turnActive(rec) {
		buttons = append(buttons, stopButton(sid))
	}
	if b, ok := contextButton(sc); ok && sc.Code == nil {
		buttons = append(buttons, b)
	}
	if t := sc.Guide.tour; t != nil && sc.Code == nil && !rec.isAside() {
		buttons = append(buttons, sdui.WithAction(sdui.TourStrip(sid+"/"+stripNode, *t), actTourOffer))
	}
	if display == statusReview {
		buttons = append(buttons, sdui.WithAction(sdui.Button(sid+"/"+reviewedNode, reviewedLabel, "checkmark"), actReviewed))
	}
	if sc.Review != nil {
		buttons = append(buttons, openReviewButton(sid))
	}
	if rec.Card != nil && sc.Code == nil {
		buttons = append(buttons, backToCardButton(sid))
	}
	if sc.Parent != "" {
		buttons = append(buttons, sdui.WithAction(sdui.Button(sid+"/parent", "from "+sc.Parent, "arrow.turn.up.left"), actSelectParent))
	}
	if sc.ForkedFrom != "" {
		buttons = append(buttons, forkedFromButton(sid, sc.ForkedFrom))
	}
	if sc.AsideCount > 0 {
		buttons = append(buttons, asideNextButton(sid, sc.AsideCount))
	}
	if rec.HandoffFrom != "" {
		buttons = append(buttons, handoffFromButton(sid, sc.Chain, sc.Now))
	}
	var top sdui.Node
	if rec.isAside() && sc.Code == nil {
		top = asideHeader(sc)
	} else if sc.Code != nil && sc.Code.Wiki {
		row := []sdui.Node{sc.Code.Back, sdui.Divider(), sdui.Icon(columnIcon(sc, display)), sdui.WithLines(openStrong(cmp.Or(rec.Title, newSessionLabel)), 1)}
		if sc.Code.Worktree != "" {
			row = append(row, sdui.WithLines(sdui.MutedText(sc.Code.Worktree), 1))
		}
		top = chatBar(append(append(append(row, sdui.Spacer()), panelButtons(sc)...), hideButton(true))...)
	} else if sc.Code != nil {
		top = columnHeader(sc, strings.Join(meta, " · "))
	} else {
		var badges []sdui.HeaderBadge
		title := cmp.Or(rec.Title, "New session")
		asks := waitingBadge
		if h := sc.GateReview; h != nil {
			title, asks = h.Round.Label, reviewAsksYou
			if h.Badge != "" {
				badges = append(badges, sdui.HeaderBadge{Text: h.Badge, Tone: h.Tone})
			}
		}
		if l := sc.Row.Landing; l != nil && l.Held != "" {
			badges = append(badges, sdui.HeaderBadge{Text: l.Badge, Tone: l.BadgeTone})
		}
		if u := sc.Row.Ungated; u != nil {
			badges = append(badges, sdui.HeaderBadge{Text: u.Badge, Tone: toneNeutral})
		}
		askWord := askHeaderWord(rec)
		switch {
		case askHolding(rec):
			badges = append(badges, sdui.HeaderBadge{Text: fmt.Sprintf(askWord, askLeftSeconds(rec.AskHoldUntil, sc.Now)), Tone: toneSuccess})
		case askWord != "":
			badges = append(badges, sdui.HeaderBadge{Text: askWord, Tone: statusTones[statusWaiting], Waits: needsYou(rec)})
		}
		if needsYou(rec) && (askWord == "" || askHolding(rec)) {
			word := cmp.Or(landBadge(rec), asks)
			badges = append(badges, sdui.HeaderBadge{Text: word, Tone: statusTones[statusWaiting], Waits: word != waitingBadge})
		}
		if rec.Status == statusError {
			badges = append(badges, sdui.HeaderBadge{Text: failureOf(rec).Badge, Tone: statusTones[statusError]})
		}
		if sc.Review != nil {
			badges = append(badges, reviewBadge(sc.Review))
		}
		if rec.OpenCount > 0 {
			badges = append(badges, headerOpenBadge(rec))
		}
		if sc.Crumb != nil && sc.Crumb.Waits != "" {
			badges = append(badges, sdui.HeaderBadge{Text: sc.Crumb.Waits})
		}
		if sc.Place != nil {
			badges = append(badges, *sc.Place)
		}
		if pill, ok := reposPill(rec); ok {
			buttons = append(buttons, pill)
		}
		icon, segments, statusTone := statusIcons[display], []string(nil), ""
		if l := sc.Row.Landing; l != nil && len(l.MacSegments) > 0 && !needsYou(rec) && rec.Status != statusError {
			icon, segments, statusTone = l.Glyph, l.MacSegments, toneNeutral
		} else if g := tickingRowWords(row, sc.Now).Glyph; g != "" {
			icon = g
		}
		status := display
		if askHolding(rec) {
			status, statusTone = holdingStatus()
		}
		top = sdui.Header(title, sdui.HeaderProps{
			Icon:       icon,
			Meta:       strings.Join(meta, " · "),
			Badges:     byUrgency(badges),
			Status:     status,
			StatusTone: cmp.Or(statusTone, statusTones[status]),
			Segments:   segments,
			Details:    headerDetails(sc),
			Context:    headerContext(sc.View.Usage, sc.handoffEnd()),
			Docs:       laterDocsChip(rec),
			Compact:    true,
		}, buttons...)
	}
	children := []sdui.Node{top}
	if l := sc.Row.Landing; l != nil && sc.Code == nil && l.Into != "" {
		children = append(children, landingLine(sid, *l))
	}
	if rec.Status != statusError {
		return sdui.VStack(children...)
	}
	problem := []sdui.Node{sdui.MutedText(failureOf(rec).Line)}
	for _, act := range labelSignIn(failureActions(sid, sc.NeedsAuth, sc.Continue, rec.LimitWait != nil && !rec.LimitWait.Fired), sc.SignInLabel) {
		problem = append(problem, failureButton(sid, act))
	}
	return sdui.VStack(append(children, sdui.HStack(problem...))...)
}

func laterDocsChip(rec record) *sdui.HeaderDocs {
	l := rec.DocsLater
	if l == nil || len(l.Docs) == 0 {
		return nil
	}
	chip := sdui.HeaderDocs{ID: rec.ID + "/" + laterDocsNode, Action: actOpenLaterDoc, Label: l.Lead + " +" + strconv.Itoa(len(l.Docs)), Help: laterDocsHelp}
	for _, d := range l.Docs {
		chip.Items = append(chip.Items, sdui.HeaderDoc{Label: docName(d), Value: laterDocValue(d), Help: d.Path})
	}
	return &chip
}

func headerContext(u *acp.UsageUpdate, end int) *sdui.HeaderContext {
	fill, ok := contextFill(u, end)
	if !ok {
		return nil
	}
	c := sdui.HeaderContext{Fill: fill}
	if fill >= contextWarnPercent {
		c.Tone = "warning"
	}
	return &c
}

var badgeUrgency = map[string]int{"danger": 0, "warning": 1, "accent": 2}

func byUrgency(badges []sdui.HeaderBadge) []sdui.HeaderBadge {
	rank := func(b sdui.HeaderBadge) int {
		if r, ok := badgeUrgency[b.Tone]; ok {
			return r
		}
		return len(badgeUrgency)
	}
	slices.SortStableFunc(badges, func(a, b sdui.HeaderBadge) int { return rank(a) - rank(b) })
	return badges
}

func modeWord(agentID, mode string, modes []acp.SessionMode) string {
	if i := slices.IndexFunc(modes, func(m acp.SessionMode) bool { return m.ID == mode }); i >= 0 {
		return modeLabel(agentID, modes[i])
	}
	return cmp.Or(modeLabels(agentID)[mode], mode)
}

func failureButton(sid string, act failureAction) sdui.Node {
	return sdui.WithAction(sdui.Button(sid+"/"+act.ID, act.Label, act.Icon), act.action)
}

func queueView(sc screen) sdui.Node {
	rec := sc.View.Session
	sid := rec.ID
	head := []sdui.Node{sdui.MutedText(queuedNote)}
	switch {
	case slices.ContainsFunc(sc.Queue, func(q queuedPrompt) bool { return q.AskHold != "" }):
		head = []sdui.Node{sdui.MutedText(askQueuedHead)}
	case !turnActive(rec):
		head = []sdui.Node{sdui.MutedText(heldNote), sdui.WithAction(sdui.Button(sid+"/"+queuePrefix+"send", "Send queued", "paperplane"), actSendQueued)}
	}
	var rows []sdui.Node
	if !turnActive(rec) || slices.ContainsFunc(sc.Queue, func(q queuedPrompt) bool { return !q.AfterTool || q.Steering }) {
		rows = []sdui.Node{sdui.HStack(head...)}
	}
	for _, q := range sc.Queue {
		text := strings.TrimSpace(q.Text)
		if n := len(q.Attachments); n > 0 {
			text = strings.Join(nonEmpty(text, strconv.Itoa(n)+" attached"), " · ")
		}
		var now []sdui.Node
		if q.AfterTool && !q.Steering {
			text = afterToolNote + " · " + text
			if q.From == "" && !q.Relayed && turnActive(rec) {
				now = []sdui.Node{sdui.WithAction(sdui.Button(sid+"/"+queuePrefix+"now/"+q.ID, askSendNowWord, "paperplane"), actSendNow)}
			}
		}
		row := append([]sdui.Node{sdui.MutedText(text)}, now...)
		rows = append(rows, sdui.HStack(append(row, sdui.WithAction(sdui.Button(sid+"/"+queuePrefix+q.ID, "Remove", "xmark"), actUnqueue))...))
	}
	return sdui.VStack(rows...)
}

func composer(sc screen) sdui.Node {
	v := sc.View
	rec := v.Session
	commands := make([]sdui.Command, 0, len(v.Commands))
	for _, c := range v.Commands {
		var input struct {
			Hint string `json:"hint"`
		}
		_ = json.Unmarshal(c.Input, &input)
		commands = append(commands, sdui.Command{Name: c.Name, Description: clipRunes(c.Description, commandRunes), Hint: input.Hint})
	}
	attachments := make([]sdui.Attachment, 0, len(sc.Attachments))
	for _, a := range sc.Attachments {
		path := relPath(a.Path, rec.Worktree)
		if a.Kind == "image" {
			path = a.Name
		}
		attachments = append(attachments, sdui.Attachment{ID: a.ID, Kind: a.Kind, Path: path, StartLine: a.StartLine, EndLine: a.EndLine})
	}
	contextLabel := ""
	if len(sc.Chips) > 0 {
		chips := make([]sdui.Attachment, 0, len(sc.Chips))
		for _, c := range sc.Chips {
			chips = append(chips, c.chip)
		}
		attachments = append(chips, attachments...)
	}
	if sc.Code != nil {
		chips := make([]sdui.Attachment, 0, len(sc.Code.Chips))
		for _, c := range sc.Code.Chips {
			if slices.ContainsFunc(attachments, func(a sdui.Attachment) bool { return a.ID == c.chip.ID }) {
				continue
			}
			chips = append(chips, c.chip)
		}
		attachments = append(chips, attachments...)
		if sc.Code.Wiki {
			contextLabel = composerContext(sc)
		}
	}
	modes := modeOptions(v)
	if rec.isAside() || rec.discusses() {
		modes = nil
	}
	placeholder, hint := composerPlaceholder(sc), ""
	if w, ok := dockedQuiz(sc); ok {
		placeholder, hint = w.Labels.SayIt, w.Labels.AnswerHint
	}
	props := sdui.ComposerProps{
		Placeholder: placeholder,
		Hint:        hint,
		Agent:       agentLabel(rec.Agent),
		Modes:       modes,
		Mode:        rec.Mode,
		Pickers:     pickers(sc),
		Chip:        composerChip(sc),
		Commands:    commands,
		Attach:      []string{"file", "selection"},
		Attachments: attachments,
		Running:     turnActive(rec),
		Steers:      sc.Steers,
		Docked:      docked(sc),
		Context:     contextLabel,
		Draft:       composerDraftNode(rec.ComposerDraft),
		Suggestion:  sc.Suggestion,
		Continue:    cmp.Or(continueLabel(sc), askContinue(sc)),
	}
	askComposerProps(&props, sc.View.AskComposer)
	return sdui.Composer(sc.Composer, props)
}

func composerContext(sc screen) string {
	switch {
	case !hasContext(sc.View.Session):
		return ""
	case sc.Context != nil:
		return transcriptLabel
	case len(sc.Code.Chips) == 0:
		return ""
	}
	return contextLabel
}

func panelButtons(sc screen) []sdui.Node {
	if !turnActive(sc.View.Session) {
		return nil
	}
	return []sdui.Node{sdui.WithIconOnly(stopButton(sc.View.Session.ID))}
}

func columnIcon(sc screen, display string) string {
	if unstartedStep(sc) {
		return graphIcon
	}
	return cmp.Or(statusIcons[display], statusIcons[statusIdle])
}

func holdingStatus() (string, string) {
	return statusRunning, statusTones[statusRunning]
}

func columnHeader(sc screen, meta string) sdui.Node {
	rec := sc.View.Session
	display := displayStatus(rec, sc.Children)
	status, statusTone := display, ""
	if askHolding(rec) {
		status, statusTone = holdingStatus()
	}
	var buttons []sdui.Node
	if turnActive(rec) {
		buttons = append(buttons, stopButton(rec.ID))
	}
	if b, ok := contextButton(sc); ok {
		buttons = append(buttons, b)
	}
	return sdui.Header(cmp.Or(rec.Title, newSessionLabel), sdui.HeaderProps{
		Icon:           columnIcon(sc, display),
		Meta:           meta,
		Status:         status,
		StatusTone:     cmp.Or(statusTone, statusTones[status]),
		Details:        headerDetails(sc),
		Context:        headerContext(sc.View.Usage, sc.handoffEnd()),
		Compact:        true,
		Sessions:       sc.Code.Sessions,
		SessionsAction: actChatPick,
		SessionsNew:    actChatNew,
	}, append(buttons, sdui.WithCorner(hideButton(false)))...)
}

func stopButton(sid string) sdui.Node {
	return sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(sid+"/stop", "Stop", "stop.fill"), actStop), sdui.VariantGhost), stopKey)
}

func modeOptions(v transcriptView) []sdui.Option {
	modes := make([]sdui.Option, 0, len(v.Modes))
	for _, m := range v.Modes {
		modes = append(modes, sdui.Option{Value: m.ID, Label: modeLabel(v.Session.Agent, m)})
	}
	return modes
}

func composerPlaceholder(sc screen) string {
	rec := sc.View.Session
	agent := agentLabel(rec.Agent)
	switch {
	case rec.isAside() && !turnActive(rec):
		return asidePlaceholder
	case asked(sc):
		return "Answer " + agent + "…"
	case sc.Row.Landing != nil && sc.Row.Landing.Hint != "":
		return sc.Row.Landing.Hint
	case turnActive(rec) && !sc.Steers:
		return "Queue a message"
	case rec.OpenCount > 0:
		return "Message " + agent + "…" + withAnswers
	case !messaged(sc):
		return "Message " + agent + "…" + firstHint
	}
	return "Message " + agent + "…"
}

func asked(sc screen) bool {
	rec := sc.View.Session
	if rec.Status == statusDone && rec.Asks || slices.ContainsFunc(rec.ConnectRequests, connectRequest.waits) {
		return true
	}
	return slices.ContainsFunc(sc.View.Entries, func(en *entry) bool { return en.Kind == entryElicitation && sc.Pending[en.ID] })
}

func pickers(sc screen) []sdui.Picker {
	var out, inFinish []sdui.Picker
	others := optionsMenu(sc)
	for _, o := range sc.View.Configs {
		if !pickable(o) {
			continue
		}
		p := sdui.Picker{ID: o.ID, Title: o.Name, Help: cmp.Or(o.Description, o.Name), Value: o.Current(), Section: menuOf(o)}
		if o.Type == acp.ConfigBoolean {
			p.Options, p.Toggle = toggleOptions, true
		} else {
			p.Options = make([]sdui.Option, 0, len(o.Choices()))
			for _, c := range o.Choices() {
				p.Options = append(p.Options, sdui.Option{Value: c.Value, Label: cmp.Or(c.Name, c.Value)})
			}
		}
		if p.Section == sdui.ChipMenuOptions && others == sdui.ChipMenuFinish {
			p.Section = others
			inFinish = append(inFinish, p)
			continue
		}
		out = append(out, p)
	}
	if menu := advisorIn(sc.View.Session); menu != "" {
		options := make([]sdui.Option, 0, len(advisorChoices))
		for _, c := range advisorChoices {
			options = append(options, sdui.Option{Value: c.value, Label: c.label})
		}
		out = append(out, sdui.Picker{ID: advisorID, Title: "Advisor", Help: advisorHelp, Value: sc.Advisor, Options: options, Section: menu})
	}
	if !finishes(sc.View.Session) {
		return out
	}
	finish := make([]sdui.Option, 0, len(finishChoices))
	for _, c := range finishChoices {
		finish = append(finish, sdui.Option{Value: c.value, Label: c.label})
	}
	return append(append(out,
		sdui.Picker{ID: finishID, Title: "Finish", Help: finishHelp, Value: cmp.Or(sc.View.Session.Finish, finishAsk), Options: finish, Section: sdui.ChipMenuFinish},
		sdui.Picker{ID: handoffID, Title: "Handoff", Help: handoffHelpFor(sc.HandoffLimit), Value: cmp.Or(sc.View.Session.Handoff, handoffOff), Options: handoffOptions(sc.HandoffLimit), Section: sdui.ChipMenuFinish},
		sdui.Picker{ID: afkID, Title: afkLabel, Help: afkHelp, Value: strconv.FormatBool(sc.View.Session.AFK), Options: toggleOptions, Toggle: true, Section: sdui.ChipMenuFinish},
	), inFinish...)
}

func modeLabels(agentID string) map[string]string {
	if l, ok := agentByID(agentID).(agent.ModeLabeler); ok {
		return l.ModeLabels()
	}
	return nil
}

func modeLabel(agentID string, m acp.SessionMode) string {
	return cmp.Or(modeLabels(agentID)[m.ID], m.Name, m.ID)
}

func turnActive(rec record) bool {
	return rec.Status == statusRunning || rec.Status == statusWaiting
}

func agentLabel(id string) string {
	if ag, ok := agent.Get(id); ok {
		return ag.Label()
	}
	return id
}

func firstCheckpoint(turns []turnInfo) turnInfo {
	var best turnInfo
	for _, t := range turns {
		if t.CheckpointSha != "" && (best.Turn == 0 || t.Turn < best.Turn) {
			best = t
		}
	}
	return best
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

func nonEmpty(values ...string) []string {
	var out []string
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func composerDraftNode(d *composerDraft) *sdui.ComposerDraft {
	if d == nil {
		return nil
	}
	return &sdui.ComposerDraft{Text: d.Text, Rev: d.Rev}
}
