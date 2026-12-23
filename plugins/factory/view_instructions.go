package main

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionTextsApply   = "textsApply"
	actionTextsAdd     = "textsAdd"
	actionTextsCompare = "textsCompare"

	formTexts = "instructions"

	textsPrefix = "texts:"
	textsAdd    = "/form/add/"
	keyOfRole   = "role"
	keyOfStep   = "step-"

	iconTexts    = "text.alignleft"
	wordTexts    = "Instructions"
	fieldLines   = 10
	changedLines = 12
	wholeText    = 600

	textsKeyLine   = "⌘↩ apply · Esc cancel"
	textTextsStale = "The instructions changed after you opened this form. Your text is still here: Apply again puts it in place of the new one."
	textLastWins   = "When two texts disagree, the one read last wins."
)

type textsDraft struct {
	Was   roleTexts
	Typed map[string]string
	Bad   map[string]string
	Open  []string
	Turn  string
	Role  bool
}

func textsPage(board, role string) string {
	return teamPage(board) + "?" + url.Values{queryForm: {formTexts}, queryRole: {role}}.Encode()
}

func (a *app) newTextsForm(b Board, r Role) pageForm {
	return pageForm{Kind: formTexts, Step: r.ID, Texts: textsDraft{Was: allTexts(b, r), Turn: strconv.FormatInt(time.Now().UnixNano(), 36)}}
}

func allTexts(b Board, r Role) roleTexts {
	out := roleTexts{Text: &r.Instructions}
	for _, s := range roleSteps(b, r) {
		out.Steps = append(out.Steps, stepText{Step: s.ID, Text: s.Instructions})
	}
	return out
}

func (d textsDraft) field(id, key string) string {
	return id + "/form/" + d.Turn + "/" + key
}

func (d textsDraft) typed(key, was string) string {
	if text, ok := d.Typed[key]; ok {
		return text
	}
	return was
}

func (d textsDraft) shows(s Step, only bool) bool {
	was, _ := d.Was.step(s.ID)
	return was != "" || !only && slices.Contains(d.Open, s.ID)
}

func textsLine(b Board, r Role) (first, more string) {
	first = r.Instructions
	var rest []string
	for _, s := range roleSteps(b, r) {
		switch {
		case s.Instructions == "":
		case first == "":
			first = s.Instructions
		default:
			rest = append(rest, stepWord(r, s))
		}
	}
	switch len(rest) {
	case 0:
	case 1:
		more = "1 more for " + rest[0]
	default:
		more = strconv.Itoa(len(rest)) + " more"
	}
	return clip(strings.Join(paragraphs(first), " "), maxSourceWords*4), more
}

func textsRow(b Board, r Role) (sdui.Item, bool) {
	text, more := textsLine(b, r)
	item := sdui.Item{ID: textsPrefix + r.ID, Label: wordTexts, Detail: text, Icon: iconTexts, Grid: &sdui.ItemGrid{Label: wordTexts, Detail: text, Wide: true, Apart: true}}
	if more != "" {
		item.Caption, item.Grid.Now = more, []sdui.GridNow{{Text: more}}
	}
	return item, text != ""
}

func (a *app) openTexts(ctx context.Context, ws, id string, b Board, role string, from pageForm, mac bool) (any, error) {
	r, ok := roleOf(b, role)
	if !ok || a.watches() {
		return nil, nil
	}
	f := a.newTextsForm(b, r)
	if from.Kind == formFill {
		f.Base, f.Draft, f.Cursor, f.Texts.Role = from.Base, from.Draft, from.Cursor, true
	}
	if !mac {
		page := textsPage(b.ID, r.ID)
		a.setForm(ws, page, f)
		return openPage(page), nil
	}
	if !f.Texts.Role {
		a.moveCursor(ws, id, func(string) string {
			if _, shown := textsRow(b, r); shown {
				return textsPrefix + r.ID
			}
			return fillPrefix + r.ID
		})
	}
	a.setForm(ws, id, f)
	return nil, a.focusNode(ctx, ws, id, strings.TrimPrefix(f.Texts.field(id, f.Texts.firstKey(b, r)), id+"/"))
}

