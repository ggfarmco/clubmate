package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/landgate"
)

const (
	gatesSection = "agents.gates"

	gatesTreeID    = "gates"
	gateHelpID     = "help"
	gateVerdictsID = "gateVerdicts"
	gateFindingsID = "gateFindings"
	gateLiveID     = "gateLive"
	gateLiveNote   = "Findings show here when it decides; the lander gets them in its transcript."
	gateSheetID    = "gateSheet"
	gateRoundsMax  = 5
	gateWeek       = 7 * 24 * time.Hour

	actGateNew       = "gateNew"
	actGatePause     = "gatePause"
	actGateResume    = "gateResume"
	actGateEdit      = "gateEdit"
	actGateDelete    = "gateDelete"
	actGateReview    = "gateReview"
	actGateLanding   = "gateLanding"
	actGateRepo      = "gateRepo"
	actGateHolds     = "gateHolds"
	actGateSession   = "gateSession"
	actGateWrote     = "gateWrote"
	actGateWroteLike = "gateWroteLike"
	actGateInto      = "gateInto"
	actGateLike      = "gateLike"
	actGateCall      = "gateCall"
	actGateTool      = "gateTool"
	actGateHow       = "gateHow"
	actGateText      = "gateText"
	actGateTest      = "gateTest"
	actGatePick      = "gatePick"
	actGateRounds    = "gateRounds"
	actGatePaused    = "gatePaused"
	actGateCancel    = "gateCancel"
	actGateSave      = "gateSave"
	actGateTrust     = "gateTrust"
	actGateOpenGraph = "gateOpenGraph"
	actGateOpenTaken = "gateOpenTaken"

	gateIcon           = "shield"
	gateLandIcon       = "arrow.triangle.merge"
	gateTrustIcon      = "exclamationmark.circle.fill"
	gateRepoIcon       = "folder"
	gateRepoPrefix     = "gate-repo:"
	gateCardPrefix     = "card:"
	gateTrustID        = "gateTrust"
	gateShortHash      = 6
	gateHelpTitle      = "How gates work"
	gateNoLandings     = "no landings yet"
	gateNoHistory      = "No landings yet. The next landing this gate holds waits for %s."
	gateDeleteText     = "Delete the gate %s on %s? Landings it holds then land without a review. Its verdict history goes too."
	gateDocsOnly       = "a change only in .md files lands without a review"
	gateHolds          = "an agent's landing (git_land)"
	gateRoundsWords    = "of changes, then you decide"
	gateEnds           = "ends approved · changes"
	gateVerdictDoes    = "approves or asks for changes"
	gateTrustTitle     = "%s changed: trust the new version?"
	gateTrustText      = "Until you trust it, the gate runs nothing: a landing it holds is refused, and runs through the new version when its agent calls git_land again."
	gateTrustLost      = "The pinned version wasn't kept, so only the new one can be shown:"
	gateTrustOther     = "Its content changed in a way this card doesn't list; read the file before you trust it."
	gateUnreadable     = "%s can't be read: %s"
	gateTrustAsk       = "Trust this version of %s?"
	gateTrustReview    = "What the gate holds is reviewed by it."
	gateTrustRow       = "Graph changed"
	gateUnreadRow      = "Graph can't be read"
	gateToTrust        = "to trust"
	gateTrustWaits     = "%s · %d waits"
	gateTrustPrefix    = "trust:"
	gateChangedMac     = "graph changed"
	gateChangedPhone   = "Graph changed"
	gateWaitingTrust   = "%d waiting for trust"
	gateSummaryRow     = "summary"
	gateSummaryWord    = "Summary · "
	gateFlakyRowText   = "Flaky · failed once, then passed on the same tree"
	gateFlakyRow       = "flaky"
	gateNoCalls        = "No calls held yet. The next call this gate holds waits for %s."
	gateUngatedAgent   = "%s sessions: tool calls are not gated"
	gateNoCallsShort   = "no calls yet"
	gateDeleteToolText = "Delete the gate %s on %s? Calls it holds then run without a review. Its verdict history goes too."
	gateTrustToolText  = "Until you trust it, the gate runs nothing. Calls it holds wait, and their review runs on the new version once you trust it."
	gatePausedHeld     = "%s · %s"
	gateWaitsWidth     = 230
	gateCheckWidth     = 156
	gateMacWidth       = 128
	gateByCheck        = " · by check"
	gateByCarried      = " · carried"
	gateCheckRunning   = "Running %s"
	gateCheckQueued    = "Waiting: another landing's tests run"
	gateCheckTailLines = 6
	gateRanUngated     = "ran ungated"
	gateReleasedWord   = "released"
	gateAskedSuffix    = " · asked again"
)

