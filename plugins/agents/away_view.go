package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/internal/agentsapi"
)

const (
	awayPageID   = "away"
	awaySection  = "agents.away"
	awayMainSlot = awaySection + ".main"
	awayTitle    = "While you were away"
	awayOnTitle  = "You are away"
	awayIcon     = "sun.horizon"
	awayMoon     = "moon"
	awayTree     = "away/rows"
	awayKeysNode = "away/keys"

	actAwayMark  = "awayMark"
	actAwayMe    = "awayMe"
	actAwayWaits = "awayWaits"
	actAwayOpen  = "awayOpen"
	actAwayAct   = "awayAct"
	actAwayKey   = "awayKey"

	awayMarkNode  = "read"
	awayLeaveNode = "away/leave"
	awayBackNode  = "away/back"
	awayWaitsNode = "away/waits"
	awayStuckID   = "away/stuck"
	awayQuietID   = "away/quiet"
	awayOtherID   = "away/ws:"
	awayOpenID    = "away/open:"
	awayActID     = "away/act:"

	foldFinished = "away/fold:finished"
	foldHere     = "away/fold:here"
	foldHereDone = "away/fold:here-finished"
	foldDay      = "away/day:"
	foldRow      = "away/row:"

	awayHints    = "↑↓ row · ↩ open · ⇧M mark all read · ⇧A I'm away"
	awayFirst    = "After an hour or more away, this page lists what broke, what was decided without you and what landed."
	awayFirstKey = "Press I'm away when you leave: a gate with a fallback decider does not wait for you."
	awayNothing  = "Nothing changed while you were away."
	awayStays    = "A card that waits or is stuck stays where it is."
	awayRevert   = "Revert… is on the card"

	dayForm     = "Mon 2 Jan"
	weekdayForm = "Mon 15:04"
	dateForm    = "2 Jan 15:04"

	weekdayRange = 6 * 24 * time.Hour
)

var awayKeys = []string{"up", "down", "j", "k", "left", "right", "return"}

type awayOther struct {
	Workspace string
	Name      string
	Words     string
}

type awayPage struct {
	View    *news.View
	Phone   bool
	Now     time.Time
	Waits   int
	First   string
	Others  []awayOther
	Pick    string
	Folds   map[string]bool
	Back    bool
	Factory bool
}

func awayMarkID(v *news.View) string {
	return fmt.Sprintf("%s:%d:%s:%d", awayMarkNode, v.Seq, strings.Join(v.Homes, ","), v.AppSeq)
}

func parseAwayMark(id string) (seq int64, homes []string, app int64, ok bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 4 || parts[0] != awayMarkNode {
		return 0, nil, 0, false
	}
	seq, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || seq < 0 {
		return 0, nil, 0, false
	}
	if app, err = strconv.ParseInt(parts[3], 10, 64); err != nil || app < 0 {
		return 0, nil, 0, false
	}
	homes = strings.Split(parts[2], ",")
	known := []string{news.HomeOwn, agentsapi.HomeFactory, agentsapi.HomeCron}
	if slices.ContainsFunc(homes, func(h string) bool { return !slices.Contains(known, h) }) {
		return 0, nil, 0, false
	}
	return seq, homes, app, true
}

func (p awayPage) hasBar() bool {
	return !p.Phone && len(p.View.Away.Broken)+len(p.View.Away.Decided) > 0
}

func (p awayPage) folded(id string, open bool) bool {
	if state, ok := p.Folds[id]; ok {
		return !state
	}
	return !open
}

func (p awayPage) picked(items []sdui.TreeItem) string {
	if slices.Contains(awayStops(items), p.Pick) {
		return p.Pick
	}
	for _, group := range [][]news.Item{p.View.Away.Broken, p.View.Away.Decided} {
		if len(group) > 0 {
			return group[0].ID
		}
	}
	return ""
}

func awayStops(items []sdui.TreeItem) []string {
	var out []string
	for _, it := range items {
		if it.ID != awayQuietID && !it.Fixed {
			out = append(out, it.ID)
		}
		if it.Expanded {
			out = append(out, awayStops(it.Children)...)
		}
	}
	return out
}

