package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/toolgate"
)

const (
	gateIntoLike         = "like"
	gateSheetNote        = "Holds agents only; what you do yourself is never gated."
	gateNoRepo           = "No folder of this workspace is a git repo."
	gateRepoHint         = "%s · default branch %s"
	gateHoldsLine        = "An agent's landing waits for the graph."
	gateMatchTaken       = "%s is there already"
	gateBaseLine         = "A child's landing into its parent's branch waits for the graph; a branch made with git has no parent. To hold every landing into a feature branch, pick any branch."
	gateAnyLine          = "Every landing, also a child's merge into its parent's branch."
	gateLikeLine         = "A pattern: * stays within one / segment, ** crosses them, so release/* holds release/1.0 and release/** also release/1.0/hotfix."
	gateLikeKeyword      = "default, base and any are in the menu: pick it from there"
	gateLikeHint         = "release/*"
	gateUndecided        = "%s can't decide a landing: no node reports approved and changes"
	gateUnreadableGraphs = "%s can't be read: open them in Graphs to see why"
	gateSentence         = "Holds an agent's %s in %s; %s decides."
	gateToolIcon         = "terminal"
	gatePointToolCall    = "Tool call"
	gateHoldsToolLine    = "An agent's tool call. The agent waits inside it while the graph runs."
	gateHoldsTool        = "an agent's tool call"
	gateCallCustom       = "custom"
	gateCallCustomLabel  = "Custom…"
	gateToolTextHint     = "make deploy"
	gateToolSentence     = "Holds an agent's %s call in %s when the input %s %s; %s decides."
	gateToolAnySentence  = "Holds an agent's %s call in %s; %s decides."
	gateToolTaken        = "%s already has %s"
	gateOpenTaken        = "Open it"
	gateUnhookedMany     = "%d sessions mid-turn pick this gate up when their turn ends"
	gateUnhookedOne      = "1 session mid-turn picks this gate up when its turn ends"
	gateUndecidedTool    = "%s can't decide a tool call: no node reports approved and changes"
	gatePausedLine       = "a paused gate holds nothing new; what it holds stays held"
	gatePausedToolLine   = "Paused: holds no new calls; calls it already holds stay held until their review ends."
	gateTestHint         = "make test"
	gateTestNeeded       = "required: this graph runs it"
	gateTestLong         = "one line, at most 500 characters"
	gateTestCaption      = "Runs in the gate's worktree on the exact tree that would land, without asking each time. The command is yours, but it runs the lander's Makefile, test code and scripts."
)

var gateCallPresets = []string{"git push", "gh pr create"}

type gateDraft struct {
	Edit      string
	Name      string
	Point     string
	Repo      string
	Into      string
	Like      bool
	Sessions  []string
	WroteMode string
	WroteLike string
	Graph     string
	Rounds    int
	Paused    bool
	Call      string
	Tool      string
	How       string
	Text      string
	Test      string
	TestTyped bool
	Unhooked  int
	Err       string
	Repos     []gateRepo
	Gates     []gateConfig
	Choices   []graphs.GateGraphInfo
	ByRepo    map[string][]graphs.GateGraphInfo
}

func (d gateDraft) primary() string {
	if d.Edit != "" {
		return d.Repo
	}
	i := slices.IndexFunc(d.Repos, func(r gateRepo) bool { return r.Path == d.Repo })
	if i < 0 {
		return ""
	}
	return d.Repos[i].Primary
}

func (d gateDraft) branch() string {
	i := slices.IndexFunc(d.Repos, func(r gateRepo) bool { return r.Path == d.Repo || r.Primary == d.Repo })
	if i < 0 {
		return ""
	}
	return d.Repos[i].Branch
}

func (d gateDraft) taken() (gateConfig, bool) {
	primary := d.primary()
	i := slices.IndexFunc(d.Gates, func(g gateConfig) bool {
		return g.ID != d.Edit && g.Repo == primary && g.Point == gatePointLand && g.Into == d.Into
	})
	if i < 0 {
		return gateConfig{}, false
	}
	return d.Gates[i], true
}