var gateHelpFacts = [][2]string{
	{"Holds", "an agent's git_land (Landing), its turn that ends done (Done) or its tool call (Tool call) that a gate matches waits until the gate's graph decides the change (Opus review, built in, by default)"},
	{"Into", "which landings a gate holds: into the default branch, into the parent's branch (the branch Clubmate made it from), into any branch, or into branches like release/* (such a gate also refuses an agent's plain git commit on any branch it matches, its own included); when several gates match, the most specific decides"},
	{"Tool call", "matches an agent's tool call by the tool's name and its input: git push, gh pr create, or Custom (a tool, then starts with, contains or regex); the agent waits inside the call while the graph runs, and changes refuse it with the findings as a message from the gate. It checks a cooperative agent, not a security boundary"},
	{"Done", "matches top-level, child or AFK sessions and what they wrote (plans and specs, any file, nothing required, or files like a glob); until the graph approves, the turn is held: no done, no Needs you, no notification"},
	{"Decided by", "a graph from the repo's main checkout, your own graphs or the built-in ones; the gate pins its content, and a changed file waits until you trust it on the gate's page"},
	{"Rounds", "after the gate's rounds of changes the landing, turn or call waits for you: Land anyway, Accept as done or Run anyway, One more round or Stop, in Agents"},
	{"Docs only", gateDocsOnly},
	{"Only you", "add, change, pause or delete gates; agents can read them"},
}

type gateScreen struct {
	Row      gateRow
	Lines    map[string]string
	Repo     gateRepo
	Graph    *graphs.GateGraphInfo
	GraphErr string
	Pinned   *graphs.GateGraphInfo
	Mac      bool
	History  []gateVerdict
	Picked   string
	Sessions map[string]bool
	Asks     map[string]sdui.Node
	Now      time.Time
	Loc      *time.Location
	Ungated  []string
	// Runs is what a reviewer runs on, for each node whose model its agent does not have.
	Runs map[string]string
}

type gateLook struct {
	Text  string
	Tone  string
	Faint bool
}

type gateVerdictLook struct {
	Word string
	Tone string
	Cell string
	Icon string
}

func gatesSidebar(rows []gateRow, selected string, now time.Time) sdui.Node {
	var items []sdui.TreeItem
	for _, r := range rows {
		if r.State != gateStateTrust {
			continue
		}
		items = append(items, sdui.TreeItem{ID: gateTrustPrefix + r.ID, Label: r.Name, Icon: gateTrustIcon, Tone: toneWarning, Detail: r.trustRowWords(), DetailTone: toneWarning})
	}
	items = append(items, automation.HelpItem(gateHelpTitle))
	for _, g := range gateGroups(rows) {
		repo := sdui.TreeItem{ID: gateRepoPrefix + g.Repo, Label: filepath.Base(g.Repo), Icon: gateRepoIcon, Detail: strconv.Itoa(len(g.Rows)), HasChildren: true, Expanded: true}
		for _, r := range g.Rows {
			repo.Children = append(repo.Children, gateItem(r, now, r.Name))
		}
		items = append(items, repo)
	}
	return sdui.Tree(gatesTreeID, items, cmp.Or(selected, gateHelpID))
}

func gateDock(rows []gateRow, queues []queueRow, now time.Time, unfolded bool) []sdui.TreeItem {
	items := queueDockItems(queues)
	queued := map[string]bool{}
	for _, q := range queues {
		var sessions []string
		for _, e := range q.Entries {
			sessions = append(sessions, e.Session)
		}
		queued[queueGateOf(q.Repo, q.Into, sessions, rows)] = true
	}
	groups := gateGroups(rows)
	var idle []sdui.TreeItem
	for _, g := range groups {
		for _, r := range g.Rows {
			item := gateItem(r, now, dockGateLabel(r.Name))
			item.ID, item.Open, item.Menu = gatePrefix+r.ID, openGate, gateRemoveMenu(r.Name, r.Repo)
			if len(groups) > 1 {
				item.Label = filepath.Base(r.Repo) + " · " + item.Label
			}
			asking, landing := r.landingCounts()
			switch {
			case r.State == gateStateTrust, asking > 0:
				items = append(items, item)
			case queued[r.ID]:
			case landing > 0:
				items = append(items, item)
			default:
				item.Detail, item.DetailFaint = "", false
				idle = append(idle, item)
			}
		}
	}
	help := sdui.TreeItem{ID: dockGateHelp, Label: gateHelpTitle, Icon: "info.circle", Open: openGate}
	if len(idle) == 0 {
		return append(items, help)
	}
	label := fmt.Sprintf(gatesIdle, counted(len(idle), "gate"))
	if len(items) > 0 {
		label = fmt.Sprintf(gatesMore, len(idle), plural(len(idle), "gate", "gates"))
	}
	more := sdui.TreeItem{ID: gatesMoreID, Label: label, Icon: gateIcon, Faint: true, Action: true}
	if unfolded {
		more.Children = append(idle, help)
	}
	return append(items, more)
}

type gateGroup struct {
	Repo string
	Rows []gateRow
}