func awayParent(items []sdui.TreeItem, id string) string {
	for _, it := range items {
		if slices.ContainsFunc(it.Children, func(c sdui.TreeItem) bool { return c.ID == id }) {
			return it.ID
		}
		if up := awayParent(it.Children, id); up != "" {
			return up
		}
	}
	return ""
}

func awayItem(items []sdui.TreeItem, id string) (sdui.TreeItem, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
		if found, ok := awayItem(it.Children, id); ok {
			return found, true
		}
	}
	return sdui.TreeItem{}, false
}

func (p awayPage) view() sdui.Node {
	if p.Phone {
		return p.phoneView()
	}
	return p.macView()
}

func (p awayPage) header(actions ...sdui.Node) sdui.Node {
	if p.View.AwayNow.On {
		return sdui.Header(awayOnTitle, sdui.HeaderProps{Icon: awayMoon, Large: true, Meta: "Since " + awayClock(p.View.AwayNow.Since, p.Now)}, actions...)
	}
	return sdui.Header(awayTitle, sdui.HeaderProps{Icon: awayIcon, Large: true, Meta: awaySpanWords(p.View.Absences, p.Now)}, actions...)
}

func (p awayPage) awayButton() (sdui.Node, bool) {
	if !p.Factory {
		return sdui.Node{}, false
	}
	id, label, variant := awayLeaveNode, "I'm away", sdui.VariantGhost
	if p.View.AwayNow.On {
		id, label, variant = awayBackNode, "I'm back", sdui.VariantSecondary
	}
	return sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id, label, awayMoon), actAwayMe), variant), "shift+a"), true
}

func (p awayPage) markButton() (sdui.Node, bool) {
	if p.View.Empty() || p.View.AwayNow.On {
		return sdui.Node{}, false
	}
	return sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(awayMarkID(p.View), "Mark all read", "checkmark"), actAwayMark), sdui.VariantSecondary), "shift+m"), true
}

func (p awayPage) lines() []sdui.Node {
	v := p.View
	switch {
	case v.AwayNow.On || !v.Away.Empty():
		return nil
	case len(v.Absences) > 0:
		return []sdui.Node{sdui.Text(awayNothing)}
	case v.ReadAt.IsZero():
		out := []sdui.Node{sdui.Text(awayFirst)}
		if p.Factory {
			out = append(out, sdui.MutedText(awayFirstKey))
		}
		return out
	case v.Here.Empty():
		return []sdui.Node{sdui.MutedText("Nothing new since you marked all read at " + awayRead(v.ReadAt, p.Now) + ".")}
	}
	return []sdui.Node{sdui.Text("You have not been away since you marked all read at " + awayRead(v.ReadAt, p.Now) + ".")}
}

func (p awayPage) notes() []sdui.Node {
	out := make([]sdui.Node, 0, len(p.View.Notes))
	if p.View.Away.Empty() {
		return out
	}
	for _, note := range p.View.Notes {
		out = append(out, sdui.MutedText(note))
	}
	return out
}

func (p awayPage) macView() sdui.Node {
	var actions []sdui.Node
	for _, button := range []func() (sdui.Node, bool){p.awayButton, p.markButton} {
		if b, ok := button(); ok {
			actions = append(actions, b)
		}
	}
	if p.Back {
		back := sdui.WithShortcut(sdui.WithAction(sdui.Button(backNode, "Back to the session", "chevron.left"), actBack), "cmd+[")
		actions = append([]sdui.Node{sdui.WithVariant(sdui.WithIconOnly(back), sdui.VariantGhost)}, actions...)
	}
	var body []sdui.Node
	if p.Waits > 0 {
		body = append(body, p.waitsLine())
	}
	body = append(body, p.lines()...)
	items := p.items()
	pick := p.picked(items)
	if len(items) > 0 {
		body = append(body, sdui.WithPageKeys(sdui.Tree(awayTree, items, pick)))
	}
	body = append(body, p.notes()...)
	page := []sdui.Node{sdui.WithInline(p.header(actions...)), sdui.Scroll(sdui.WithGap(sdui.WithInset(sdui.VStack(body...), "page"), awayGap))}
	if p.hasBar() {
		page = append(page, sdui.Divider(), p.bar(items, pick))
	}
	keys := sdui.WithPaneFocus(sdui.WithHints(sdui.WithAction(sdui.Keys(awayKeysNode, awayKeys, sdui.VStack(page...)), actAwayKey), awayHints))
	return sdui.VStack(keys)
}

