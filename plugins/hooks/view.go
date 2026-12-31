package main

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/hooks/claudehooks"
)

const (
	treeID      = "events"
	tableID     = "hooks"
	searchID    = "search"
	projectID   = "project"
	groupPrefix = "group:"

	actEdit   = "edit"
	actToggle = "toggle"
	actDelete = "delete"
	actReveal = "reveal"
	actNvim   = "nvim"
	actAllow  = "allow"
	actSave   = "save"

	keyNew    = "cmd+n"
	keyEdit   = "e"
	keyToggle = "p"
	keyDelete = "cmd+delete"
	keySave   = "cmd+return"
	keyReveal = "cmd+shift+r"

	lockGlyph    = "🔒"
	onGlyph      = "●"
	offGlyph     = "○"
	trustGlyph   = "▲"
	dotGlyph     = "●"
	maxCellRunes = 160
	wordYours    = "Yours · edit here"
	wordElsewhr  = "Set elsewhere · read-only"
	wordNoneElse = "None from plugins, managed settings or Clubmate."
	wordNoYours  = "No hooks of yours here."
	wordCommand  = "command"

	colOn      = "on"
	colMatcher = "matcher"
	colRuns    = "runs"
	colFrom    = "from"
	colTimeout = "timeout"
	colDoes    = "does"
	colWhat    = "what"
	colLast    = "last"

	stripGap = 8
)

type page struct {
	reply   ListReply
	params  sdui.Params
	event   string
	openIn  string
	openTip string
	now     time.Time
}

var claudeCaptions = map[string]string{
	"SessionStart":      "When a session starts or resumes.",
	"UserPromptSubmit":  "When you send a prompt, before Claude reads it.",
	"PreToolUse":        "Before a tool call runs. A hook can block the call.",
	"PermissionRequest": "When Claude asks for permission to run a tool.",
	"PostToolUse":       "After a tool call finished.",
	"PostToolBatch":     "After a batch of tool calls finished, before the next model call.",
	"Notification":      "When Claude Code sends a notification.",
	"SubagentStop":      "When a subagent finishes.",
	"Stop":              "When Claude finishes a turn.",
	"PreCompact":        "Before the conversation is compacted.",
	"SessionEnd":        "When a session ends.",
}

const (
	observerHint = "A script gets the event as JSON on stdin; an action is a trigger of the workspace."
	decisionHint = `The script gets the request as JSON on stdin and prints {"decision": "allow", "deny", "ask" or "defer", "reason": "…"}. It has 5 seconds.`
)

var clubCaptions = map[string]string{
	eventCreated:  "After git worktree add, in the new worktree. A script that fails or times out removes the worktree; the operation fails with the end of the output.",
	eventRemoving: "Before a worktree is removed. A script that fails stops the removal.",
	eventProject:  "After a folder is added to a workspace.",
	eventSession:  "When a new agent session starts.",
	eventTurn:     "When an agent turn ends.",
	eventLanded:   "After a branch landed in another one.",

	eventSecretAsked:   "Before a stored secret is used or a key signs. The script can allow, deny or ask; when it fails, Clubmate asks you.",
	eventSecretUsed:    "After Clubmate allowed the use of a stored secret.",
	eventSecretDenied:  "After you, a hook or a rule refused the use of a stored secret.",
	eventSecretLeak:    "When the value of a stored secret came up in a transcript and was masked.",
	eventSecretChanged: "After a stored secret, its rules or its grants changed.",
}

var clubHints = map[string]string{
	eventCreated:  ".clubmate/worktree-include lists files to copy into a new worktree; .clubmate/setup.sh runs after the copy. Both go to git for the team.",
	eventRemoving: ".clubmate/teardown.sh runs before the worktree goes. It goes to git for the team.",
	eventProject:  "A script runs in the added folder; an action is a trigger of the workspace.",
	eventSession:  "A script runs in the session's worktree; an action is a trigger of the workspace.",
	eventTurn:     "A script runs in the session's worktree; an action is a trigger of the workspace.",
	eventLanded:   "A script runs in the repo; an action is a trigger of the workspace.",

	eventSecretAsked:   decisionHint,
	eventSecretUsed:    observerHint,
	eventSecretDenied:  observerHint,
	eventSecretLeak:    observerHint,
	eventSecretChanged: observerHint,
}