func gateGroups(rows []gateRow) []gateGroup {
	var out []gateGroup
	for _, r := range rows {
		i := slices.IndexFunc(out, func(g gateGroup) bool { return g.Repo == r.Repo })
		if i < 0 {
			out = append(out, gateGroup{Repo: r.Repo})
			i = len(out) - 1
		}
		out[i].Rows = append(out[i].Rows, r)
	}
	slices.SortStableFunc(out, func(x, y gateGroup) int {
		return cmp.Compare(strings.ToLower(filepath.Base(x.Repo)), strings.ToLower(filepath.Base(y.Repo)))
	})
	return out
}

func gateItem(r gateRow, now time.Time, label string) sdui.TreeItem {
	look := r.look(now)
	return sdui.TreeItem{ID: r.ID, Label: label, Icon: pointIcon(r.Point), Detail: look.Text, DetailTone: look.Tone, DetailFaint: look.Faint, Menu: gateMenu(r)}
}

func (r gateRow) look(now time.Time) gateLook {
	asking, landing := r.landingCounts()
	switch {
	case r.State == gateStateTrust:
		return gateLook{Text: gateToTrust, Tone: "warning"}
	case asking > 0:
		return gateLook{Text: strconv.Itoa(asking) + " asking", Tone: tonePlain}
	case landing > 0 && heldPoint(r.Point):
		return gateLook{Text: r.pausedBeside(r.holdCount()), Tone: toneAccent}
	case landing > 0:
		return gateLook{Text: r.pausedBeside(r.holdCount()), Tone: tonePlain}
	case r.Paused:
		return gateLook{Text: gateStatePaused, Faint: true}
	case r.Last == nil && r.Point == gatePointTurn:
		return gateLook{Text: gateNoTurnsShort, Faint: true}
	case r.Last == nil && r.Point == gatePointTool:
		return gateLook{Text: gateNoCallsShort, Faint: true}
	case r.Last == nil:
		return gateLook{Text: gateNoLandings, Faint: true}
	}
	v := verdictLook(*r.Last, r.Point)
	return gateLook{Text: v.Word + " " + agentsapi.AgeText(r.Last.At, now), Tone: v.Tone}
}

func (r gateRow) trustWaits() []gateLanding {
	if r.State != gateStateTrust {
		return nil
	}
	var out []gateLanding
	for _, l := range r.Landings {
		if l.Trust {
			out = append(out, l)
		}
	}
	return out
}

func (r gateRow) trustRowWords() string {
	if r.Unreadable {
		return gateUnreadRow
	}
	if n := len(r.trustWaits()); n > 0 {
		return fmt.Sprintf(gateTrustWaits, gateTrustRow, n)
	}
	return gateTrustRow
}

func (r gateRow) pausedBeside(count string) string {
	if !r.Paused {
		return count
	}
	return fmt.Sprintf(gatePausedHeld, gateStatePaused, count)
}

func (r gateRow) holdCount() string {
	_, landing := r.landingCounts()
	if heldPoint(r.Point) {
		return heldCount(landing)
	}
	return landingCount(landing)
}

func (r gateRow) newCalls(seen map[string]bool) int {
	n := 0
	for _, l := range r.Landings {
		key := cmp.Or(l.held, l.Lander)
		if l.State != gateStateReview || seen[key] {
			continue
		}
		seen[key] = true
		n++
	}
	return n
}

func (r gateRow) landingCounts() (asking, landing int) {
	for _, l := range r.Landings {
		switch l.State {
		case gateStateNeedsMe:
			asking++
		case gateStateReview:
			landing++
		}
	}
	return asking, landing
}

func gateMenu(r gateRow) []sdui.MenuEntry {
	toggle := sdui.MenuEntry{Action: actGatePause, Label: "Pause"}
	if r.Paused {
		toggle = sdui.MenuEntry{Action: actGateResume, Label: "Resume"}
	}
	return []sdui.MenuEntry{
		toggle,
		{Action: actGateEdit, Label: "Edit"},
		{Action: actGateDelete, Label: "Delete", Confirm: gateDeleteConfirm(r.Name, r.Repo)},
	}
}

func gateDeleteConfirm(name, repo string) string {
	text := gateDeleteText
	switch {
	case strings.HasPrefix(name, gateNameDone):
		text = gateDeleteDoneText
	case strings.HasPrefix(name, gateNameTool):
		text = gateDeleteToolText
	}
	return fmt.Sprintf(text, cmp.Or(name, "gate"), filepath.Base(repo))
}

var releasedWords = map[string]string{byGatePaused: "gate paused", byGateDeleted: "gate deleted", byGateChanged: "gate changed", byChildren: "children still running", byUnchanged: "nothing changed", byUnmatched: "no file matches"}

