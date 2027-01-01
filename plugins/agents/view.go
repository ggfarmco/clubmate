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

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
)

const (
	pickIcon        = "sparkles"
	setupIcon       = "exclamationmark.circle"
	signInIcon      = "key"
	refusedIcon     = "checkmark.shield"
	setupButtonGap  = 8
	phoneButtonGap  = 10
	homePickText    = "Agents in Home can read every workspace's backlog, sessions and wiki, and never change them. Try \"What waits for me today?\""
	nodeBrewHint    = "Runs brew install node@22 in a terminal tab. Checked again when it finishes."
	nodeURLHint     = "Opens nodejs.org. Checked again when you come back."
	signInText      = "Claude is signed out on %s. Sessions that stopped for this go on after you sign in."
	signInHint      = "Opens in your browser."
	signInHintPhone = "Sign-in opens in the browser on your Mac."
	waitTitle       = "Finish signing in to Claude"
	waitText        = "The sign-in page is open in your browser. This screen goes on by itself when you’re done."
	waitTitlePhone  = "Finish on your Mac"
	waitTextPhone   = "Claude’s sign-in page is open in the browser on your Mac. This screen goes on by itself when you’re done."
	gatedTitle      = "Sign in to Claude to work in this repo"
	gatedText       = "This repo has Tool call gates: they check each command before it runs. %s can’t be checked yet, so it can’t run here."
	choiceNote      = "⌘N starts the one you pick. Change it in Settings › Agents."
	gitText         = "Agents still run, but turns aren't checkpointed and the wiki stays off."
	nodeHintPhone   = "Install it on your Mac. This screen goes on by itself then."
	gitHintPhone    = "Install git on your Mac to turn them on."
	gitHint         = "Installs the Xcode Command Line Tools (xcode-select --install)."
	firstRunTitle   = "Start your first agent"
	firstRunText    = "Each agent can work in its own worktree, and every turn saves a git checkpoint you can go back to."
	firstNode       = "main/first/"
	firstSignIn     = "signIn"
	firstCancel     = "cancel"
	firstStart      = "start"
	newSessionNode  = "main/new"
	newSessionText  = "New session"
	starterPrefix   = "starter/"
	starterNote     = "It sees the file and selection you're on. Ask anything, or start from one of these."
	commandRunes    = 300
	queuedNote      = "Queued, sent when the turn ends"
	heldNote        = "Queued, not sent"
	afterToolNote   = "After the tool call"
	queuePrefix     = "queue/"
	unsureNote      = "May have been sent before the connection was lost"
	sendAgainWord   = "Send again"

	finishHelp = "What the agent does once the task is done"
	afkLabel   = "AFK"
	afkHelp    = "Away mode: the agent works without asking you and reports when done; child sessions follow it"
)

var (
	toggleOptions = []sdui.Option{{Value: "true", Label: "On"}, {Value: "false", Label: "Off"}}
	finishChoices = []settingChoice{
		{value: finishAsk, label: "Ask"},
		{value: finishMerge, label: "Merge to main"},
	}
)