var claudeHints = map[string]string{
	"UserPromptSubmit": "A hook here runs each time you send a prompt: a command or a prompt, saved to user, project or local.",
}

func readOnly(r Row) bool { return !r.Manageable }

func sourceWord(r Row) string {
	switch r.Source {
	case string(claudehooks.SourceClubmate):
		return "Clubmate"
	case sourceMac:
		return "this Mac"
	}
	return r.Source
}

func yours(r Row) bool {
	switch claudehooks.Source(r.Source) {
	case claudehooks.SourceUser, claudehooks.SourceProject, claudehooks.SourceLocal:
		return true
	}
	return false
}

func firstLine(s string) string {
	for line := range strings.Lines(s) {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func scriptLine(s string) string {
	for line := range strings.Lines(s) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return firstLine(s)
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + one + "s"
}

func rowMatches(r Row, q string) bool {
	if q == "" {
		return true
	}
	for _, field := range []string{r.Matcher, r.Text, r.Path, r.Source, r.Kind, r.What} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

func shownRows(ev EventRow, q string) []Row {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || strings.Contains(strings.ToLower(ev.Name), q) {
		return ev.Hooks
	}
	var out []Row
	for _, r := range ev.Hooks {
		if rowMatches(r, q) {
			out = append(out, r)
		}
	}
	return out
}

func eventShown(ev EventRow, q string) bool {
	return strings.TrimSpace(q) == "" || len(shownRows(ev, q)) > 0
}

func trustEvents(reply ListReply) map[string]bool {
	out := map[string]bool{}
	for _, ev := range reply.Events {
		for _, r := range ev.Hooks {
			if r.NeedsTrust {
				out[ev.ID] = true
			}
		}
	}
	return out
}

func findEvent(reply ListReply, id string) (EventRow, bool) {
	i := slices.IndexFunc(reply.Events, func(e EventRow) bool { return e.ID == id })
	if i < 0 {
		return EventRow{}, false
	}
	return reply.Events[i], true
}

func builtinEvents(reply ListReply) []string {
	var out []string
	for _, ev := range reply.Events {
		if slices.ContainsFunc(ev.Hooks, func(r Row) bool { return r.Source == string(claudehooks.SourceClubmate) }) {
			out = append(out, ev.Name)
		}
	}
	return out
}

func withOn(n sdui.Node, event string, a sdui.Action) sdui.Node {
	n.On = map[string]sdui.Action{event: a}
	return n
}

func showIf(n sdui.Node, expr string) sdui.Node {
	n.ShowIf = sdui.Expr(expr)
	return n
}

// place is this page with one thing of it changed: what is picked is in the address of the page, so each window has its own.
func (p page) place(change map[string]any) sdui.Action {
	params := map[string]any{}
	for name, value := range p.params {
		params[name] = value
	}
	for name, value := range change {
		params[name] = value
	}
	return sdui.Action{Do: sdui.DoReplace, Route: routeList, Params: params}
}

func (p page) edit(params map[string]any) sdui.Action {
	params[paramProject] = p.reply.Project
	return sdui.Action{Do: sdui.DoPresent, Route: routeEdit, Params: params}
}

func (p page) press(action string, r Row) sdui.Action {
	a := sdui.Event(action)
	a.Value = map[string]any{paramProject: p.reply.Project, paramHook: r.ID, valueSeen: seenOf(r)}
	return a
}

func (p page) view() sdui.Node {
	return sdui.Split("horizontal", p.sidebar(), p.main())
}

func (p page) sidebar() sdui.Node {
	search := withOn(sdui.WithLive(sdui.TextField(searchID, p.params[paramSearch], "Search hooks")), sdui.OnChange, p.place(map[string]any{paramSearch: sdui.X("field('" + searchID + "')")}))
	parts := []sdui.Node{search, p.projectLine()}
	if box := trustBox(p.reply); box.Type != "" {
		parts = append(parts, box)
	}
	tree := withOn(sdui.Tree(treeID, p.groups(), p.event), sdui.OnSelect, p.place(map[string]any{paramEvent: sdui.X("item.id"), paramHook: ""}))
	return sdui.VStack(append(parts, tree)...)
}

func (p page) projectLine() sdui.Node {
	switch {
	case len(p.reply.Projects) > 1:
		options := make([]sdui.Option, 0, len(p.reply.Projects))
		for _, folder := range p.reply.Projects {
			options = append(options, sdui.Option{Value: folder, Label: filepath.Base(folder)})
		}
		pick := withOn(sdui.Select(projectID, options, p.reply.Project), sdui.OnChange, p.place(map[string]any{paramProject: sdui.X("field('" + projectID + "')"), paramHook: ""}))
		return sdui.HStack(sdui.MutedText("Project"), pick)
	case p.reply.Project != "":
		return sdui.HStack(sdui.MutedText("Project"), sdui.Text(filepath.Base(p.reply.Project)))
	}
	return sdui.MutedText("This workspace has no project folder.")
}

func trustBox(reply ListReply) sdui.Node {
	if len(reply.NeedsTrust) == 0 {
		return sdui.Node{}
	}
	count := 0
	var rows []sdui.Node
	for _, tr := range reply.NeedsTrust {
		if tr.Mac {
			for _, event := range tr.Changed {
				count++
				name := event
				if ev, ok := clubEventByID(event); ok {
					name = ev.Name
				}
				rows = append(rows, trustRow(allowNode("box", allowArgs{Event: event}), "Script changed", "this Mac · "+name))
			}
			continue
		}
		count++
		names := make([]string, 0, len(tr.Changed))
		for _, c := range tr.Changed {
			names = append(names, filepath.Base(c))
		}
		label := filepath.Base(tr.Repo)
		if len(names) > 0 {
			label += " · " + strings.Join(names, " · ")
		}
		rows = append(rows, trustRow(allowNode("box", allowArgs{Project: tr.Repo}), ".clubmate/ changed", label))
	}
	head := sdui.HStack(sdui.WithTone(sdui.StrongText("Needs trust"), "warning"), sdui.WithTone(sdui.Text(strconv.Itoa(count)), "warning"))
	return sdui.Card("warning", "exclamationmark.triangle", append([]sdui.Node{head}, rows...)...)
}

func trustRow(allow sdui.Node, head, label string) sdui.Node {
	return sdui.VStack(sdui.Text(head), sdui.MutedText(label), sdui.HStack(sdui.Spacer(), allow))
}

func allowAction(target allowArgs) sdui.Action {
	a := sdui.Event(actAllow)
	a.Value = map[string]any{paramProject: target.Project, paramEvent: target.Event}
	return a
}

func allowNode(place string, target allowArgs) sdui.Node {
	id := strings.Join([]string{actAllow, place, target.Project, target.Event}, "/")
	return withOn(sdui.WithVariant(sdui.Button(id, "Allow", ""), sdui.VariantSecondary), sdui.OnTap, allowAction(target))
}

func (p page) groups() []sdui.TreeItem {
	reply, search := p.reply, p.params[paramSearch]
	trust := trustEvents(reply)
	groups := []struct{ id, label string }{{groupClaude, "Claude Code"}, {groupClubmate, "Clubmate"}}
	var out []sdui.TreeItem
	for _, g := range groups {
		item := sdui.TreeItem{ID: groupPrefix + g.id, Label: g.label, HasChildren: true, Expanded: true}
		total := 0
		for _, ev := range reply.Events {
			if ev.Group != g.id || !eventShown(ev, search) {
				continue
			}
			n := len(shownRows(ev, search))
			total += n
			child := sdui.TreeItem{ID: ev.ID, Label: ev.Name, Faint: n == 0}
			if n > 0 {
				child.Detail = strconv.Itoa(n)
			}
			if trust[ev.ID] {
				child.Detail = dotGlyph + " " + cmp.Or(child.Detail, "1")
				child.DetailTone = "warning"
			}
			item.Children = append(item.Children, child)
		}
		if len(item.Children) == 0 && strings.TrimSpace(search) != "" {
			continue
		}
		item.Detail = plural(total, "hook")
		item.DetailFaint = true
		out = append(out, item)
	}
	return out
}

func (p page) main() sdui.Node {
	var parts []sdui.Node
	if len(p.reply.Errors) > 0 {
		parts = append(parts, sdui.WithTone(sdui.MutedText(strings.Join(p.reply.Errors, " · ")), "danger"))
	}
	ev, ok := findEvent(p.reply, p.event)
	if !ok {
		return sdui.VStack(append(parts, p.firstOpen())...)
	}
	parts = append(parts, p.eventHeader(ev))
	var body []sdui.Node
	if line := disabledLine(p.reply, ev); line != "" {
		body = append(body, sdui.WithTone(sdui.MutedText(line), "warning"))
	}
	rows := shownRows(ev, p.params[paramSearch])
	if card := trustCard(p.reply, rows); card.Type != "" {
		body = append(body, card)
	}
	picked, found := pickedRow(rows, p.params[paramHook])
	switch {
	case len(rows) == 0:
		body = append(body, p.emptyEvent(ev))
	case ev.Group == groupClaude:
		body = append(body, p.agentTable(rows, picked.ID))
	default:
		body = append(body, p.clubTable(rows, picked.ID))
	}
	if found {
		body = append(body, p.detail(ev, picked))
	}
	return sdui.VStack(append(parts, sdui.Scroll(sdui.VStack(body...)))...)
}

func (p page) firstOpen() sdui.Node {
	text := "No hooks of yours yet."
	if own := builtinEvents(p.reply); len(own) > 0 {
		text += " Clubmate’s own are on " + texts.And(own) + "."
	}
	return sdui.EmptyState(text, sdui.EmptyProps{Icon: "bolt", Center: true, Action: ptr(p.newButton("new-empty", defaultEvent, true))})
}

func ptr[T any](v T) *T { return &v }

func (p page) newButton(id, event string, key bool) sdui.Node {
	n := withOn(sdui.WithVariant(sdui.Button(id, "New hook", "plus"), sdui.VariantPrimary), sdui.OnTap, p.edit(map[string]any{paramEvent: event}))
	if key {
		n = sdui.WithShortcut(n, keyNew)
	}
	return n
}

func (p page) eventHeader(ev EventRow) sdui.Node {
	group := "Claude Code"
	caption := claudeCaptions[ev.ID]
	if ev.Group == groupClubmate {
		group = "Clubmate"
		caption = clubCaptions[ev.ID]
	}
	return sdui.Header(ev.Name, sdui.HeaderProps{Meta: cmp.Or(caption, group+" event")}, p.newButton("new", ev.ID, true))
}

func disabledLine(reply ListReply, ev EventRow) string {
	if ev.Group != groupClaude || len(reply.Disabled) == 0 {
		return ""
	}
	return "Hooks are off in " + texts.And(reply.Disabled) + " settings (disableAllHooks)."
}

func trustCard(reply ListReply, rows []Row) sdui.Node {
	var needs []Row
	for _, r := range rows {
		if r.NeedsTrust {
			needs = append(needs, r)
		}
	}
	if len(needs) == 0 {
		return sdui.Node{}
	}
	var lines []sdui.Node
	seen := map[allowArgs]bool{}
	for _, r := range needs {
		target := allowTarget(reply, r)
		if seen[target] {
			continue
		}
		seen[target] = true
		text := filepath.Base(r.Path) + " changed since you allowed it. Until you allow it, it does not run."
		if r.Source == sourceMac {
			text = "The script of this Mac changed since you saved it. Until you allow it, it does not run."
		}
		lines = append(lines, sdui.HStack(sdui.Text(text), allowNode("card", target)))
	}
	return sdui.Card("warning", "exclamationmark.triangle", lines...)
}

func allowTarget(reply ListReply, r Row) allowArgs {
	if r.Source == sourceMac {
		return allowArgs{Event: strings.TrimPrefix(r.ID, macIDPrefix)}
	}
	return allowArgs{Project: reply.Project}
}

func pickedRow(rows []Row, id string) (Row, bool) {
	i := slices.IndexFunc(rows, func(r Row) bool { return r.ID == id })
	if i < 0 {
		return Row{}, false
	}
	return rows[i], true
}

func (p page) emptyEvent(ev EventRow) sdui.Node {
	search := p.params[paramSearch]
	if strings.TrimSpace(search) != "" {
		return sdui.EmptyState("No hook on “"+ev.Name+"” matches “"+strings.TrimSpace(search)+"”.", sdui.EmptyProps{Icon: "magnifyingglass"})
	}
	hint := claudeHints[ev.ID]
	if ev.Group == groupClubmate {
		hint = clubHints[ev.ID]
		if (ev.ID == eventCreated || ev.ID == eventRemoving) && p.reply.Project != "" {
			hint = filepath.Base(p.reply.Project) + " has no .clubmate/ folder. " + hint
		}
	}
	if hint == "" {
		hint = "A hook here runs when " + ev.Name + " happens: a command or a prompt, saved to user, project or local."
	}
	return sdui.EmptyState("No hook on "+ev.Name+".", sdui.EmptyProps{Icon: "bolt", Hint: hint, Action: ptr(p.newButton("new-empty", ev.ID, false))})
}

func agentColumns() []sdui.Column {
	return []sdui.Column{
		{ID: colOn, Title: "On", Width: 34},
		{ID: colMatcher, Title: "Matcher", Width: 100, Truncate: "tail"},
		{ID: colRuns, Title: "Runs", Truncate: "tail"},
		{ID: colFrom, Title: "From", Width: 110},
		{ID: colTimeout, Title: "Timeout", Width: 64, Align: "right"},
	}
}

func clubColumns() []sdui.Column {
	return []sdui.Column{
		{ID: colOn, Title: "On", Width: 34},
		{ID: colDoes, Title: "Does", Width: 64},
		{ID: colWhat, Title: "What", Truncate: "tail"},
		{ID: colFrom, Title: "From", Width: 110},
		{ID: colLast, Title: "Last run", Width: 170},
	}
}

func groupRow(id, label string, cols int) sdui.TableRow {
	cells := make([]sdui.Cell, cols)
	cells[0].Text = label
	return sdui.TableRow{ID: id, Group: true, Cells: cells}
}

func noteRow(id, text string, cols, at int) sdui.TableRow {
	cells := make([]sdui.Cell, cols)
	cells[at] = sdui.Cell{Text: text, Wrap: true}
	return sdui.TableRow{ID: id, Muted: true, Cells: cells}
}

func (p page) agentTable(rows []Row, selected string) sdui.Node {
	var own, other []Row
	for _, r := range rows {
		if yours(r) {
			own = append(own, r)
		} else {
			other = append(other, r)
		}
	}
	out := []sdui.TableRow{groupRow("group-yours", wordYours, 5)}
	if len(own) == 0 {
		out = append(out, noteRow("none-yours", wordNoYours, 5, 2))
	}
	for _, r := range own {
		out = append(out, agentRow(r))
	}
	out = append(out, groupRow("group-elsewhere", wordElsewhr, 5))
	if len(other) == 0 {
		out = append(out, noteRow("none-elsewhere", wordNoneElse, 5, 2))
	}
	for _, r := range other {
		out = append(out, agentRow(r))
	}
	return p.table(agentColumns(), out, selected)
}

func (p page) table(cols []sdui.Column, rows []sdui.TableRow, selected string) sdui.Node {
	return withOn(sdui.Table(tableID, cols, rows, selected, sdui.Sort{}), sdui.OnSelect, p.place(map[string]any{paramEvent: p.event, paramHook: sdui.X("item.id")}))
}

func agentRow(r Row) sdui.TableRow {
	timeout := "—"
	if r.Timeout > 0 {
		timeout = strconv.Itoa(r.Timeout) + " s"
	}
	return sdui.TableRow{ID: r.ID, Muted: r.SameAs != "" || (!r.On && !readOnly(r)), Cells: []sdui.Cell{
		onCell(r),
		{Text: cmp.Or(r.Matcher, "all")},
		{Text: cut(runsText(r), maxCellRunes), Wrap: r.Source == string(claudehooks.SourceClubmate) && r.What != ""},
		{Text: sourceWord(r)},
		{Text: timeout},
	}}
}

func onCell(r Row) sdui.Cell {
	switch {
	case r.NeedsTrust:
		return sdui.Cell{Text: trustGlyph, Tone: "warn"}
	case readOnly(r):
		return sdui.Cell{Text: lockGlyph}
	case r.On:
		return sdui.Cell{Text: onGlyph}
	}
	return sdui.Cell{Text: offGlyph}
}

func runsText(r Row) string {
	if r.Source == string(claudehooks.SourceClubmate) && r.What != "" {
		return r.What
	}
	text := firstLine(r.Text)
	switch r.Kind {
	case wordCommand, "":
	default:
		text = r.Kind + " · " + text
	}
	if r.What != "" {
		text = r.What + " · " + text
	}
	if r.SameAs != "" {
		text += " · same as " + r.SameAs + ", runs once"
	}
	return text
}

func clubRank(r Row) int {
	switch {
	case r.Kind == kindCopy:
		return 0
	case r.Source == sourceRepo:
		return 1
	case r.Source == sourceMac:
		return 2
	}
	return 3
}

func (p page) clubTable(rows []Row, selected string) sdui.Node {
	sorted := slices.Clone(rows)
	slices.SortStableFunc(sorted, func(a, b Row) int { return cmp.Compare(clubRank(a), clubRank(b)) })
	out := make([]sdui.TableRow, 0, len(sorted))
	for _, r := range sorted {
		out = append(out, sdui.TableRow{ID: r.ID, Muted: !r.On && !readOnly(r), Cells: []sdui.Cell{
			onCell(r),
			{Text: r.Kind},
			{Text: cut(whatText(r), maxCellRunes)},
			{Text: sourceWord(r)},
			lastRunCell(r, p.now),
		}})
	}
	return p.table(clubColumns(), out, selected)
}

func whatText(r Row) string {
	switch r.Kind {
	case kindCopy:
		return "worktree-include · " + plural(patternCount(r.Text), "path")
	case kindScript:
		if r.Source == sourceRepo {
			return filepath.Base(r.Path)
		}
		return scriptLine(r.Text)
	case kindAction:
		return actionWords(r)
	}
	return firstLine(r.Text)
}

func patternCount(text string) int {
	n := 0
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			n++
		}
	}
	return n
}

func actionWords(r Row) string {
	switch r.Action {
	case actionPrompt:
		who := "the event’s session"
		if r.Session != "" {
			who = r.Session
		}
		return "Prompt " + who + ": " + firstLine(r.Text)
	case actionNew:
		return "Start an agent: " + firstLine(r.Text)
	case actionNotify:
		return "Notify: " + firstLine(r.Text)
	}
	return firstLine(r.Text)
}

func lastRunCell(r Row, now time.Time) sdui.Cell {
	switch {
	case r.NeedsTrust:
		return sdui.Cell{Text: "needs trust", Tone: "warn"}
	case r.Kind == kindCopy:
		return sdui.Cell{}
	case r.Kind == kindAction && !r.On:
		return sdui.Cell{Text: "paused"}
	case r.LastRun == nil && r.Kind == kindAction:
		return sdui.Cell{Text: "—"}
	case r.LastRun == nil:
		return sdui.Cell{Text: "not run yet"}
	}
	return sdui.Cell{Text: r.LastRun.Status + " · " + ago(r.LastRun.At, now), Tone: runTone(r.LastRun.Status)}
}

func runTone(status string) string {
	switch status {
	case statusOK:
		return "ok"
	case statusFailed:
		return "danger"
	}
	return "warn"
}

func ago(at, now time.Time) string {
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + " d"
}

func setBy(r Row) string {
	switch claudehooks.Source(r.Source) {
	case claudehooks.SourceClubmate:
		return "Set by Clubmate"
	case claudehooks.SourcePlugin:
		return "Set by a Claude Code plugin"
	case claudehooks.SourceManaged:
		return "Set by managed settings"
	}
	if r.Source == sourceRepo {
		return "A file in the repo: change it there"
	}
	return ""
}

func who(r Row) string {
	switch claudehooks.Source(r.Source) {
	case claudehooks.SourceUser:
		return "this Mac, every project"
	case claudehooks.SourceProject:
		return "in git: your team gets it when this is committed"
	case claudehooks.SourceLocal:
		return "this Mac, this project, not in git"
	}
	switch r.Source {
	case sourceRepo:
		return "everyone with the repo; each Mac allows it"
	case sourceMac:
		return "this Mac only"
	case sourceWorkspace:
		return "this workspace"
	}
	return ""
}

func (p page) detail(ev EventRow, r Row) sdui.Node {
	rows := []sdui.Node{prop("From", strings.TrimSpace(sourceWord(r)+" · "+who(r)))}
	if r.Kind == kindAction {
		rows = append(rows, prop("Does", actionWords(r)))
	} else {
		rows = append(rows, propMono("Runs", r.Text))
	}
	if ev.TakesMatcher && ev.Group == groupClaude {
		rows = append(rows, prop("Matcher", cmp.Or(r.Matcher, "all")))
	}
	if r.Timeout > 0 {
		rows = append(rows, prop("Timeout", strconv.Itoa(r.Timeout)+" s"))
	}
	if r.Path != "" {
		rows = append(rows, propMono("File", r.Path))
	}
	if r.SameAs != "" {
		rows = append(rows, prop("Also in", r.SameAs+" settings: it runs once"))
	}
	if dup, ok := alsoIn(ev, r); ok {
		rows = append(rows, prop("Also in", dup.Path+" · "+dup.Source+": the same hook, so it runs once"))
	}
	if r.LastRun != nil {
		rows = append(rows, sdui.HStack(sdui.MutedText("Last run"), sdui.WithTone(sdui.Text(r.LastRun.Status+" · "+ago(r.LastRun.At, p.now)), runInk(r.LastRun.Status))))
		if r.LastRun.Tail != "" && r.LastRun.Status != statusOK {
			rows = append(rows, propMono("Output", r.LastRun.Tail))
		}
	}
	if r.Legacy {
		rows = append(rows, prop("Note", "This script has an old name; Clubmate still runs it."))
	}
	if note := setBy(r); note != "" {
		rows = append(rows, sdui.MutedText(note))
	}
	if !readOnly(r) && !r.On && r.Kind != kindAction && r.Source != sourceMac {
		rows = append(rows, sdui.MutedText("This hook is off. Turn it on to edit it."))
	}
	if !readOnly(r) && !r.Editable && r.On && r.Kind != kindAction {
		rows = append(rows, sdui.MutedText("Edit it in the file."))
	}
	rows = append(rows, p.buttons(r))
	return sdui.Card("", "", rows...)
}

func alsoIn(ev EventRow, r Row) (Row, bool) {
	i := slices.IndexFunc(ev.Hooks, func(o Row) bool {
		return o.SameAs == r.Source && o.Matcher == r.Matcher && o.Text == r.Text && o.Kind == r.Kind
	})
	if i < 0 {
		return Row{}, false
	}
	return ev.Hooks[i], true
}

func runInk(status string) string {
	switch status {
	case statusOK:
		return sdui.ToneSuccess
	case statusFailed:
		return sdui.ToneDanger
	}
	return sdui.ToneWarning
}

func prop(label, value string) sdui.Node {
	return sdui.HStack(sdui.MutedText(label), sdui.Text(value))
}

func propMono(label, value string) sdui.Node {
	return sdui.HStack(sdui.MutedText(label), sdui.MonoText(cut(value, 600)))
}

func rowButton(action, label, icon, variant string) sdui.Node {
	return sdui.WithVariant(sdui.Button(action, label, icon), variant)
}

func (p page) button(action, label, icon, variant string, r Row) sdui.Node {
	return withOn(rowButton(action, label, icon, variant), sdui.OnTap, p.press(action, r))
}

func (p page) buttons(r Row) sdui.Node {
	var strip []sdui.Node
	if r.NeedsTrust {
		strip = append(strip, withOn(rowButton(actAllow, "Allow", "checkmark.shield", sdui.VariantPrimary), sdui.OnTap, allowAction(allowTarget(p.reply, r))))
	}
	if !readOnly(r) {
		edit := rowButton(actEdit, "Edit", "pencil", sdui.VariantSecondary)
		if r.Editable && r.On {
			edit = withOn(sdui.WithShortcut(edit, keyEdit), sdui.OnTap, p.edit(map[string]any{paramHook: r.ID}))
		} else {
			edit = sdui.WithDisabled(edit)
		}
		strip = append(strip, edit, sdui.WithShortcut(p.toggle(r), keyToggle))
	}
	if r.Path != "" {
		if p.openIn != "" {
			strip = append(strip, sdui.WithHelp(p.button(actNvim, p.openIn, "chevron.left.forwardslash.chevron.right", sdui.VariantGhost, r), p.openTip))
		}
		strip = append(strip, sdui.WithShortcut(p.button(actReveal, "Reveal in Finder", "folder", sdui.VariantGhost, r), keyReveal))
	}
	if !readOnly(r) {
		del := p.button(actDelete, "Delete", "trash", sdui.VariantDanger, r)
		strip = append(strip, sdui.Spacer(), sdui.WithConfirm(sdui.WithShortcut(del, keyDelete), deleteConfirm(r)))
	}
	return sdui.WithGap(sdui.HStack(strip...), stripGap)
}

func (p page) toggle(r Row) sdui.Node {
	if !r.On {
		return p.button(actToggle, "Turn on", "power", sdui.VariantSecondary, r)
	}
	if claudehooks.Source(r.Source) != claudehooks.SourceProject {
		return p.button(actToggle, "Turn off", "power", sdui.VariantSecondary, r)
	}
	return sdui.WithPopover(rowButton(actToggle, "Turn off", "power", sdui.VariantSecondary), p.offForm(r))
}

func deleteConfirm(r Row) string {
	switch {
	case r.Kind == kindAction:
		return "Delete this action?"
	case r.Path != "":
		return "Delete this hook from " + r.Path + "?"
	}
	return "Delete this hook?"
}

func (p page) offForm(r Row) sdui.Node {
	path := cmp.Or(r.Path, ".claude/settings.json")
	short := filepath.Join(filepath.Base(filepath.Dir(path)), filepath.Base(path))
	cancel := withOn(sdui.Button("offCancel", "Cancel", ""), sdui.OnTap, sdui.Action{Do: sdui.DoDismiss})
	confirm := sdui.WithShortcut(sdui.WithVariant(sdui.Button("offConfirm", "Turn off", ""), sdui.VariantDanger), keySave)
	return withOn(sdui.Form("offForm",
		sdui.StrongText("Turn off in "+short+"?"),
		sdui.Text("Your team loses this hook when you commit the change."),
		sdui.WithTone(sdui.MutedText("in git"), "warning"),
		sdui.DiffLines("offDiff", []sdui.DiffLine{{Sign: sdui.DiffRemoved, Text: hookLine(r)}}, false),
		sdui.HStack(cancel, confirm),
	), sdui.OnSubmit, p.press(actToggle, r))
}

func hookLine(r Row) string {
	line := cmp.Or(r.Matcher, "all") + " · " + r.Kind + " · " + firstLine(r.Text)
	return cut(line, 200)
}