func verdictLook(v gateVerdict, point string) gateVerdictLook {
	switch {
	case v.Outcome == gateStopped:
		return gateVerdictLook{Word: "stopped by you", Icon: "stop.circle"}
	case v.Outcome == gateRefused:
		return gateVerdictLook{Word: "refused: no turn", Tone: "warning", Cell: "warn", Icon: "xmark.circle"}
	case v.Outcome == gateUngated:
		return gateVerdictLook{Word: gateRanUngated, Tone: "warning", Cell: "warn", Icon: "exclamationmark.triangle"}
	case v.Outcome == gateAskedAgain:
		return gateVerdictLook{Word: "you: land" + gateAskedSuffix, Tone: "accent", Icon: "arrow.clockwise"}
	case v.Outcome == gateReleased:
		return gateVerdictLook{Word: gateReleasedWord + ": " + releasedWords[v.By], Tone: "warning", Cell: "warn", Icon: "lock.open"}
	case v.By == landgate.ByDocs:
		return gateVerdictLook{Word: "docs only", Icon: "doc.text"}
	case v.By == landgate.ByUser && point == gatePointTurn:
		return gateVerdictLook{Word: "you: done", Tone: "accent", Icon: "person"}
	case v.By == landgate.ByUser && point == gatePointTool:
		return gateVerdictLook{Word: "you: run", Tone: "accent", Icon: "person"}
	case v.By == landgate.ByUser:
		return gateVerdictLook{Word: "you: land", Tone: "accent", Icon: "person"}
	case v.By == landgate.ByCheck && v.Outcome == gateChanges:
		return gateVerdictLook{Word: gateChanges + gateByCheck, Tone: "warning", Cell: "warn", Icon: "exclamationmark.triangle"}
	case v.By == landgate.ByCheck:
		return gateVerdictLook{Word: gateApproved + gateByCheck, Tone: "success", Cell: "ok", Icon: "checkmark"}
	case v.By == landgate.ByCarried:
		return gateVerdictLook{Word: gateApproved + gateByCarried, Tone: "success", Cell: "ok", Icon: "checkmark"}
	case v.Outcome == gateChanges:
		return gateVerdictLook{Word: "changes", Tone: "warning", Cell: "warn", Icon: "exclamationmark.triangle"}
	}
	return gateVerdictLook{Word: "approved", Tone: "success", Cell: "ok", Icon: "checkmark"}
}

func verdictCell(mac bool, look gateVerdictLook) sdui.Cell {
	cell := sdui.Cell{Text: look.Word, Tone: look.Cell, Wrap: true}
	if mac {
		cell.Text, cell.Detail = macVerdict(look.Word)
	}
	return cell
}

// macVerdict is the verdict of a history row on the Mac: the reason of a compound one stands under it, so no part breaks.
func macVerdict(word string) (string, string) {
	if reason, ok := strings.CutPrefix(word, gateReleasedWord+": "); ok {
		if reason == releasedWords[byChildren] {
			reason = "children running"
		}
		return upperFirst(gateReleasedWord), upperFirst(reason)
	}
	if outcome, ok := strings.CutSuffix(word, gateAskedSuffix); ok {
		return upperFirst(outcome), "Asked again"
	}
	return upperFirst(word), ""
}

func gatesHelp(rows []gateRow) sdui.Node {
	button := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(gateHelpID+"/"+actGateNew, "New gate", "plus"), actGateNew), sdui.VariantPrimary), "cmd+n")
	header := sdui.Header("Gates", sdui.HeaderProps{Icon: automation.HelpIcon, Meta: gatesCount(rows)}, button)
	return sdui.VStack(header, sdui.Scroll(automation.Facts(gateHelpFacts)))
}

func gatesCount(rows []gateRow) string {
	if len(rows) == 0 {
		return "no gates in this workspace yet: nothing an agent does here waits for a review"
	}
	parts := []string{counted(len(rows), "gate")}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.State]++
	}
	for _, s := range []string{gateStatePaused, gateStateReview, gateStateNeedsMe} {
		if counts[s] > 0 {
			parts = append(parts, strconv.Itoa(counts[s])+" "+strings.ReplaceAll(s, "-", " "))
		}
	}
	return strings.Join(parts, " · ")
}