type screen struct {
	ReportLink   *sdui.Node
	View         transcriptView
	HandoffRule  handoffRule
	Workspace    string
	Pending      map[string]bool
	OnCard       string
	NoDocOnCard  bool
	RestoreNote  string
	Repos        reposScreenData
	Queue        []queuedPrompt
	Sending      *entry
	Composer     string
	Steers       bool
	NeedsAuth    bool
	SignInLabel  string
	Browsing     bool
	SignInFailed string
	Continue     bool
	HandoffAsk   *sdui.Node
	Continued    *handoffNext
	SignIn       string
	NodeProblem  string
	Installing   bool
	Editors      editorapi.State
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
	QueueTitles  map[string]string
	Context      *contextScreen
	Code         *codePanel
	Review       *reviewProgress
	ReviewStates map[string]map[int64]string
	ReviewsOpen  map[string]bool
	Open         openCardData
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
	AskPeople    bool
	Beside       bool
	Suggestion   string
	NeedsYou     string
	DiscussBoard string
	TalkDock     talkDock
	TalkNeed     needEntry
	OfferTurn    int
	Result       resultState
	Fold         bool
	Notes        map[int]string
	Live         *liveChat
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

type settingChoice struct {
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
	if sc.ReportLink != nil && !rec.closed() {
		children = append(children, *sc.ReportLink)
	}
	if sc.Installing {
		children = append(children, sdui.MutedText(installingNote(rec.Agent)))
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
		children = append(children, sdui.WithTone(sdui.Text(runtime.SignInFailedLead+" "+sc.SignInFailed), toneDanger))
	}
	if sc.Pinned != nil {
		children = append(children, *sc.Pinned)
	}
	switch {
	case sc.Context != nil:
		children = append(children, contextView(sc))
	case startable(sc):
		children = append(children, starterView(sc))
	case sc.Live != nil:
		children = append(children, sc.Live.body...)
	default:
		children = append(children, transcriptNode(sc))
	}
	if sc.Continued != nil {
		children = append(children, continuedFooter(sid, *sc.Continued, sc.Code != nil))
		return sdui.VStack(children...)
	}
	if sc.ReportLink != nil && rec.closed() {
		children = append(children, *sc.ReportLink)
	}
	if rec.closed() && gone(rec) {
		return sdui.VStack(append(children, sdui.MutedText(goneText(rec)))...)
	}
	if rec.closed() {
		if talk := rec.cardTalk(); talk != nil {
			children = append(children, sc.talk(*talk, false).node(sid))
		}
		reopen := failureButton(sid, reopenAction(sid, sc.Continue, ownsTask(rec)))
		closed := "The session is closed; its transcript stays readable."
		if rec.AutoClosed {
			closed = "Closed after it finished"
		}
		children = append(children, sdui.WithInset(sdui.WithGap(sdui.HStack(sdui.MutedText(closed), sdui.WithVariant(reopen, sdui.VariantSecondary)), gapRow), sdui.InsetFoot))
		if sc.RestoreNote != "" {
			children = append(children, sdui.WithTone(sdui.Text(sc.RestoreNote), "danger"))
		}
		return sdui.VStack(children...)
	}
	children = append(children, dockNodes(sc)...)
	return sdui.VStack(append(children, composer(sc))...)
}

type firstScreen struct {
	Home     bool
	Phone    bool
	Setup    setupState
	Facts    runtime.FirstFacts
	Claude   runtime.AgentFacts
	Pick     string
	PickNow  runtime.AgentFacts
	Other    string
	OtherNow runtime.AgentFacts
}

func (f firstScreen) node() sdui.Node {
	add := f.newSession()
	switch f.Facts.Screen() {
	case runtime.FirstNode:
		return f.nodeScreen()
	case runtime.FirstWaiting:
		return f.waiting()
	case runtime.FirstGated:
		return f.gated()
	case runtime.FirstChoice:
		return f.choice()
	case runtime.FirstSignIn:
		note, tone := f.signInNote(f.where(signInHint, signInHintPhone))
		return f.empty(signInIcon, signInTitleRow, fmt.Sprintf(signInText, f.where("this Mac", "your Mac")), note, tone, firstButton(firstSignIn, signInAction, sdui.VariantPrimary))
	case runtime.FirstGit:
		if f.Setup.gitFix == nil {
			return f.empty(setupIcon, gitTitle, gitText, "Install git on the computer that runs this workspace.", "", add)
		}
		if f.Phone {
			return f.empty(setupIcon, gitTitle, gitText, gitHintPhone, "", add)
		}
		return f.empty(setupIcon, gitTitle, gitText, gitHint, "", add, setupButton(f.Setup.gitFix, sdui.VariantSecondary))
	case runtime.FirstStart:
		if !f.Home {
			note, tone := f.startNote()
			if !f.Phone {
				return sdui.EmptyState("", sdui.EmptyProps{Note: note, NoteTone: tone})
			}
			return f.empty(pickIcon, firstRunTitle, firstRunText, note, tone, add)
		}
	}
	if f.Home && !f.Phone {
		return sdui.Empty(homePickText)
	}
	return sdui.Empty("")
}

func (f firstScreen) newSession() sdui.Node {
	if f.Phone {
		return sdui.WithVariant(sdui.WithAction(sdui.Button(newSessionNode, "New Session", "plus"), actNew), sdui.VariantPrimary)
	}
	return sdui.WithShortcut(sdui.WithVariant(sdui.WithOpens(sdui.WithAction(sdui.Button(newSessionNode, newSessionText, "plus"), actNew), sdui.OpensSession), sdui.VariantPrimary), "cmd+n")
}

func (f firstScreen) empty(icon, title, text, note, tone string, buttons ...sdui.Node) sdui.Node {
	if !f.Phone || len(buttons) < 2 {
		return emptyScreen(icon, title, text, note, tone, buttons...)
	}
	for i, b := range buttons {
		buttons[i] = sdui.WithFill(b)
	}
	return emptyScreen(icon, title, text, note, tone, sdui.WithGap(sdui.VStack(buttons...), phoneButtonGap))
}

func (f firstScreen) where(mac, phone string) string {
	if f.Phone {
		return phone
	}
	return mac
}

func (f firstScreen) nodeScreen() sdui.Node {
	labels := make([]string, 0, len(agent.IDs()))
	for _, id := range agent.IDs() {
		labels = append(labels, agentLabel(id))
	}
	text := strings.Join(labels, " and ") + " both run on Node. "
	if f.Setup.node == runtime.SetupNodeOld {
		text += "Found Node " + shortVersion(f.Setup.found.Node) + " at " + f.Setup.nodePath + "."
	} else {
		text += f.where("This Mac", "Your Mac") + " doesn’t have it yet."
	}
	if f.Phone {
		return f.empty(setupIcon, nodeTitle, text, nodeHintPhone, "")
	}
	note := nodeBrewHint
	if f.Setup.nodeFix != nil && f.Setup.nodeFix.URL != "" {
		note = nodeURLHint
	}
	return f.empty(setupIcon, nodeTitle, text, note, "", setupButton(f.Setup.nodeFix, sdui.VariantPrimary))
}

func (f firstScreen) waiting() sdui.Node {
	buttons := []sdui.Node{firstButton(firstCancel, "Cancel", sdui.VariantSecondary)}
	if f.Facts.Offers() {
		buttons = append(buttons, f.startOther(sdui.VariantGhost))
	}
	if f.Phone {
		return f.empty(signInIcon, waitTitlePhone, waitTextPhone, "", "", buttons...)
	}
	return f.empty(signInIcon, waitTitle, waitText, "", "", buttons...)
}

func (f firstScreen) gated() sdui.Node {
	other := agentLabel(f.Other)
	note, tone := f.signInNote("In your other repos you can start with " + other + ".")
	return f.empty(refusedIcon, gatedTitle, fmt.Sprintf(gatedText, other), note, tone, firstButton(firstSignIn, signInAction, sdui.VariantPrimary))
}

func (f firstScreen) choice() sdui.Node {
	note, tone := f.signInNote(f.where(choiceNote, signInHintPhone))
	text := needsLine(agentClaude, f.Claude, f.Phone) + " " + needsLine(f.Other, f.OtherNow, f.Phone)
	return f.empty(pickIcon, "Start with "+agentLabel(agentClaude)+" or "+agentLabel(f.Other), text, note, tone,
		firstButton(firstSignIn, "Sign in to "+agentLabel(agentClaude), sdui.VariantSecondary), f.startOther(sdui.VariantSecondary))
}

func installingNote(agentID string) string {
	line := strings.Join(nonEmpty("Installing "+agentLabel(agentID), installSize(agentID)), ", ") + "."
	if ag, ok := agentByID(agentID).(agent.Accounter); ok {
		line += " It may then ask you to sign in with " + ag.Account() + "."
	}
	return line
}

func needsLine(agentID string, facts runtime.AgentFacts, phone bool) string {
	line := agentLabel(agentID) + " needs "
	if ag, ok := agentByID(agentID).(agent.Accounter); ok {
		line += ag.Account()
	}
	if size := installSize(agentID); size != "" && !facts.Installed {
		line += " and " + size
		if phone {
			return line + " on your Mac."
		}
		return line + " to install."
	}
	return line + "."
}

func (f firstScreen) startOther(variant string) sdui.Node {
	return sdui.WithOpens(firstButton(firstStart+"/"+f.Other, "Start with "+agentLabel(f.Other), variant), sdui.OpensSession)
}

func (f firstScreen) signInNote(note string) (string, string) {
	if f.Claude.SignInFailed != "" {
		return runtime.SignInFailedLead + " " + f.Claude.SignInFailed, runtime.ToneDanger
	}
	if f.Claude.InstallFailed != "" {
		return runtime.InstallFailedNote(agentLabel(agentClaude), f.Claude.InstallFailed), runtime.ToneDanger
	}
	if f.Claude.Installing {
		return installingNote(agentClaude), ""
	}
	return note, ""
}

func (f firstScreen) startNote() (string, string) {
	label, size := agentLabel(f.Pick), installSize(f.Pick)
	switch f.PickNow.State() {
	case runtime.StateInstallFailed:
		return runtime.InstallFailedNote(label, f.PickNow.InstallFailed), runtime.ToneDanger
	case runtime.StateChecking:
		return "Getting " + label + " ready", ""
	case runtime.StateAbsent, runtime.StateInstalling:
		return strings.Join(nonEmpty(label+" · "+f.where("installs with this session", "installs on your Mac first"), size), ", "), ""
	}
	parts := []string{label}
	if f.Setup.found.Node != "" {
		parts = append(parts, "Node "+shortVersion(f.Setup.found.Node))
	}
	if f.Setup.found.Git != "" {
		parts = append(parts, "git "+shortVersion(f.Setup.found.Git))
	}
	return strings.Join(parts, " · "), ""
}

func firstButton(what, label, variant string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(firstNode+what, label, ""), actFirst), variant)
}