func (d textsDraft) firstKey(b Board, r Role) string {
	if r.Instructions == "" {
		for _, s := range roleSteps(b, r) {
			if s.Instructions != "" {
				return keyOfStep + s.ID
			}
		}
	}
	return keyOfRole
}

func (a *app) textsFormView(ws, id string, b Board, r Role, f pageForm, mac bool) sdui.Node {
	d, steps := f.Texts, roleSteps(b, r)
	one := len(steps) < 2
	block := func(key, title, was, hint string) sdui.Node {
		field := sdui.WithLimit(sdui.WithLines(sdui.TextField(d.field(id, key), d.typed(key, was), hint), fieldLines), maxInstructions)
		if bad := d.Bad[key]; bad != "" {
			field = sdui.WithError(field, bad)
		}
		return section(sdui.StrongText(title), field)
	}
	every := "Every " + r.Title + " step"
	if one {
		every = wordTexts
	}
	nodes := []sdui.Node{sdui.MutedText(a.readersSentence(ws, b, r)), block(keyOfRole, every, *d.Was.Text, "E.g. Look at the page in both themes before you approve.")}
	for _, s := range steps {
		was, _ := d.Was.step(s.ID)
		if d.shows(s, one) {
			nodes = append(nodes, block(keyOfStep+s.ID, "Only "+s.Title, was, "What only this step needs"))
			continue
		}
		if !one {
			nodes = append(nodes, sdui.HStack(sdui.WithAction(sdui.Button(id+textsAdd+s.ID, "Add for "+s.Title, "plus"), actionTextsAdd)))
		}
	}
	if line, ok := a.waitingTexts(b, r); ok {
		compare := sdui.WithAction(sdui.Button(id+"/form/compare", "Compare", ""), actionTextsCompare)
		nodes = append(nodes, sdui.WithTone(sdui.Text(line), toneWarning), sdui.HStack(compare))
	}
	if f.Error != "" {
		nodes = append(nodes, sdui.WithTone(sdui.Text(f.Error), toneWarning))
	}
	apply := sdui.WithForm(primary(sdui.WithAction(sdui.Button(id+"/form/apply", "Apply", ""), actionTextsApply)))
	if !mac {
		apply = sdui.WithFill(apply)
	}
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	nodes = append(nodes, sdui.Divider())
	if line := a.oldTextLine(ws, b, func(s Step) bool { return s.Role == r.ID }); line != "" {
		nodes = append(nodes, sdui.MutedText(line))
	}
	nodes = append(nodes, sdui.HStack(apply, cancel))
	body := sdui.Form(id+"/form/"+d.Turn, sdui.WithGap(sdui.VStack(nodes...), 2*formGap))
	if d.Typed == nil {
		body = sdui.WithNeedsEdit(body)
	}
	title := "Instructions for " + r.Title
	if !mac {
		return sdui.VStack(sdui.Header(title, sdui.HeaderProps{Meta: b.Title, Large: true}), sdui.Scroll(sdui.WithInset(sdui.VStack(body), sdui.InsetPage)))
	}
	head := sdui.HStack(sdui.WithLines(sdui.StrongText(title), 2), sdui.Spacer(), closeFormButton(id))
	return sdui.Scroll(sdui.WithInset(sdui.VStack(head, body), sdui.InsetPage))
}

func (a *app) readersSentence(ws string, b Board, r Role) string {
	who := a.workers(ws, r)
	switch {
	case len(who) == 0:
		return "Nobody has this role on " + b.Title + " now. Whoever takes it reads this. " + textLastWins
	case isUserAddress(who[0]):
		for _, s := range roleSteps(b, r) {
			if s.Gate != nil && s.Gate.Fallback != nil {
				return "You have this role on " + b.Title + ". " + a.shortName(ws, s.Gate.Fallback.To) + " reads this when it decides for you."
			}
		}
		return "You have this role on " + b.Title + ". An agent that takes it later reads this."
	}
	verb, after := " reads", "its"
	if len(who) > 1 {
		verb, after = " read", "their"
	}
	line := a.workersText(ws, who) + verb + " this on " + b.Title
	if isAgentAddress(who[0]) {
		line += ", after " + after + " own instructions"
	}
	return line + ". " + textLastWins
}