func gateMain(sc gateScreen) sdui.Node {
	r := sc.Row
	var badges []sdui.HeaderBadge
	if r.Paused {
		paused := sdui.HeaderBadge{Text: gateStatePaused}
		if held := r.holdCount(); held != "" {
			paused.Text = r.pausedBeside(held)
			if heldPoint(r.Point) {
				paused.Tone = toneAccent
			}
		}
		badges = append(badges, paused)
	}
	if r.State == gateStateTrust {
		badges = append(badges, sdui.HeaderBadge{Text: gateToTrust, Tone: "warning"})
	}
	if asking, _ := r.landingCounts(); asking > 0 {
		badges = append(badges, sdui.HeaderBadge{Text: "needs you", Tone: "warning"})
	}
	actions := []sdui.Node{
		automation.ActionNode(r.ID, gatePauseAction(r.Paused)),
		automation.ActionNode(r.ID, automation.DetailAction{Action: actGateEdit, Label: "Edit", Icon: "pencil", Variant: sdui.VariantSecondary, Shortcut: "e"}),
		automation.ActionNode(r.ID, automation.DetailAction{Action: actGateDelete, Label: "Delete", Icon: "trash", Variant: sdui.VariantDanger, Shortcut: "cmd+delete", Confirm: gateDeleteConfirm(r.Name, r.Repo)}),
	}
	header := sdui.Header(r.Name, sdui.HeaderProps{Icon: pointIcon(r.Point), Meta: gateMeta(sc), Badges: badges}, actions...)
	var body []sdui.Node
	if r.State == gateStateTrust {
		body = append(body, trustCard(sc))
	}
	body = append(body, gateFacts(sc))
	for _, label := range sc.Ungated {
		body = append(body, sdui.MutedText(fmt.Sprintf(gateUngatedAgent, label)))
	}
	rows, picked := gateTableRows(sc)
	if len(rows) == 0 {
		empty := gateNoHistory
		switch r.Point {
		case gatePointTurn:
			empty = gateNoTurns
		case gatePointTool:
			empty = gateNoCalls
		}
		body = append(body, sdui.MutedText(fmt.Sprintf(empty, graphTitle(sc.Graph, r.Graph))))
		return sdui.VStack(header, sdui.Scroll(sdui.VStack(body...)))
	}
	columns := []sdui.Column{
		{ID: "when", Title: "When", Width: 110},
		{ID: "verdict", Title: "Verdict", Width: 90},
		{ID: "landing", Title: "Landing"},
		{ID: "into", Title: "Into", Width: 120, Truncate: "middle", Priority: 1},
	}
	if sc.Mac {
		columns[1].Width = gateMacWidth
	}
	if slices.ContainsFunc(sc.History, func(v gateVerdict) bool { return v.By == landgate.ByCheck }) {
		columns[1].Width = gateCheckWidth
	}
	if heldPoint(r.Point) {
		verdict := columns[1]
		if slices.ContainsFunc(r.Landings, func(l gateLanding) bool { return l.Wait != "" }) {
			verdict.Width = gateWaitsWidth
		}
		columns = []sdui.Column{columns[0], verdict, {ID: "landing", Title: "Held", Truncate: "tail"}}
	}
	body = append(body, sdui.MutedText(weekLine(sc.History, sc.Now, r.Point)), sdui.WithAction(sdui.Table(gateVerdictsID, columns, rows, picked, sdui.Sort{}), "select"))
	if card, ok := liveCard(sc, picked); ok {
		body = append(body, card)
	} else if card, ok := findingsCard(sc, picked); ok {
		body = append(body, card)
	}
	return sdui.VStack(header, sdui.Scroll(sdui.VStack(body...)))
}

func gateFacts(sc gateScreen) sdui.Node {
	r := sc.Row
	holds, match := gateHolds, matchWords(r.Into, sc.Repo.Branch)
	switch r.Point {
	case gatePointTurn:
		holds, match = gateHoldsDone, doneMatchWords(r.Sessions, r.Wrote)
	case gatePointTool:
		holds, match = gateHoldsTool, toolMatchWords(r.gateConfig)
	}
	rows := []sdui.Node{
		automation.Property("Repo", filepath.Base(r.Repo), tildePath(r.Repo)),
		automation.Property("Holds", holds, ""),
		automation.Property("Match", match, ""),
		sdui.HStack(sdui.MutedText("Graph"), graphFact(sc)),
		automation.Property("Rounds", roundsWords(r.Rounds), ""),
	}
	if !heldPoint(r.Point) {
		rows = append(rows, automation.Property("Docs only", gateDocsOnly, ""))
	}
	return automation.Properties(rows...)
}

func matchWords(into, branch string) string {
	branch = cmp.Or(branch, "the default branch")
	switch {
	case into == gateIntoDefault:
		return "landings into " + branch + ", the default branch"
	case into == gateIntoBase:
		return "landings into the parent's branch, the branch Clubmate made the worktree from; a branch made with git has none"
	case into == gateIntoAny:
		return "every landing: into " + branch + ", into a parent's branch, and a child's merge into its parent's branch"
	case isGlob(into):
		return "landings into a branch like " + into
	}
	return "landings into " + into
}

func graphFact(sc gateScreen) sdui.Node {
	r := sc.Row
	if sc.Graph == nil {
		return sdui.MutedText(fmt.Sprintf(gateUnreadable, r.Graph, cmp.Or(sc.GraphErr, "no such graph")))
	}
	g := *sc.Graph
	head := []sdui.Node{sdui.Text(graphTitle(sc.Graph, r.Graph)), sdui.MutedText(originWords(g.From, r.Repo) + " · pinned " + shortHash(r.Pin))}
	if sc.Mac {
		head = append(head, gateGraphButton(r.ID))
	}
	lines := []sdui.Node{sdui.HStack(head...)}
	for i, n := range g.Nodes {
		lines = append(lines, sdui.HStack(sdui.MutedText(strconv.Itoa(i+1)), sdui.Text(n.Title), sdui.MutedText(nodeDoes(n))))
		if runs := sc.Runs[n.ID]; runs != "" {
			lines = append(lines, sdui.MutedText("Runs on "+runs+", from Agent roles"))
		}
	}
	lines = append(lines, sdui.MutedText(gateEnds))
	return sdui.VStack(lines...)
}