func setupButton(fix *setupFix, variant string) sdui.Node {
	if fix == nil {
		return sdui.Node{}
	}
	return sdui.WithVariant(sdui.WithAction(sdui.Button(setupFixNode, fix.Label, ""), actSetupFix), variant)
}

func emptyScreen(icon, title, text, note, tone string, buttons ...sdui.Node) sdui.Node {
	p := sdui.EmptyProps{Title: title, Icon: icon, Note: note, NoteTone: tone}
	buttons = slices.DeleteFunc(buttons, func(n sdui.Node) bool { return n.Type == "" })
	switch len(buttons) {
	case 0:
	case 1:
		p.Action = &buttons[0]
	default:
		row := sdui.WithGap(sdui.HStack(buttons...), setupButtonGap)
		p.Action = &row
	}
	return sdui.EmptyState(text, p)
}

func codeView(recs []*record, sc screen, panel codePanel) sdui.Node {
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

func starterFile(file string) string {
	if file == "" {
		return ""
	}
	return filepath.Base(file)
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
		buttons = append(buttons, sdui.WithVariant(sdui.WithAction(sdui.Button(sid+"/"+starterPrefix+n+"/"+starterFile(sc.Code.File), s.label, ""), actStarter), "ghost"))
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
	var buttons []sdui.Node
	if display == statusReview {
		buttons = append(buttons, sdui.WithAction(sdui.Button(sid+"/"+reviewedNode, reviewedLabel, "checkmark"), actReviewed))
	}
	if sc.Review != nil {
		buttons = append(buttons, openReviewButton(sid, sc.Editors))
	}
	if b, ok := contextButton(sc); ok && sc.Context != nil {
		buttons = append(buttons, b)
	}
	var top sdui.Node
	if rec.isAside() && sc.Code == nil {
		top = asideHeader(sc)
	} else if sc.Code != nil && sc.Code.Wiki {
		row := []sdui.Node{sc.Code.Back, sdui.Divider(), sdui.Icon(columnIcon(sc, display)), sdui.WithLines(sdui.StrongText(cmp.Or(rec.Title, newSessionLabel)), 1)}
		if sc.Code.Worktree != "" {
			row = append(row, sdui.WithLines(sdui.MutedText(sc.Code.Worktree), 1))
		}
		top = chatBar(append(append(append(append(row, sdui.Spacer()), panelButtons(rec)...), fullLogButton(sc)...), hideButton(true))...)
	} else if sc.Code != nil {
		top = columnHeader(sc, headerMeta(sc, activity))
	} else {
		var badges []sdui.HeaderBadge
		title := cmp.Or(rec.Title, "New session")
		asks := needsYouBadge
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
			badges = append(badges, sdui.HeaderBadge{Text: fmt.Sprintf(askWord, agentsapi.AskHoldLeft(rec.AskHoldUntil, sc.Now)), Tone: toneSuccess})
		case askWord != "":
			badges = append(badges, sdui.HeaderBadge{Text: askWord, Tone: statusTones[statusWaiting], Waits: needsYou(rec)})
		}
		if needsYou(rec) && (askWord == "" || askHolding(rec)) {
			if word := cmp.Or(landBadge(rec), asks); word != needsYouBadge {
				badges = append(badges, sdui.HeaderBadge{Text: word, Tone: statusTones[statusWaiting], Waits: true})
			}
		}
		if rec.Status == statusError {
			badges = append(badges, sdui.HeaderBadge{Text: failureOf(rec).Badge, Tone: statusTones[statusError]})
		}
		told := len(badges) > 0
		if sc.Review != nil {
			badges = append(badges, reviewBadge(sc.Review))
		}
		if rec.OpenCount > 0 {
			badges = append(badges, headerOpenBadge(rec))
		}
		if sc.Crumb != nil && sc.Crumb.Waits != "" {
			badges = append(badges, sdui.HeaderBadge{Text: sc.Crumb.Waits})
		}
		if pill, ok := reposPill(rec); ok {
			buttons = append(buttons, pill)
		}
		buttons = append(append(buttons, handoffButton(sc.Row, rec)...), fullLogButton(sc)...)
		icon, segments, statusTone := statusIcons[display], headerSegments(sc, display, told), ""
		spent := headerTime(activity, segments, told)
		if l := sc.Row.Landing; l != nil && len(l.MacSegments) > 0 && !needsYou(rec) && rec.Status != statusError {
			icon, segments, statusTone, spent = l.Glyph, l.MacSegments, toneNeutral, ""
		} else if g := tickingRowWords(row, sc.Now).Glyph; g != "" {
			icon = g
		}
		status := display
		if askHolding(rec) {
			status, statusTone = holdingStatus()
		}
		top = sdui.Header(title, sdui.HeaderProps{
			Icon:       icon,
			Meta:       headerMeta(sc, activity),
			Time:       spent,
			Facts:      new(headerMeta(sc, "")),
			Badges:     byUrgency(badges),
			Status:     status,
			StatusTone: cmp.Or(statusTone, statusTones[status]),
			Segments:   segments,
			Details:    headerDetails(sc),
			Context:    headerContext(sc.View.Usage, sc.handoffEnd()),
			Materials:  headerMaterials(sc.View),
			Compact:    true,
			Menu:       withFullLog(sc, headerMenu(sc.Row.menu())),

			WorkingSegment: workingSegment(sc, segments),
		}, buttons...)
		top = sdui.WithID(top, sid)
		if sc.AskPeople {
			top = sdui.WithAskPerson(top, sid, "")
		}
	}
	children := []sdui.Node{top}
	if l := sc.Row.Landing; l != nil && sc.Code == nil && l.Into != "" {
		children = append(children, landingLine(sid, *l))
	}
	return sdui.VStack(append(children, problemRow(sc)...)...)
}