const awayGap = 8

func (p awayPage) waitsWords() string {
	if p.Waits == 1 {
		return "1 waits for you"
	}
	return strconv.Itoa(p.Waits) + " wait for you"
}

func (p awayPage) waitsLine() sdui.Node {
	return sdui.HStack(
		sdui.WithTone(sdui.Icon("tray"), toneWarning),
		sdui.WithTone(sdui.WithLines(sdui.Text(p.waitsWords()), 1), toneWarning),
		sdui.WithLines(sdui.MutedText("First: "+p.First), 1),
		sdui.Spacer(),
		sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(awayWaitsNode, "Open it", ""), actAwayWaits), sdui.VariantSecondary), "ctrl+cmd+j"),
	)
}

func (p awayPage) items() []sdui.TreeItem {
	var out []sdui.TreeItem
	if it, ok := p.stuck(); ok {
		out = append(out, it)
	}
	out = append(out, p.sections()...)
	out = append(out, p.folds()...)
	if len(p.Others) > 0 {
		rows := make([]sdui.TreeItem, 0, len(p.Others))
		for _, o := range p.Others {
			rows = append(rows, sdui.TreeItem{ID: awayOtherID + o.Workspace, Label: o.Name, Detail: o.Words})
		}
		out = append(out, awaySectionItem("away/others", "Other workspaces", "", rows))
	}
	return out
}

func (p awayPage) stuck() (sdui.TreeItem, bool) {
	left := p.View.Stuck
	for _, it := range slices.Concat(p.View.Away.Broken, p.View.Here.Broken) {
		if it.Home == agentsapi.HomeFactory {
			left--
		}
	}
	if left <= 0 {
		return sdui.TreeItem{}, false
	}
	label := "1 card is still stuck"
	if left > 1 {
		label = strconv.Itoa(left) + " cards are still stuck"
	}
	return sdui.TreeItem{ID: awayStuckID, Label: label, Detail: "Factory", DetailTone: askToneNeutral, Icon: "exclamationmark.triangle", Tone: "danger"}, true
}

func awaySectionItem(id, label, detail string, rows []sdui.TreeItem) sdui.TreeItem {
	return sdui.TreeItem{ID: id, Label: label, Detail: detail, Action: true, HasChildren: true, Expanded: true, Fixed: true, Children: rows}
}

func (p awayPage) sections() []sdui.TreeItem {
	var out []sdui.TreeItem
	part := p.View.Away
	add := func(id, label string, items []news.Item, rows []sdui.TreeItem) {
		if len(items) > 0 {
			out = append(out, awaySectionItem("away/"+id, label, strconv.Itoa(len(items)), rows))
		}
	}
	add(news.GroupBroken, "Stuck", part.Broken, p.rows(part.Broken))
	add(news.GroupDecided, "Decided without you", part.Decided, p.rows(part.Decided))
	add(news.GroupLanded, "Landed in main", part.Landed, p.byDay(news.GroupLanded, part.Landed))
	return out
}

func (p awayPage) folds() []sdui.TreeItem {
	var out []sdui.TreeItem
	fold := func(id, label, detail, tone string, rows func() []sdui.TreeItem) {
		it := sdui.TreeItem{ID: id, Label: label, Detail: detail, DetailTone: tone, HasChildren: true, Action: true, Expanded: !p.folded(id, false)}
		if it.Expanded {
			it.Children = rows()
		}
		out = append(out, it)
	}
	if n := p.View.Away.Done(); n > 0 {
		fold(foldFinished, "Also finished", strconv.Itoa(n), "", func() []sdui.TreeItem { return p.finished(p.View.Away) })
	}
	if here := p.View.Here; !here.Empty() {
		tone := ""
		if len(here.Broken) > 0 {
			tone = "danger"
		}
		fold(foldHere, "While you were here", here.Words(), tone, func() []sdui.TreeItem { return p.here(here) })
	}
	return out
}