func (d gateDraft) choice() (graphs.GateGraphInfo, bool) {
	i := slices.IndexFunc(d.Choices, func(c graphs.GateGraphInfo) bool { return c.Name == d.Graph })
	if i < 0 {
		return graphs.GateGraphInfo{}, false
	}
	return d.Choices[i], d.Choices[i].Decides
}

func (d gateDraft) freeInto() string {
	for _, into := range []string{gateIntoDefault, gateIntoBase, gateIntoAny} {
		d.Into = into
		if _, taken := d.taken(); !taken {
			return into
		}
	}
	return gateIntoDefault
}

func gateRepoField(d gateDraft) (sdui.Node, bool) {
	if len(d.Repos) == 0 {
		return automation.Property("Repo", gateNoRepo, ""), true
	}
	options := make([]sdui.Option, 0, len(d.Repos))
	for _, r := range d.Repos {
		label := filepath.Base(r.Primary)
		if n := countGates(d.Gates, r.Primary); n > 0 {
			label += " · " + counted(n, "gate")
		}
		options = append(options, sdui.Option{Value: r.Path, Label: label})
	}
	field := sdui.WithAction(sdui.Select(gateSheetID+"/repo", options, d.Repo), actGateRepo)
	primary := d.primary()
	hint := fmt.Sprintf(gateRepoHint, tildePath(primary), cmp.Or(d.branch(), "unknown"))
	return sdui.HStack(sdui.MutedText("Repo"), field, sdui.MutedText(hint)), primary == ""
}

func countGates(gates []gateConfig, primary string) int {
	n := 0
	for _, g := range gates {
		if g.Repo == primary {
			n++
		}
	}
	return n
}

func gateIntoField(d gateDraft) ([]sdui.Node, bool) {
	value := d.Into
	if d.Like {
		value = gateIntoLike
	}
	options := []sdui.Option{
		{Value: gateIntoDefault, Label: "the default branch (" + cmp.Or(d.branch(), "main") + ")"},
		{Value: gateIntoBase, Label: "the parent's branch"},
		{Value: gateIntoAny, Label: "any branch"},
		{Value: gateIntoLike, Label: "Branches like…"},
	}
	field := sdui.WithAction(sdui.Select(gateSheetID+"/into", options, value), actGateInto)
	ok := !d.Like || strings.TrimSpace(d.Into) != ""
	if d.Like && slices.Contains([]string{gateIntoDefault, gateIntoBase, gateIntoAny}, d.Into) {
		field, ok = sdui.WithError(field, gateLikeKeyword), false
	}
	if g, taken := d.taken(); taken && ok {
		field = sdui.WithError(field, fmt.Sprintf(gateMatchTaken, gateNameOf(g.Into, d.branch())))
		ok = false
	}
	row := []sdui.Node{sdui.MutedText("Into"), field}
	if d.Like {
		row = append(row, sdui.WithAction(sdui.WithLive(sdui.TextField(gateSheetID+"/like", d.Into, gateLikeHint)), actGateLike))
	}
	out := []sdui.Node{sdui.HStack(row...)}
	switch {
	case d.Like:
		out = append(out, sdui.MutedText(gateLikeLine))
	case d.Into == gateIntoBase:
		out = append(out, sdui.MutedText(gateBaseLine))
	case d.Into == gateIntoAny:
		out = append(out, sdui.MutedText(gateAnyLine))
	}
	return out, ok
}