// problemRow is the line under the header of a session that stopped, with what the person can do.
func problemRow(sc screen) []sdui.Node {
	rec := sc.View.Session
	sid, limited := rec.ID, rec.LimitWait.pausing()
	if rec.stuck && rec.handingOff() {
		return []sdui.Node{handoffHalfway(sid)}
	}
	if rec.Status != statusError {
		return nil
	}
	problem := []sdui.Node{sdui.MutedText(failureOf(rec).Line)}
	for _, act := range labelSignIn(failureActions(sid, sc.NeedsAuth, sc.Continue, limited), sc.SignInLabel) {
		problem = append(problem, failureButton(sid, act))
	}
	if limited && !sc.NeedsAuth && !sc.Continue && handoffRefused(rec) == nil {
		problem = append(problem, failureButton(sid, failureAction{ID: recoverContinue, Label: handoffAct, Icon: handoffIcon, action: actContinue}))
	}
	return []sdui.Node{sdui.HStack(problem...)}
}

func headerSegments(sc screen, display string, told bool) []string {
	rec := sc.View.Session
	var word, place string
	switch {
	case sc.Context != nil:
		word = contextLabel
	case told || display == statusIdle || display == statusError:
	case needsYou(rec):
		word = upperFirst(needsYouBadge)
	default:
		word = upperFirst(statusLabels[display])
	}
	if sc.Place != nil {
		place = sc.Place.Text
	}
	return nonEmpty(word, place)
}