func (p awayPage) finished(part news.Part) []sdui.TreeItem {
	rows := p.byDay(news.GroupFinished, part.Finished)
	if part.Quiet > 0 {
		label := "1 scheduled run with nothing to report"
		if part.Quiet > 1 {
			label = strconv.Itoa(part.Quiet) + " scheduled runs with nothing to report"
		}
		rows = append(rows, sdui.TreeItem{ID: awayQuietID, Label: label, Muted: true, Action: true})
	}
	return rows
}

func (p awayPage) here(part news.Part) []sdui.TreeItem {
	rows := append(p.rows(part.Broken), p.rows(part.Decided)...)
	rows = append(rows, p.byDay("here", part.Landed)...)
	if part.Done() == 0 {
		return rows
	}
	if part.Changed() == 0 {
		return append(rows, p.finished(part)...)
	}
	return append(rows, p.group(foldHereDone, "Also finished", part.Done(), false, func() []sdui.TreeItem { return p.finished(part) }))
}

func (p awayPage) group(id, label string, count int, open bool, rows func() []sdui.TreeItem) sdui.TreeItem {
	it := sdui.TreeItem{ID: id, Label: label, Detail: strconv.Itoa(count), HasChildren: true, Expanded: !p.folded(id, open)}
	if p.Phone {
		it.Label, it.Detail = label+" · "+it.Detail, ""
	}
	if it.Expanded {
		it.Children = rows()
	}
	return it
}

func (p awayPage) byDay(scope string, items []news.Item) []sdui.TreeItem {
	if len(items) <= news.OpenMax {
		return p.rows(items)
	}
	days := news.Days(items)
	if len(days) == 1 {
		return p.rows(items)
	}
	out := make([]sdui.TreeItem, 0, len(days))
	for i, d := range days {
		out = append(out, p.group(foldDay+scope+":"+d.Date.Format(time.DateOnly), d.Date.Format(dayForm), len(d.Items), i == 0, func() []sdui.TreeItem { return p.dayRows(d.Items) }))
	}
	return out
}

func (p awayPage) rows(items []news.Item) []sdui.TreeItem {
	out := make([]sdui.TreeItem, 0, len(items))
	for _, it := range items {
		out = append(out, p.row(it, awayClock(it.At, p.Now)))
	}
	return out
}

func (p awayPage) dayRows(items []news.Item) []sdui.TreeItem {
	out := make([]sdui.TreeItem, 0, len(items))
	for _, it := range items {
		out = append(out, p.row(it, it.At.In(time.Local).Format(clockForm)))
	}
	return out
}

func awayText(it news.Item) string {
	text := it.Text
	if it.Times > 1 {
		text += fmt.Sprintf(" %d times in a row", it.Times)
	}
	if it.Group == news.GroupDecided && it.Commit != "" {
		text += " · in main"
		if !it.LandedAt.IsZero() {
			text += " since " + it.LandedAt.In(time.Local).Format(clockForm)
		}
	}
	return text
}

func (p awayPage) row(it news.Item, at string) sdui.TreeItem {
	out := sdui.TreeItem{ID: it.ID, Label: it.Title, Help: it.Title}
	when := at
	switch it.Group {
	case news.GroupBroken:
		out.Icon, out.Tone, out.DetailTone = "exclamationmark.triangle", "danger", askToneNeutral
		out.Caption = strings.Join(nonEmpty(it.Kind, awayText(it)), " · ")
	case news.GroupDecided:
		out.Caption = awayText(it)
	case news.GroupLanded:
		when = strings.Join(nonEmpty(it.Named, at), " · ")
	default:
		when = strings.Join(nonEmpty(strings.ToLower(cmp.Or(it.Kind, "card")), at), " · ")
	}
	if !p.Phone {
		out.Detail = when
		return out
	}
	out.Caption = strings.Join(nonEmpty(when, out.Caption), " · ")
	if len(it.Acts) > 0 {
		out.HasChildren, out.Expanded = true, !p.folded(foldRow+it.ID, false)
		if out.Expanded {
			out.Children = phoneActs(it)
		}
	}
	return out
}