func gateGraphField(d gateDraft, key string) ([]sdui.Node, bool) {
	var options []sdui.Option
	var undecided []string
	var unreadable []string
	for _, c := range gateChoiceOrder(d.Choices) {
		if c.Error != "" {
			unreadable = append(unreadable, c.Name)
			continue
		}
		if !c.Decides {
			undecided = append(undecided, cmp.Or(c.Title, c.Name))
			continue
		}
		if c.Land && heldPoint(d.Point) {
			continue
		}
		options = append(options, sdui.Option{Value: c.Name, Label: cmp.Or(c.Title, c.Name) + " · " + originWords(c.From, d.primary())})
	}
	out := []sdui.Node{sdui.HStack(sdui.MutedText("Decided by"), sdui.WithAction(sdui.Select(gateSheetID+"/"+key, options, d.Graph), actGatePick))}
	chosen, ok := d.choice()
	if ok {
		out = append(out, sdui.MutedText(chainWords(chosen)))
	}
	if len(undecided) > 0 {
		words := gateUndecided
		switch d.Point {
		case gatePointTurn:
			words = gateUndecidedDone
		case gatePointTool:
			words = gateUndecidedTool
		}
		out = append(out, sdui.MutedText(fmt.Sprintf(words, strings.Join(undecided, ", "))))
	}
	if len(unreadable) > 0 {
		out = append(out, sdui.MutedText(fmt.Sprintf(gateUnreadableGraphs, strings.Join(unreadable, ", "))))
	}
	return out, ok
}

func gateTestField(d gateDraft) ([]sdui.Node, bool) {
	field := sdui.WithAction(sdui.WithLive(sdui.TextField(gateSheetID+"/test", d.Test, gateTestHint)), actGateTest)
	chosen, _ := d.choice()
	ok := true
	if _, err := gateTest(gatePointLand, d.Test); err != nil {
		field, ok = sdui.WithError(field, gateTestLong), false
	} else if chosen.Test && strings.TrimSpace(d.Test) == "" {
		field, ok = sdui.WithError(field, gateTestNeeded), false
	}
	return []sdui.Node{sdui.HStack(sdui.MutedText("Test command"), field), sdui.MutedText(gateTestCaption)}, ok
}

func gateChoiceOrder(choices []graphs.GateGraphInfo) []graphs.GateGraphInfo {
	rank := map[string]int{graphs.FromBuiltin: 0, graphs.FromUser: 1, graphs.FromRepo: 2}
	out := slices.Clone(choices)
	slices.SortStableFunc(out, func(x, y graphs.GateGraphInfo) int {
		if c := cmp.Compare(rank[x.From], rank[y.From]); c != 0 {
			return c
		}
		return cmp.Compare(strings.ToLower(cmp.Or(x.Title, x.Name)), strings.ToLower(cmp.Or(y.Title, y.Name)))
	})
	return out
}

func chainWords(g graphs.GateGraphInfo) string {
	parts := make([]string, 0, len(g.Nodes)+1)
	for _, n := range g.Nodes {
		parts = append(parts, n.Title)
	}
	return strings.Join(append(parts, "approved / changes"), " → ")
}

func gateSentenceOf(d gateDraft) string {
	chosen, _ := d.choice()
	switch d.Point {
	case gatePointTurn:
		return doneSentenceOf(d, cmp.Or(chosen.Title, chosen.Name), filepath.Base(d.primary()))
	case gatePointTool:
		g, _ := d.toolConfig()
		return toolSentence(g, filepath.Base(d.primary()), cmp.Or(chosen.Title, chosen.Name))
	}
	what := "l" + strings.TrimPrefix(gateNameOf(d.Into, d.branch()), "L")
	return fmt.Sprintf(gateSentence, what, filepath.Base(d.primary()), cmp.Or(chosen.Title, chosen.Name))
}

func (d gateDraft) call() string {
	return cmp.Or(d.Call, gateCallPresets[0])
}

func (d gateDraft) customTool() string {
	return cmp.Or(strings.TrimSpace(d.Tool), toolgate.Bash)
}

func (d gateDraft) customHow() string {
	tool := d.customTool()
	return cmp.Or(toolHowAfter(tool, d.How), toolHowDefault(tool))
}

func (d gateDraft) toolConfig() (gateConfig, error) {
	if d.call() != gateCallCustom {
		return toolMatch(toolgate.Bash, toolgate.HowCommand, d.call())
	}
	return toolMatch(d.Tool, d.How, d.Text)
}