func (a *app) waitingTexts(b Board, r Role) (string, bool) {
	if b.Pending == nil {
		return "", false
	}
	next, ok := roleOf(*b.Pending, r.ID)
	if !ok {
		return "", false
	}
	now, then := allTexts(b, r), allTexts(*b.Pending, next)
	if *now.Text == *then.Text && then.holds(now) {
		return "", false
	}
	who, at := a.pendingAuthor(b)
	line := upperFirst(who) + " also " + haveWord(who) + " a new text here"
	if at != "" {
		line += ", from " + at
	}
	return line + ". Apply uses your text now. Switching that change on replaces it.", true
}

func haveWord(who string) string {
	if who == plainYou {
		return "have"
	}
	return "has"
}

func (a *app) pendingAuthor(b Board) (who, at string) {
	who = "an agent"
	if len(b.PendingBy) == 0 {
		return who, ""
	}
	last := slices.MaxFunc(b.PendingBy, func(x, y Editor) int { return x.At.Compare(y.At) })
	switch last.By {
	case userLocal:
		who = a.voice(plainYou, "%s")
	case authorUnknown:
		who = "an earlier author"
	}
	if last.At.IsZero() {
		return who, ""
	}
	return who, whenText(last.At, a.now())
}

func (a *app) oldTextLine(ws string, b Board, touched func(Step) bool) string {
	var cards []Card
	for _, c := range a.store.cards(ws, b.ID) {
		if s, ok := stepOf(b, c.Step); ok && touched(s) && c.State == stateWorking {
			if cl, claimed := a.store.claim(ws, c.ID); claimed && !isHuman(cl.Agent) {
				cards = append(cards, c)
			}
		}
	}
	switch len(cards) {
	case 0:
		return ""
	case 1:
		return cardNumbers(cards) + " ends its step with the old text. The next steps start with the new one."
	}
	return cardNumbers(cards) + " end their steps with the old text. The next steps start with the new one."
}

func (a *app) textsAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, b Board, f pageForm, mac bool) (out any, handled bool, err error) {
	ws := ev.WorkspaceID
	r, ok := roleOf(b, f.Step)
	if !ok || f.Kind != formTexts {
		return nil, false, nil
	}
	switch ev.Action {
	case actionTextsAdd:
		step, _ := strings.CutPrefix(ev.NodeID, id+textsAdd)
		if s, ok := stepOf(b, step); ok && s.Role == r.ID && !slices.Contains(f.Texts.Open, step) {
			a.editForm(ws, id, func(f *pageForm) { f.Texts.Open = append(slices.Clone(f.Texts.Open), step) })
		}
		if mac {
			err = a.focusNode(ctx, ws, id, strings.TrimPrefix(f.Texts.field(id, keyOfStep+step), id+"/"))
		}
		return nil, true, err
	case actionTextsCompare:
		out, err = a.show(ctx, ws, howtoPage(b.ID), mac)
		return out, true, err
	case actionTextsApply:
		done, err := a.applyTexts(ctx, ev, id, b, r, f)
		if err != nil || !done {
			return nil, true, err
		}
		out, err = a.closeTeamForm(ctx, ws, id, ref, b, mac)
		return out, true, err
	}
	return nil, false, nil
}