func phoneActs(it news.Item) []sdui.TreeItem {
	why := "The task and why it was approved"
	if it.Group == news.GroupBroken {
		why = "Why it stopped, and the diff"
	}
	out := []sdui.TreeItem{{ID: awayOpenID + it.ID, Label: awayOpens(it), Icon: "arrow.right", Caption: why, Action: true}}
	for _, act := range it.Acts {
		out = append(out, sdui.TreeItem{ID: awayActNode(it, act), Label: act.Label, Icon: act.Icon, Caption: act.Caption, Action: true})
	}
	return out
}

func awayActNode(it news.Item, act agentsapi.NewsAct) string {
	return awayActID + act.ID + "|" + it.Rev + "|" + it.ID
}

func parseAwayAct(id string) (act, rev, row string, ok bool) {
	rest, ok := strings.CutPrefix(id, awayActID)
	if !ok {
		return "", "", "", false
	}
	parts := strings.SplitN(rest, "|", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

func awayOpens(it news.Item) string {
	switch it.Open.Kind {
	case news.OpenCard:
		return "Open card"
	case news.OpenRun:
		return "Open run"
	case news.OpenCron:
		return "Open job"
	case news.OpenDiff:
		return "Open diff"
	case news.OpenReport:
		return "Open report"
	}
	return "Open session"
}

func (p awayPage) bar(items []sdui.TreeItem, pick string) sdui.Node {
	name, label, hint := "", "Open", ""
	var acts []agentsapi.NewsAct
	var row news.Item
	all := p.View.Items()
	if i := slices.IndexFunc(all, func(it news.Item) bool { return it.ID == pick }); i >= 0 {
		row = all[i]
		name, label, acts = cmp.Or(row.Label, row.Title), awayOpens(row), row.Acts
		if row.Open.Kind == news.OpenDiff {
			name = "Landing"
		}
		if row.Group == news.GroupDecided && row.Open.Kind == news.OpenCard && len(acts) == 0 {
			hint = awayRevert
		}
	} else if it, ok := awayItem(items, pick); ok {
		name = it.Label
		switch {
		case it.HasChildren && it.Expanded:
			label = "Hide"
		case it.HasChildren:
			label = "Show"
		case strings.HasPrefix(pick, awayOtherID):
			label = "Open the workspace"
		}
	}
	hints := make([]string, 0, len(acts))
	buttons := []sdui.Node{
		sdui.WithLines(sdui.Text(name), 1),
		sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(awayOpenID+pick, label, ""), actAwayOpen), sdui.VariantSecondary), "return"),
	}
	for _, act := range acts {
		b := sdui.WithVariant(sdui.WithAction(sdui.Button(awayActNode(row, act), act.Label, ""), actAwayAct), sdui.VariantGhost)
		if act.Confirm != "" {
			b = sdui.WithConfirm(b, act.Confirm)
			b.Props["label"] = act.Label + "…"
			buttons = append(buttons, sdui.Spacer())
		}
		if act.Key != "" {
			b = sdui.WithShortcut(b, act.Key)
		}
		buttons = append(buttons, b)
		if act.Key != "" && act.Hint != "" {
			hints = append(hints, keyMarks.Replace(strings.ToUpper(act.Key))+" "+act.Hint)
		}
	}
	if len(hints) > 0 {
		hint = strings.Join(hints, " · ")
	}
	var lines []sdui.Node
	if hint != "" {
		lines = append(lines, sdui.MutedText(hint))
	}
	return sdui.WithGap(sdui.WithInset(sdui.VStack(append(lines, sdui.WithGap(sdui.HStack(buttons...), awayGap))...), "foot"), awayGap)
}

var keyMarks = strings.NewReplacer("OPT+", "⌥", "SHIFT+", "⇧", "CTRL+", "⌃", "CMD+", "⌘")