func (d gateDraft) takenTool() (gateConfig, bool) {
	want, err := d.toolConfig()
	if err != nil {
		return gateConfig{}, false
	}
	primary := d.primary()
	i := slices.IndexFunc(d.Gates, func(g gateConfig) bool {
		return g.ID != d.Edit && g.Repo == primary && g.Point == gatePointTool && sameTool(g, want)
	})
	if i < 0 {
		return gateConfig{}, false
	}
	return d.Gates[i], true
}

func (d gateDraft) freeCall() string {
	for _, c := range gateCallPresets {
		d.Call = c
		if _, taken := d.takenTool(); !taken {
			return c
		}
	}
	return gateCallPresets[0]
}

func gateCallOf(g gateConfig) string {
	if g.Tool == toolgate.Bash && g.How == toolgate.HowCommand && slices.Contains(gateCallPresets, g.Text) {
		return g.Text
	}
	return gateCallCustom
}

func toolSentence(g gateConfig, repo, graph string) string {
	switch {
	case g.Tool == toolgate.Bash:
		return fmt.Sprintf(gateSentence, toolMatchName(g), repo, graph)
	case g.Text == "":
		return fmt.Sprintf(gateToolAnySentence, g.Tool, repo, graph)
	}
	how := "contains"
	if g.How == toolgate.HowRegex {
		how = "matches"
	}
	return fmt.Sprintf(gateToolSentence, g.Tool, repo, how, g.Text, graph)
}

func gateToolFields(d gateDraft) []sdui.Node {
	items := make([]sdui.Item, 0, len(gateCallPresets)+1)
	for _, c := range gateCallPresets {
		items = append(items, sdui.Item{ID: c, Label: c})
	}
	items = append(items, sdui.Item{ID: gateCallCustom, Label: gateCallCustomLabel})
	out := []sdui.Node{sdui.HStack(sdui.MutedText("Call"), sdui.WithAction(sdui.Tabs(gateSheetID+"/call", items, d.call()), actGateCall))}
	tool := sdui.TextField("tool", d.Tool, toolgate.Bash)
	text := sdui.TextField("text", d.Text, gateToolTextHint)
	bash, other := d, d
	bash.Tool, other.Tool = toolgate.Bash, "*"
	how := sdui.Tabs(gateSheetID+"/how", gateHowItems(bash), bash.customHow())
	how.ShowIf = "empty(field('tool')) || field('tool') == 'Bash'"
	otherHow := sdui.Tabs(gateSheetID+"/otherHow", gateHowItems(other), other.customHow())
	otherHow.ShowIf = "!empty(field('tool')) && field('tool') != 'Bash'"
	more := sdui.VStack(sdui.HStack(sdui.MutedText(""), tool, how, otherHow), sdui.HStack(sdui.MutedText(""), text))
	more.ShowIf = "field('call') == 'custom'"
	out = append(out, more)
	for _, preset := range gateCallPresets {
		d.Call = preset
		if taken, ok := d.takenTool(); ok {
			warning := sdui.WithTone(sdui.Text(fmt.Sprintf(gateToolTaken, filepath.Base(d.primary()), toolGateName(taken))), toneWarning)
			open := sdui.WithVariant(sdui.Button("taken/"+taken.ID, gateOpenTaken, ""), sdui.VariantGhost)
			open.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoReplace, Route: routeGatesPage, Params: map[string]any{"gate": taken.ID}}}
			row := sdui.HStack(warning, open)
			row.ShowIf = sdui.Expr(fmt.Sprintf("field('call') == '%s'", preset))
			out = append(out, row)
		}
	}
	switch {
	case d.Unhooked == 1:
		out = append(out, sdui.MutedText(gateUnhookedOne))
	case d.Unhooked > 1:
		out = append(out, sdui.MutedText(fmt.Sprintf(gateUnhookedMany, d.Unhooked)))
	}
	return out
}

func gateHowItems(d gateDraft) []sdui.Item {
	items := []sdui.Item{
		{ID: toolgate.HowStarts, Label: "starts with"},
		{ID: toolgate.HowContains, Label: "contains"},
		{ID: toolgate.HowRegex, Label: "regex"},
	}
	if d.customTool() != toolgate.Bash {
		return items[1:]
	}
	if d.customHow() == toolgate.HowCommand {
		items = append([]sdui.Item{{ID: toolgate.HowCommand, Label: "command"}}, items...)
	}
	return items
}