func (a *app) applyTexts(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, r Role, f pageForm) (done bool, err error) {
	d, fields := f.Texts, fieldsValue(ev.Value)
	args := instructionsSetArgs{Board: b.ID, Role: r.ID}
	typed, bad := map[string]string{}, map[string]string{}
	read := func(key, was string) (string, bool) {
		text, ok := fields[d.field(id, key)]
		if !ok {
			return "", false
		}
		typed[key] = text
		text = instructionsOf(&text, "")
		if over := utf8.RuneCountInString(text) - maxInstructions; over > 0 {
			bad[key] = countNoun(over, "character") + " too many. The limit is " + strconv.Itoa(maxInstructions) + "."
		}
		return text, text != was
	}
	if text, changed := read(keyOfRole, *d.Was.Text); changed {
		args.Text, args.ExpectText = &text, d.Was.Text
	}
	for _, s := range d.Was.Steps {
		if text, changed := read(keyOfStep+s.Step, s.Text); changed {
			args.Steps, args.ExpectSteps = append(args.Steps, stepText{Step: s.Step, Text: text}), append(args.ExpectSteps, s)
		}
	}
	keep := func(edit func(*pageForm)) {
		a.editForm(ev.WorkspaceID, id, func(f *pageForm) {
			f.Texts.Typed, f.Texts.Bad, f.Error = typed, bad, ""
			edit(f)
		})
	}
	switch {
	case len(bad) > 0:
		keep(func(*pageForm) {})
		return false, nil
	case args.Text == nil && len(args.Steps) == 0:
		return true, nil
	}
	_, err = a.run(ctx, ev, cmdid.FactoryInstructionsSet, args)
	if !errors.Is(err, errInstructionsStale) {
		if err != nil {
			keep(func(*pageForm) {})
		}
		return err == nil, err
	}
	now, _ := a.store.board(ev.WorkspaceID, b.ID)
	role, ok := roleOf(now, r.ID)
	if !ok {
		return false, errRoleNotFound
	}
	keep(func(f *pageForm) { f.Texts.Was, f.Error = allTexts(now, role), textTextsStale })
	return false, nil
}

func (a *app) boardTextsNode(ws, id string, ag Agent) (sdui.Node, bool) {
	var items []sdui.Item
	for _, b := range a.store.boards(ws) {
		for _, r := range b.Roles {
			text, more := textsLine(b, r)
			if text == "" || !fills(ag, r) {
				continue
			}
			target := textsPage(b.ID, r.ID)
			items = append(items, sdui.Item{ID: target, Label: b.Title + keySeparator + r.Title, Caption: text, Detail: more, Icon: iconTexts})
		}
	}
	if len(items) == 0 || a.watches() {
		return sdui.Node{}, false
	}
	return section(sdui.StrongText("Instructions from its boards"), sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/boardTexts", items, ""), actionOpen))), true
}

func (a *app) textChanges(next Board, changes []boardChange) []sdui.Node {
	var out []sdui.Node
	for _, c := range changes {
		if c.Text == nil {
			continue
		}
		title := wordTexts + ", only " + titleOfStep(next, c.Key)
		if id, ok := strings.CutPrefix(c.Key, spaceRole); ok {
			r, _ := roleOf(next, id)
			title = wordTexts + ", every " + r.Title + " step"
		}
		now, then, same := c.Text.shown()
		out = append(out, nowThenOf(title, sdui.WithLines(sdui.MutedText(now), changedLines), sdui.WithLines(sdui.Text(then), changedLines)))
		if same > 0 {
			out = append(out, sdui.MutedText("The other "+countNoun(same, "paragraph")+" "+stayWord(same)+" the same."))
		}
	}
	return out
}

func stayWord(n int) string {
	if n == 1 {
		return "stays"
	}
	return "stay"
}

func titleOfStep(b Board, id string) string {
	s, _ := stepOf(b, id)
	if s.Title == "" {
		return id
	}
	return s.Title
}

func touchedBy(changes []boardChange) func(Step) bool {
	return func(s Step) bool {
		return slices.ContainsFunc(changes, func(c boardChange) bool {
			return c.Text != nil && (c.Key == s.ID || c.Key == spaceRole+s.Role)
		})
	}
}