func nodeDoes(n graphs.GateNodeInfo) string {
	if n.Step {
		return "step · " + n.Command
	}
	parts := []string{"agent"}
	if n.Model != "" {
		parts = append(parts, n.Model)
	}
	if n.Effort != "" {
		parts = append(parts, n.Effort+" effort")
	}
	if n.Verdict {
		parts = append(parts, gateVerdictDoes)
	}
	return strings.Join(parts, " · ")
}

func graphTitle(g *graphs.GateGraphInfo, name string) string {
	if g == nil {
		return name
	}
	return cmp.Or(g.Title, g.Name)
}

func originWords(from, repo string) string {
	switch from {
	case graphs.FromBuiltin:
		return "built in"
	case graphs.FromUser:
		return "yours"
	}
	return "in " + filepath.Base(repo)
}

func shortHash(h string) string {
	return h[:min(len(h), gateShortHash)]
}

func gateGraphButton(target string) sdui.Node {
	return automation.ActionNode(target, automation.DetailAction{Action: actGateOpenGraph, Label: "Open graph", Variant: sdui.VariantGhost})
}

func gatePauseAction(paused bool) automation.DetailAction {
	if paused {
		return automation.DetailAction{Action: actGateResume, Label: "Resume", Icon: "play", Variant: sdui.VariantSecondary, Shortcut: "p"}
	}
	return automation.DetailAction{Action: actGatePause, Label: "Pause", Icon: "pause", Variant: sdui.VariantSecondary, Shortcut: "p"}
}

func gateMeta(sc gateScreen) string {
	if sc.Row.State == gateStateTrust {
		return trustMeta(sc)
	}
	var parts []string
	if sc.Row.Last != nil {
		parts = append(parts, "last: "+verdictLook(*sc.Row.Last, sc.Row.Point).Word+" "+ago(sc.Row.Last.At, sc.Now))
	}
	reviewing := 0
	for _, l := range sc.Row.Landings {
		if l.State == gateStateReview && l.WaitsOn == "" {
			reviewing++
		}
	}
	if reviewing > 0 {
		parts = append(parts, strconv.Itoa(reviewing)+" reviewing")
	}
	return strings.Join(parts, " · ")
}

func trustMeta(sc gateScreen) string {
	if !sc.Mac {
		return gateChangedPhone + " · " + filepath.Base(sc.Row.Repo)
	}
	meta := gateChangedMac
	if sc.Graph != nil && !sc.Graph.Changed.IsZero() {
		meta += " " + ago(sc.Graph.Changed, sc.Now)
	}
	if n := len(sc.Row.trustWaits()); n > 0 {
		meta += " · " + fmt.Sprintf(gateWaitingTrust, n)
	}
	return meta
}

func roundsWords(n int) string {
	return counted(n, "round") + " " + gateRoundsWords
}

func weekLine(history []gateVerdict, now time.Time, point string) string {
	counts := map[string]int{}
	total := 0
	for _, v := range history {
		if now.Sub(v.At) > gateWeek {
			break
		}
		counts[strings.TrimSuffix(strings.TrimSuffix(verdictLook(v, point).Word, gateByCheck), gateByCarried)]++
		total++
	}
	if total == 0 {
		return "History · none in the last 7 days"
	}
	parts := []string{"History · last 7 days"}
	for _, w := range []string{"approved", "changes", "docs only", "you: land", "you: done", "you: run", gateRanUngated, "refused: no turn"} {
		if counts[w] > 0 {
			parts = append(parts, w+" "+strconv.Itoa(counts[w]))
		}
	}
	return strings.Join(parts, " · ")
}

func gateRowID(at time.Time, open string) string {
	return strconv.FormatInt(at.UnixNano(), 10) + "/" + open
}

func gateRowSession(rowID string) string {
	_, sid, _ := strings.Cut(rowID, "/")
	return sid
}