func (d gateDraft) revision() string {
	for _, g := range d.Gates {
		if g.ID == d.Edit {
			return gateSeen(g)
		}
	}
	v, _ := pluginsdk.Seen("new", d.Repos)
	return v
}

func (d gateDraft) formRevision() string {
	// Include every selectable definition so a saved draft cannot silently pick
	// up a different graph with the same name.
	hashes := map[string]map[string]string{}
	for repo, choices := range d.ByRepo {
		hashes[repo] = map[string]string{}
		for _, g := range choices {
			hashes[repo][g.Name] = g.Hash
		}
	}
	v, _ := pluginsdk.Seen(d.revision(), d.Repos, hashes)
	return v
}

func graphFieldKey(i int) string {
	if i == 0 {
		return "graph"
	}
	return "graph" + strconv.Itoa(i)
}

// All match types travel with the form. Changing a tab never writes a draft on the host.
func gateForm(d gateDraft) sdui.Node {
	rows := []sdui.Node{}
	title, save := "New gate", "Create gate"
	if d.Edit == "" {
		field, missing := gateRepoField(d)
		if missing {
			return field
		}
		rows = append(rows, field)
		d.Sessions, d.WroteMode, d.Call = doneSessionsDefault, gateWrotePlans, d.freeCall()
	} else {
		title, save = "Edit gate · "+d.Name, "Save"
		rows = append(rows, automation.Property("Repo", filepath.Base(d.Repo), tildePath(d.Repo)))
	}
	rows = append(rows, gateHoldsField(d)...)
	group := func(point string, items ...sdui.Node) {
		if d.Edit != "" && d.Point != point {
			return
		}
		n := sdui.VStack(items...)
		if d.Edit == "" {
			n.ShowIf = sdui.Expr("field('holds') == '" + point + "'")
		}
		rows = append(rows, n)
	}
	land, _ := gateIntoField(d)
	if !d.Like {
		like := sdui.TextField("like", "", gateLikeHint)
		like.ShowIf = "field('into') == 'like'"
		land = append(land, like)
	}
	test, _ := gateTestField(d)
	group(gatePointLand, append(land, test...)...)
	done, _ := gateDoneFields(d)
	if d.WroteMode != gateWroteLike {
		like := sdui.TextField("wroteLike", "", gateWroteLikeHint)
		like.ShowIf = "field('wrote') == 'like'"
		done = append(done, like)
	}
	group(gatePointTurn, done...)
	group(gatePointTool, gateToolFields(d)...)
	for i, repo := range d.Repos {
		local := d
		local.Repo, local.Choices = repo.Path, d.ByRepo[repo.Primary]
		graph, _ := gateGraphField(local, graphFieldKey(i))
		section := sdui.VStack(graph...)
		if len(d.Repos) > 1 {
			path := strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(repo.Path)
			section.ShowIf = sdui.Expr("field('repo') == '" + path + "'")
		}
		rows = append(rows, section)
	}
	rows = append(rows, sdui.HStack(sdui.MutedText("Rounds"), sdui.Select("rounds", roundOptions(d.Rounds), strconv.Itoa(d.Rounds)), sdui.MutedText(gateRoundsWords)))
	if d.Edit != "" {
		rows = append(rows, sdui.HStack(sdui.MutedText("Paused"), sdui.Toggle("paused", d.Paused), sdui.MutedText(gatePausedLine)))
	}
	cancel := sdui.Button("cancel", "Cancel", "")
	cancel.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoDismiss}}
	rows = append(rows, sdui.HStack(cancel, sdui.WithShortcut(sdui.WithVariant(sdui.Button("submit", save, ""), sdui.VariantPrimary), "cmd+return")))
	form := sdui.Form(gateSheetID, rows...)
	pageNodes(&form, func(n *sdui.Node, action string) {
		if strings.HasPrefix(n.ID, gateSheetID+"/") {
			n.ID = strings.TrimPrefix(strings.TrimPrefix(n.ID, gateSheetID+"/"), "session/")
			delete(n.Props, "action")
			delete(n.Props, "live")
			switch n.ID {
			case "like":
				n.ShowIf = "field('into') == 'like'"
			case "wroteLike":
				n.ShowIf = "field('wrote') == 'like'"
			}
			if n.Type == "tabs" {
				items, _ := n.Props["items"].([]sdui.Item)
				var opts []sdui.Option
				for _, it := range items {
					opts = append(opts, sdui.Option{Value: it.ID, Label: it.Label})
				}
				show := n.ShowIf
				*n = sdui.WithSegmented(sdui.Select(n.ID, opts, n.Props["selected"].(string)))
				n.ShowIf = show
			}
		}
	})
	form.On = map[string]sdui.Action{sdui.OnSubmit: pageEventAction(actGateSave, map[string]any{"gate": d.Edit, "seen": d.formRevision()})}
	return sdui.VStack(sdui.Header(title, sdui.HeaderProps{Icon: pointIcon(d.Point)}), form, sdui.MutedText(gateSheetNote))
}