func (p awayPage) phoneView() sdui.Node {
	button, ok := p.awayButton()
	var body []sdui.Node
	switch {
	case ok && p.View.AwayNow.On:
		body = []sdui.Node{p.header(), sdui.HStack(button)}
	case ok:
		body = []sdui.Node{p.header(sdui.WithOverflow(button))}
	default:
		body = []sdui.Node{p.header()}
	}
	if p.Waits > 0 {
		body = append(body, sdui.WithAction(sdui.List(awayWaitsNode, []sdui.Item{{ID: awayWaitsNode, Label: p.waitsWords(), Caption: "First: " + p.First, Icon: "tray", Tone: toneWarning}}, ""), actAwayWaits))
	}
	block := func(id string, rows []sdui.TreeItem) {
		body = append(body, sdui.Tree("away/tree:"+id, asActions(rows), ""))
	}
	if it, ok := p.stuck(); ok {
		block("stuck", []sdui.TreeItem{it})
	}
	body = append(body, p.lines()...)
	head := func(it sdui.TreeItem) {
		body = append(body, sdui.List("away/head:"+it.ID, []sdui.Item{{ID: it.ID, Label: it.Label, Detail: it.Detail, Section: true}}, ""))
	}
	for _, sec := range p.sections() {
		head(sec)
		block(sec.ID, sec.Children)
	}
	folds := p.folds()
	for i := range folds {
		folds[i].Label, folds[i].Detail = folds[i].Label+" · "+folds[i].Detail, ""
	}
	if len(folds) > 0 {
		block("folds", folds)
	}
	if len(p.Others) > 0 {
		rows := make([]sdui.TreeItem, 0, len(p.Others))
		for _, o := range p.Others {
			rows = append(rows, sdui.TreeItem{ID: awayOtherID + o.Workspace, Label: o.Name, Caption: o.Words})
		}
		head(sdui.TreeItem{ID: "away/others", Label: "Other workspaces"})
		block("others", rows)
	}
	body = append(body, p.notes()...)
	if b, ok := p.markButton(); ok {
		body = append(body, sdui.HStack(sdui.WithFill(b)), sdui.MutedText(awayStays))
	}
	return sdui.Scroll(sdui.VStack(body...))
}

func asActions(rows []sdui.TreeItem) []sdui.TreeItem {
	out := slices.Clone(rows)
	for i := range out {
		out[i].Action, out[i].Children = true, asActions(out[i].Children)
	}
	return out
}

func awayClock(at, now time.Time) string {
	at = at.In(time.Local)
	if now.Sub(at) < 24*time.Hour {
		return at.Format(clockForm)
	}
	return at.Format(weekdayForm)
}

func awayRead(at, now time.Time) string {
	at = at.In(time.Local)
	switch {
	case sameDay(at, now.In(time.Local)):
		return at.Format(clockForm)
	case now.Sub(at) < news.Keep:
		return at.Format(clockForm) + " on " + at.Format("Monday")
	}
	return at.Format(clockForm) + " on " + at.Format("2 Jan")
}

func awaySpanWords(spans []news.Span, now time.Time) string {
	switch len(spans) {
	case 0:
		return ""
	case 1:
		since, until := spans[0].Since.In(time.Local), spans[0].Until.In(time.Local)
		from, to := since.Format(clockForm), until.Format(clockForm)
		if now.Sub(since) >= weekdayRange {
			from, to = since.Format(dateForm), until.Format(dateForm)
		} else if !sameDay(since, until) {
			from, to = since.Format(weekdayForm), until.Format(weekdayForm)
		} else if !sameDay(since, now.In(time.Local)) {
			from = since.Format(weekdayForm)
		}
		return from + " – " + to + " · " + awayLength(until.Sub(since))
	}
	first := spans[0].Since
	for _, sp := range spans {
		if sp.Since.Before(first) {
			first = sp.Since
		}
	}
	return fmt.Sprintf("Away %d times since %s", len(spans), first.In(time.Local).Format(dayForm))
}

func awayLength(d time.Duration) string {
	h, m := int(d.Minutes())/60, int(d.Minutes())%60
	switch {
	case h == 0:
		return strconv.Itoa(max(m, 1)) + " min"
	case m == 0:
		return strconv.Itoa(h) + " h"
	}
	return fmt.Sprintf("%d h %d min", h, m)
}