func gateTableRows(sc gateScreen) ([]sdui.TableRow, string) {
	when := func(t time.Time) string { return t.In(sc.Loc).Format("Jan 2 15:04") }
	var rows []sdui.TableRow
	ids := map[string]bool{}
	done := heldPoint(sc.Row.Point)
	tool := sc.Row.Point == gatePointTool
	add := func(id string, cells []sdui.Cell) {
		if done {
			cells = cells[:3]
		}
		if !ids[id] {
			ids[id] = true
			rows = append(rows, sdui.TableRow{ID: id, Cells: cells})
		}
	}
	for _, l := range sc.Row.Landings {
		landing := landingWords(l.Title, l.Source, l.Round, len(l.Findings))
		switch {
		case tool:
			landing = roundFirst(l.Round, heldCallWords(l.Title, l.Call, l.Caption))
		case done:
			landing = roundFirst(l.Round, landingWords(l.Title, l.Source, 0, len(l.Findings)))
		}
		word, tone, link, open := "reviewing", "warn", "Open review", l.open()
		switch {
		case l.State == gateStateNeedsMe && done:
			word, link = landingAsking, "Open session"
		case l.State == gateStateNeedsMe:
			word, link = "needs you", "Open landing"
		case l.WaitsOn != "":
			word, tone = l.Wait, ""
		case l.Wait != "":
			word = l.Wait
		}
		add(l.rowID(), []sdui.Cell{{Text: when(l.Since)}, {Text: word, Tone: tone}, sessionLink(sc, landing, open, link, l.State == gateStateNeedsMe), {Text: l.Into}})
	}
	for _, v := range sc.History {
		look := verdictLook(v, sc.Row.Point)
		round := v.Round
		if v.By == landgate.ByDocs {
			round = 0
		}
		landing := landingWords(v.Title, v.Source, round, len(v.Findings))
		switch {
		case tool:
			landing = roundFirst(round, heldCallWords(v.Title, v.Call))
		case v.By == landgate.ByUser && v.Outcome == gateApproved && v.Round > 0:
			landing = cmp.Or(v.Title, v.Source, "the staged change") + " · after " + counted(v.Round, "round")
		case done:
			landing = roundFirst(round, landingWords(v.Title, v.Source, 0, len(v.Findings)))
		}
		add(gateRowID(v.At, v.Reviewer), []sdui.Cell{{Text: when(v.At)}, verdictCell(sc.Mac, look), sessionLink(sc, landing, v.Reviewer, "Open review", false), {Text: v.Into}})
		if v.Summary != "" && v.Outcome == gateApproved && (v.By == landgate.ByReviewer || v.By == landgate.ByCarried) {
			id := gateRowID(v.At, gateSummaryRow)
			ids[id] = true
			cells := []sdui.Cell{{}, {}, {Text: gateSummaryWord + v.Summary}, {}}
			if done {
				cells = cells[:3]
			}
			rows = append(rows, sdui.TableRow{ID: id, Depth: 1, Muted: true, Cells: cells})
		}
		if v.Flaky != "" {
			id := gateRowID(v.At, gateFlakyRow)
			ids[id] = true
			rows = append(rows, sdui.TableRow{ID: id, Depth: 1, Muted: true, Cells: []sdui.Cell{{}, {}, {Text: gateFlakyRowText, Wrap: true}, {}}})
		}
	}
	picked := sc.Picked
	if !ids[picked] {
		picked = ""
	}
	return rows, picked
}

func landingWords(title, source string, round, findings int) string {
	parts := []string{cmp.Or(title, source, "the staged change")}
	if round > 0 {
		parts = append(parts, "round "+strconv.Itoa(round))
	}
	if findings > 0 {
		parts = append(parts, counted(findings, "finding"))
	}
	return strings.Join(parts, " · ")
}

func roundFirst(round int, text string) string {
	if round < 2 {
		return text
	}
	return "round " + strconv.Itoa(round) + " · " + text
}

func heldCallWords(title, call string, more ...string) string {
	call, _, _ = strings.Cut(strings.TrimSpace(call), "\n")
	parts := []string{}
	for _, p := range append([]string{title, call}, more...) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return cmp.Or(strings.Join(parts, " · "), "a tool call")
}

func sessionLink(sc gateScreen, text, sid, label string, landing bool) sdui.Cell {
	if sid == "" || !sc.Sessions[sid] {
		return sdui.Cell{Text: text}
	}
	action := actGateReview
	if landing {
		action = actGateLanding
	}
	return sdui.Cell{Text: text, Action: action, Label: label}
}

func findingsCard(sc gateScreen, picked string) (sdui.Node, bool) {
	if picked == "" {
		return sdui.Node{}, false
	}
	at, _, _ := strings.Cut(picked, "/")
	i := slices.IndexFunc(sc.History, func(v gateVerdict) bool { return strconv.FormatInt(v.At.UnixNano(), 10) == at })
	if i < 0 {
		return sdui.Node{}, false
	}
	v := sc.History[i]
	open := v.Reviewer != "" && sc.Sessions[v.Reviewer]
	if len(v.Findings) == 0 && len(v.Deferred) == 0 && v.Summary == "" && v.Flaky == "" && !open {
		return sdui.Node{}, false
	}
	look := verdictLook(v, sc.Row.Point)
	title := look.Word
	if v.Round > 0 {
		title = "Round " + strconv.Itoa(v.Round) + " · " + look.Word
	}
	subject := cmp.Or(v.Source, "the staged change") + " → " + v.Into
	switch sc.Row.Point {
	case gatePointTurn:
		subject = cmp.Or(v.Title, sc.Row.Name)
	case gatePointTool:
		subject = heldCallWords(v.Title, v.Call)
	}
	lines := []sdui.Node{sdui.Text(title), sdui.MutedText(subject)}
	for _, f := range v.Findings {
		lines = append(lines, findingLines(f)...)
	}
	if len(v.Deferred) > 0 {
		lines = append(lines, sdui.MutedText("Deferred: "+strings.Join(v.Deferred, " · ")))
	}
	if v.Flaky != "" {
		lines = append(lines, findingLines(v.Flaky)...)
	}
	if v.Summary != "" {
		lines = append(lines, sdui.MutedText(gateSummaryWord+v.Summary))
	}
	if open {
		lines = append(lines, sdui.HStack(sdui.Spacer(), gateCardButton(v.Reviewer, actGateReview, landingOpenReview, landingOpenKey)))
	}
	return sdui.WithID(sdui.Card("neutral", look.Icon, lines...), gateFindingsID), true
}