func (d *gateDraft) fill(fields map[string]any) error {
	var invalid bool
	str := func(key string) string {
		v, ok := fields[key].(string)
		if !ok {
			invalid = true
		}
		return v
	}
	flag := func(key string) bool {
		switch fields[key] {
		case true, "true", "1":
			return true
		case false, "false", "0":
			return false
		}
		invalid = true
		return false
	}
	if d.Edit == "" {
		d.Repo, d.Point = str("repo"), str("holds")
		if d.primary() == "" {
			return pluginsdk.ErrGone
		}
	} else {
		d.Paused = flag("paused")
	}
	index := slices.IndexFunc(d.Repos, func(r gateRepo) bool { return r.Primary == d.primary() })
	if index < 0 {
		return pluginsdk.ErrGone
	}
	d.Choices = d.ByRepo[d.primary()]
	d.Graph = str(graphFieldKey(index))
	rounds, err := strconv.Atoi(str("rounds"))
	if err != nil || rounds < 1 {
		return errGateRounds
	}
	d.Rounds = rounds
	d.Into = ""
	switch d.Point {
	case gatePointLand:
		d.Into, d.Test = str("into"), str("test")
		if d.Into == gateIntoLike {
			d.Into = str("like")
			if strings.TrimSpace(d.Into) == "" {
				invalid = true
			}
			if slices.Contains([]string{gateIntoAny, gateIntoDefault, gateIntoBase}, d.Into) {
				return fmt.Errorf("%s", gateLikeKeyword)
			}
		}
	case gatePointTurn:
		d.Sessions = nil
		for _, kind := range []string{doneTop, doneChild, doneAFK} {
			if flag(kind) {
				d.Sessions = append(d.Sessions, kind)
			}
		}
		if !validKinds(d.Sessions) {
			return fmt.Errorf("%s", gateSessionsLine)
		}
		d.WroteMode = str("wrote")
		if d.WroteMode == gateWroteLike {
			d.WroteLike = str("wroteLike")
			if len(parseGlobs(d.WroteLike)) == 0 {
				return errGateWrote
			}
		} else if !slices.Contains([]string{gateWrotePlans, gateWroteAny, gateWroteNone}, d.WroteMode) {
			invalid = true
		}
	case gatePointTool:
		d.Call = str("call")
		if d.Call == gateCallCustom {
			d.Tool, d.Text = str("tool"), str("text")
			key := "how"
			if d.customTool() != toolgate.Bash {
				key = "otherHow"
			}
			d.How = str(key)
			if d.How == "" || !slices.ContainsFunc(gateHowItems(*d), func(it sdui.Item) bool { return it.ID == d.How }) {
				return errGateHow
			}
			if _, err := d.toolConfig(); err != nil {
				return err
			}
		} else if !slices.Contains(gateCallPresets, d.Call) {
			invalid = true
		}
	default:
		invalid = true
	}
	if invalid || d.Graph == "" {
		return fmt.Errorf("incomplete gate form")
	}
	return nil
}