// headerMeta is the line of facts of a session. Without the activity it is what a phone shows under the bar.
func headerMeta(sc screen, activity string) string {
	rec, notify := sc.View.Session, notifyLabels[sc.Row.Notify]
	var meta []string
	if h := sc.GateReview; h != nil {
		notify, meta = "", slices.Clone(h.meta())
	}
	meta = append(meta, nonEmpty(afkDetail(rec), notify, activity)...)
	if sc.Code != nil {
		meta = append(meta, nonEmpty(usageLabel(sc.View.Usage))...)
	}
	meta = append(meta, shareParts(sc.Share)...)
	if talk := rec.cardTalk(); talk != nil {
		meta = append(nonEmpty(talk.Card.Title, talk.Card.StepTitle), meta...)
	}
	return strings.Join(meta, " · ")
}

// headerTime is what the bar of a phone says after the segments: the time of the turn, or the state when neither a segment nor a badge says it.
func headerTime(activity string, segments []string, told bool) string {
	same := func(word string) bool { return strings.EqualFold(word, activity) }
	if slices.ContainsFunc(segments, same) {
		return ""
	}
	for _, label := range statusLabels {
		if same(label) {
			if told {
				return ""
			}
			return upperFirst(activity)
		}
	}
	return activity
}

func headerContext(u *harness.UsageUpdate, end int) *sdui.HeaderContext {
	fill, ok := contextFill(u)
	if !ok {
		return nil
	}
	c := sdui.HeaderContext{Fill: fill}
	if contextWarns(u, end) {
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

func modeWord(agentID, mode string, modes []harness.Mode) string {
	if i := slices.IndexFunc(modes, func(m harness.Mode) bool { return m.ID == mode }); i >= 0 {
		return modeLabel(agentID, modes[i])
	}
	return cmp.Or(modeLabels(agentID)[mode], mode)
}

func failureButton(sid string, act failureAction) sdui.Node {
	return forPrompter(sdui.WithAction(sdui.Button(sid+"/"+act.ID, act.Label, act.Icon), act.action))
}

// queueView builds the row of each message once, for the waiting node and for the clients that do not know it.
func queueView(sc screen) sdui.Node {
	rec := sc.View.Session
	sid := rec.ID
	var rows, older []sdui.Node
	add := func(q queuedPrompt, unsure bool, send ...sdui.Node) {
		row := promptRowOf(q, sc.QueueTitles[q.From], unsure)
		buttons := append(send, sdui.WithAction(sdui.Button(sid+"/"+queuePrefix+q.ID, "Remove", "xmark"), actUnqueue))
		rows = append(rows, sdui.WaitingLine(sid+"/waiting/"+q.ID, row, buttons...))
		older = append(older, olderPromptRow(row, buttons))
	}
	for _, q := range rec.Unsure {
		// Only the person sends one again.
		add(q, true, sdui.WithAction(sdui.Button(sid+"/"+queuePrefix+"again/"+q.ID, sendAgainWord, "paperplane"), actSendAgain))
	}
	if head, ok := promptsHead(sc); ok {
		rows, older = append(rows, head), append(older, head)
	}
	for _, q := range sc.Queue {
		if q.AfterTool && !q.Steering && q.From == "" && !q.Relayed && turnActive(rec) {
			add(q, false, sdui.WithAction(sdui.Button(sid+"/"+queuePrefix+"now/"+q.ID, askSendNowWord, "paperplane"), actSendNow))
		} else {
			add(q, false)
		}
	}
	return sdui.Waiting(sid+"/waiting", rows, sdui.VStack(older...))
}

// promptsHead says when the queue goes. Without it each message waits for the tool call and says so itself.
func promptsHead(sc screen) (sdui.Node, bool) {
	rec := sc.View.Session
	active := turnActive(rec)
	switch {
	case len(sc.Queue) == 0, active && !slices.ContainsFunc(sc.Queue, func(q queuedPrompt) bool { return !q.AfterTool || q.Steering }):
		return sdui.Node{}, false
	case slices.ContainsFunc(sc.Queue, func(q queuedPrompt) bool { return q.AskHold != "" }):
		return sdui.HStack(sdui.MutedText(askQueuedHead)), true
	case !active:
		return sdui.HStack(sdui.MutedText(heldNote), sdui.WithAction(sdui.Button(rec.ID+"/"+queuePrefix+"send", "Send queued", "paperplane"), actSendQueued)), true
	}
	return sdui.HStack(sdui.MutedText(queuedNote)), true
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
	contextLabel := ""
	var attachments []sdui.Attachment
	if sc.Code != nil {
		for _, c := range sc.Code.Chips {
			attachments = append(attachments, c.chip)
		}
		if sc.Code.Wiki {
			contextLabel = composerContext(sc)
		}
	}
	modes := modeOptions(v)
	if rec.isAside() || rec.discusses() || rec.quiet() {
		modes = nil
	}
	props := sdui.ComposerProps{
		Placeholder: composerPlaceholder(sc),
		Agent:       agentLabel(rec.Agent),
		Modes:       modes,
		ModesRight:  contract.RightAdmin,
		Mode:        rec.Mode,
		Pickers:     pickers(sc),
		Chip:        composerChip(sc),
		Commands:    commands,
		Attach:      []string{"file", "selection"},
		Attachments: attachments,
		Running:     turnActive(rec),
		Stops:       stopsAtField(sc),
		Steers:      sc.Steers,
		Docked:      docked(sc),
		Context:     contextLabel,
		Draft:       composerDraftNode(rec.oldDraft()),
		Suggestion:  sc.Suggestion,
		Continue:    askContinue(sc),
	}
	askComposerProps(&props, sc.View.AskComposer)
	if sc.Live != nil {
		props.Draft = nil
		return sdui.GiveBack(forPrompter(sdui.Composer(sc.Composer, props)), returnedFields(rec, ""))
	}
	return forPrompter(sdui.Composer(sc.Composer, props))
}

// forPrompter leaves the node out for a person who only reads sessions. The screen is drawn once for all, so the core takes it out. Without the team key it stays, and the press says why.
func forPrompter(n sdui.Node) sdui.Node {
	n.Right = contract.RightAgentPrompt
	return n
}

func stopsAtField(sc screen) bool {
	rec := sc.View.Session
	if sc.Code != nil {
		return turnActive(rec) && !sc.Code.Wiki
	}
	return turnActive(rec) && (rec.isAside() || !stopInMenu(rec))
}

func panelButtons(rec record) []sdui.Node {
	if !turnActive(rec) {
		return nil
	}
	return []sdui.Node{sdui.WithIconOnly(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(rec.ID+"/stop", "Stop", "stop.fill"), actStop), sdui.VariantGhost), stopKey))}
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
	if b, ok := contextButton(sc); ok {
		buttons = append(buttons, b)
	}
	if sc.Code.Back.ID != "" {
		buttons = append(buttons, onTap(sc.Code.Back, sdui.Event(actChatBack)))
	}
	buttons = append(buttons, fullLogButton(sc)...)
	h := sdui.Header(cmp.Or(rec.Title, newSessionLabel), sdui.HeaderProps{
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
	if len(sc.Code.Sessions) > 0 {
		h = onEvent(sdui.WithID(h, rec.ID), sdui.OnSelect, sdui.Event(actChatPick))
		h = onEvent(h, sdui.OnMenu, sdui.Event(actChatNew))
	}
	return h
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
	agent, asks := agentLabel(rec.Agent), asked(sc)
	held := sc.View.AskDock != nil && sc.View.AskDock.Kind == askDockKindHeld
	waits := wayOf(sendFacts{Running: turnActive(rec), Steers: sc.Steers, Queued: held}) == sendWait
	switch {
	case rec.isAside() && !turnActive(rec):
		return asidePlaceholder
	case asks && !waits:
		return "Answer " + agent
	case !asks && sc.Row.Landing != nil && sc.Row.Landing.Hint != "":
		return sc.Row.Landing.Hint
	case waits:
		return "Queue a message"
	case rec.OpenCount > 0:
		return "Message " + agent + withAnswers
	case !messaged(sc):
		return "Message " + agent + firstHint
	}
	return "Message " + agent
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
		if o.Type == harness.ConfigBoolean {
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
	if !finishes(sc.View.Session) {
		return out
	}
	finish := make([]sdui.Option, 0, len(finishChoices))
	for _, c := range finishChoices {
		finish = append(finish, sdui.Option{Value: c.value, Label: c.label})
	}
	return append(append(out,
		sdui.Picker{ID: finishID, Title: "Finish", Help: finishHelp, Value: cmp.Or(sc.View.Session.Finish, finishAsk), Options: finish, Section: sdui.ChipMenuFinish},
		sdui.Picker{ID: handoffID, Title: "Handoff", Help: handoffHelpFor(sc.HandoffRule, windowOf(sc.View.Usage)), Value: cmp.Or(sc.View.Session.Handoff, handoffOff), Options: handoffOptions(sc.HandoffRule, windowOf(sc.View.Usage)), Section: sdui.ChipMenuFinish},
		sdui.Picker{ID: afkID, Title: afkLabel, Help: afkHelp, Value: strconv.FormatBool(sc.View.Session.AFK), Options: toggleOptions, Toggle: true, Section: sdui.ChipMenuFinish},
	), inFinish...)
}

func modeLabels(agentID string) map[string]string {
	if l, ok := agentByID(agentID).(agent.ModeLabeler); ok {
		return l.ModeLabels()
	}
	return nil
}

func modeLabel(agentID string, m harness.Mode) string {
	return cmp.Or(modeLabels(agentID)[m.ID], m.Name, m.ID)
}

func turnActive(rec record) bool {
	return rec.Status == statusRunning || rec.Status == statusWaiting
}

func agentLabel(id string) string {
	return agentByID(id).Label()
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