func (l gateLanding) open() string {
	if l.State == gateStateNeedsMe {
		return l.Lander
	}
	return l.Reviewer
}

func (l gateLanding) rowID() string {
	return gateRowID(l.Since, l.open())
}

func liveCard(sc gateScreen, picked string) (sdui.Node, bool) {
	i := slices.IndexFunc(sc.Row.Landings, func(l gateLanding) bool {
		return (l.State == gateStateReview || l.Ask != "") && (picked == "" || l.rowID() == picked)
	})
	if i < 0 {
		return sdui.Node{}, false
	}
	l := sc.Row.Landings[i]
	state, tone := gateStateReview, "accent"
	switch {
	case l.Ask != "":
		state, tone = landingAsking, toneWarning
	case l.WaitsOn != "":
		state, tone = l.Wait, "neutral"
	case l.Wait != "":
		state, tone = l.Wait, toneWarning
	}
	title := fmt.Sprintf(reviewRoundLabel, max(l.Round, 1))
	title = strings.TrimSuffix(title, " review") + " · " + state
	subject := landReview{Into: l.Into, Source: l.Source}.subject()
	switch sc.Row.Point {
	case gatePointTurn:
		subject = cmp.Or(l.Title, sc.Row.Name)
	case gatePointTool:
		subject = heldCallWords(l.Title, l.Call)
	}
	subject += " · " + elapsed(sc.Now.Sub(l.Since))
	lines := []sdui.Node{sdui.Text(title), sdui.MutedText(subject)}
	ask, asks := sc.Asks[l.Run]
	switch {
	case l.Ask != "":
		lines = append(lines, sdui.WithTone(sdui.Text(l.Ask), toneWarning))
	case sc.Lines[l.Reviewer] != "":
		lines = append(lines, sdui.Text(sc.Lines[l.Reviewer]))
	case l.check != "":
		lines = append(lines, sdui.Text(l.check))
	case l.WaitsOn != "":
		for _, f := range l.Findings {
			lines = append(lines, sdui.Text("· "+f))
		}
	}
	if !asks && l.WaitsOn == "" {
		note := gateLiveNote
		if heldPoint(sc.Row.Point) {
			note = gateLiveNoteDone
		}
		lines = append(lines, sdui.MutedText(note))
	}
	var buttons []sdui.Node
	if sc.Sessions[l.Reviewer] {
		buttons = append(buttons, gateCardButton(l.Reviewer, actGateReview, landingOpenReview, landingOpenKey))
	}
	if sc.Sessions[l.Lander] {
		label := "Open landing"
		if heldPoint(sc.Row.Point) {
			label = "Open session"
		}
		buttons = append(buttons, gateCardButton(l.Lander, actGateLanding, label, ""))
	}
	if len(buttons) > 0 {
		lines = append(lines, sdui.WithGap(sdui.HStack(append([]sdui.Node{sdui.Spacer()}, buttons...)...), openGap))
	}
	card := sdui.WithID(sdui.Card(tone, landingIcon, lines...), gateLiveID)
	if asks && l.Ask != "" {
		return sdui.VStack(card, ask), true
	}
	return card, true
}

func gateCardButton(sid, action, label, key string) sdui.Node {
	return automation.ActionNode(sid, automation.DetailAction{Action: action, Label: label, Variant: sdui.VariantSecondary, Shortcut: key})
}

func roundOptions(current int) []sdui.Option {
	out := make([]sdui.Option, 0, gateRoundsMax+1)
	for n := 1; n <= max(gateRoundsMax, current); n++ {
		if n > gateRoundsMax && n != current {
			continue
		}
		out = append(out, sdui.Option{Value: strconv.Itoa(n), Label: strconv.Itoa(n)})
	}
	return out
}

func checkLine(step graphs.GateStep) string {
	if step.Waiting {
		return gateCheckQueued
	}
	return fmt.Sprintf(gateCheckRunning, step.Command)
}

func findingLines(f string) []sdui.Node {
	head, tail, ok := strings.Cut(f, gateCheckTail)
	if !ok {
		return []sdui.Node{sdui.Text("· " + f)}
	}
	return []sdui.Node{sdui.Text("· " + head), sdui.WithLines(sdui.MonoText(strings.TrimSuffix(tail, gateCheckFence)), gateCheckTailLines)}
}
