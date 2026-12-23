package main

import (
	"context"
	"errors"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	formBranches = "branches"

	actionBranchesOpen  = "branchesOpen"
	actionBranchesDraft = "branchesDraft"

	branchesIcon    = "arrow.triangle.branch"
	branchesLabel   = "Branches…"
	branchesTitle   = "Branches"
	branchesKeyLine = "⌘↩ apply · Esc close"
	headingLandIn   = "Cards land in"
	headingName     = "Name of a card's branch"
	textOneCard     = "One card can land somewhere else. Choose it when you add or edit the card."
	textFields      = "{number} is the card's number, {slug} its title in Latin letters."
	textKeepNames   = "Branches that exist keep their names."
	textOtherWaits  = "The change that waits to be switched on has other branches. Applying sets these there too."
)

type branchesDraft struct {
	Base, Name string
	Typed      string
	NameErr    string
	Changed    bool
}

type stripRow struct {
	node   string
	icon   string
	label  string
	action string
	key    string
	words  []sdui.Node
	open   bool
}

func (r stripRow) button(id, icon string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/"+r.node, r.label, icon), r.action), sdui.VariantSecondary)
}

func settingsStrip(id string, rows []stripRow, mac bool) sdui.Node {
	lines := make([]sdui.Node, 0, len(rows))
	for _, r := range rows {
		if !mac {
			lines = append(lines, sdui.WithGap(sdui.VStack(append(slices.Clone(r.words), sdui.HStack(r.button(id, r.icon)))...), buttonGap))
			continue
		}
		line := []sdui.Node{sdui.Icon(r.icon), sdui.VStack(r.words...), sdui.Spacer()}
		if !r.open {
			line = append(line, sdui.WithHint(r.button(id, ""), r.key))
		}
		lines = append(lines, sdui.WithGap(sdui.HStack(line...), 2*formGap))
	}
	inset, gap := sdui.InsetFoot, buttonGap
	if !mac {
		inset, gap = sdui.InsetPage, sectionGap
	}
	return sdui.VStack(sdui.WithInset(sdui.WithGap(sdui.VStack(lines...), gap), inset), sdui.Divider())
}

func (a *app) branchesRow(b Board, open bool) stripRow {
	line := headingLandIn + " " + baseOf(b) + "."
	if b.Pending != nil {
		line = "Now: cards land in " + baseOf(b) + "."
	}
	return stripRow{node: formBranches, icon: branchesIcon, label: branchesLabel, action: actionBranchesOpen, key: "b", words: []sdui.Node{sdui.Text(line)}, open: open}
}

func branchesFormPage(board string) string {
	return howtoPage(board) + "?" + queryForm + "=" + formBranches
}

func newBranchesForm(b Board) pageForm {
	return pageForm{Kind: formBranches, Branch: branchPick{Value: b.Base}, Branches: branchesDraft{Base: b.Base, Name: b.BranchName, Typed: branchTemplate(b)}}
}

func (a *app) openedBranches(ctx context.Context, ws string, b Board) pageForm {
	f := newBranchesForm(b)
	f.Branch, _ = f.Branch.refused(a.checkBase(ctx, ws, b.Repo, b.Base, b.Ends == endsPR))
	return f
}

func (a *app) branchesFormOf(ref string, f pageForm, b Board, mac bool) pageForm {
	if a.watches() {
		return f
	}
	if f.Kind == "" && !mac {
		if _, q := pageQuery(ref); q.Get(queryForm) == formBranches {
			f = newBranchesForm(b)
		}
	}
	if d := f.Branches; f.Kind == formBranches && (d.Base != b.Base || d.Name != b.BranchName) {
		f = newBranchesForm(b)
		f.Branches.Changed = true
	}
	return f
}

func (a *app) boardField(ws, id string, b Board, mac bool) branchField {
	rows, _ := a.branchRows(ws, b)
	f := branchField{id: id + "/form/base", board: baseOf(b), empty: b.Base, rows: rows}
	if !mac {
		f.action = actionBranch
	}
	return f
}

func (f pageForm) withBranches(field branchField, id string, fields map[string]string) pageForm {
	f.Branch = field.read(f.Branch, fields)
	if name, ok := fields[id+"/form/name"]; ok && name != f.Branches.Typed {
		f.Branches.Typed, f.Branches.NameErr = name, ""
		if err := checkTemplate(branchTemplate(Board{BranchName: cleanTemplate(name)})); err != nil {
			f.Branches.NameErr = strings.TrimPrefix(err.Error(), invalidParams)
		}
	}
	f.Branches.Changed = false
	return f
}

func (f pageForm) nextBranches() (base, name string) {
	if f.Branch.Typing && f.Branch.Value == "" {
		return f.Branches.Base, cleanTemplate(f.Branches.Typed)
	}
	return f.Branch.Value, cleanTemplate(f.Branches.Typed)
}

func (f pageForm) branchesRefused() bool {
	return f.Branches.Changed || f.Branches.NameErr != "" || f.Branch.Err != ""
}

func (f pageForm) branchesMove(mac bool) bool {
	base, _ := f.nextBranches()
	return f.branchesReady() || !mac && !f.Branches.Changed && f.Branch.Err == "" && base != f.Branches.Base
}

func (f pageForm) branchesReady() bool {
	base, name := f.nextBranches()
	d := f.Branches
	return !f.branchesRefused() && (base != d.Base || name != d.Name)
}

func (a *app) branchesForm(ws, id string, b Board, f pageForm, mac bool) sdui.Node {
	d := f.Branches
	var body []sdui.Node
	if d.Changed {
		body = append(body, sdui.WithTone(sdui.Text(textChanged), toneWarning))
	}
	body = append(body, section(sdui.MutedText(headingLandIn), a.boardField(ws, id, b, mac).node(f.Branch), sdui.MutedText(textOneCard)))
	name := sdui.TextField(id+"/form/name", d.Typed, defaultBranchName)
	if d.NameErr != "" {
		body = append(body, section(sdui.MutedText(headingName), sdui.WithError(name, d.NameErr)))
	} else {
		_, next := f.nextBranches()
		like := exampleCard(a.store.cards(ws, b.ID))
		gets := branchName(Board{BranchName: next}, like, nil)
		hint, label := textFields, "#"+cardNo(like)+" gets"
		if !mac {
			hint, label = textFields+" "+textKeepNames, "Now "+label
		}
		body = append(body,
			section(sdui.MutedText(headingName), name, sdui.MutedText(hint)),
			section(sdui.MutedText(label), sdui.Text(gets)))
	}
	apply := sdui.WithForm(sdui.WithShortcut(sdui.WithAction(sdui.Button(id+"/form/apply", "Apply", ""), actionApply), "cmd+return"))
	if mac && f.branchesRefused() {
		apply = sdui.WithDisabled(apply)
	}
	foot := sdui.HStack(sdui.WithVariant(apply, sdui.VariantSecondary), cancelButton(id, mac))
	if f.branchesMove(mac) {
		apply = sdui.WithVariant(apply, sdui.VariantPrimary)
		text := strings.Join(append([]string{"Not applied yet."}, a.branchesEffect(ws, b, f)...), " ")
		foot = sdui.WithGap(sdui.VStack(sdui.Text(text), sdui.HStack(apply, cancelButton(id, mac))), formGap)
	}
	if !mac {
		header := sdui.Header(branchesTitle, sdui.HeaderProps{Meta: b.Title, Large: true})
		fields := sdui.WithInset(sdui.WithGap(sdui.VStack(body...), sectionGap), sdui.InsetPage)
		return sdui.WithAction(sdui.Form(id+"/form", sdui.Scroll(sdui.VStack(header, fields)), sdui.Divider(), sdui.WithInset(foot, sdui.InsetPage)), actionApply)
	}
	shut := sdui.WithIconOnly(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/close", "Close", "xmark"), actionCloseForm), sdui.VariantGhost))
	aside := sdui.WithInset(sdui.WithGap(sdui.VStack(
		sdui.HStack(sdui.StrongText(branchesTitle), sdui.Spacer(), shut),
		sdui.FitScroll(sdui.WithGap(sdui.VStack(body...), sectionGap)),
		sdui.WithGap(sdui.VStack(sdui.Divider(), foot), 2*formGap),
	), 2*formGap), sdui.InsetPage)
	return sdui.WithAutosave(sdui.WithAction(sdui.Form(id+"/form", aside), actionBranchesDraft))
}

func (a *app) branchesEffect(ws string, b Board, f pageForm) []string {
	base, name := f.nextBranches()
	var out []string
	if to := baseOf(Board{Base: base}); to != baseOf(b) {
		out = append(out, moveSentence(b, to, a.store.cards(ws, b.ID)))
	}
	if name != b.BranchName {
		out = append(out, textKeepNames)
	}
	if p := b.Pending; p != nil && (p.Base != b.Base && p.Base != base || p.BranchName != b.BranchName && p.BranchName != name) {
		out = append(out, textOtherWaits)
	}
	return out
}

func branchesChanged(live, next Board) bool {
	return baseOf(live) != baseOf(next) || live.BranchName != next.BranchName
}

func (a *app) branchesChange(ws string, live Board) (out []sdui.Node, shown map[mergePart]bool) {
	next := *live.Pending
	cards := a.store.cards(ws, live.ID)
	shown = map[mergePart]bool{}
	if x, y := baseOf(live), baseOf(next); x != y {
		shown[branchesLand] = true
		out = append(out, nowThen(headingLandIn, x, y))
	}
	if live.BranchName != next.BranchName {
		shown[branchesNames] = true
		like := exampleCard(cards)
		out = append(out, nowThen(headingName, branchName(live, like, nil), branchName(next, like, nil)))
	}
	if to := baseOf(next); to != baseOf(live) {
		out = append(out, sdui.Text(moveSentence(live, to, cards)))
	}
	return out, shown
}

const (
	proposedByWriter = "writer"
	proposedByFile   = "file"
)

func (a *app) proposedLine(ws string, authors []Editor) string {
	if len(authors) == 0 {
		return ""
	}
	last := slices.MaxFunc(authors, func(x, y Editor) int { return x.At.Compare(y.At) })
	if last.By == authorUnknown {
		return ""
	}
	who := a.whoName(ws, last.By)
	switch last.From {
	case proposedByWriter:
		who = "the Board writer"
	case proposedByFile:
		who = "a board file"
	}
	if len(authors) > 1 {
		who += " and others"
	}
	return "From " + who + ", " + whenText(last.At, a.now())
}

func (a *app) openBranches(ctx context.Context, ws, id string, b Board, mac bool) (any, error) {
	if !mac {
		page := branchesFormPage(b.ID)
		a.setForm(ws, page, a.openedBranches(ctx, ws, b))
		return openPage(page), nil
	}
	a.setForm(ws, id, a.openedBranches(ctx, ws, b))
	return nil, a.focusNode(ctx, ws, id, "form/base")
}

func (a *app) branchesAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, b Board, mac bool) (out any, handled bool, err error) {
	ws := ev.WorkspaceID
	action := ev.Action
	switch action {
	case actionBranchesOpen:
		out, err = a.openBranches(ctx, ws, id, b, mac)
		return out, true, err
	case actionKey:
		if combo, _ := stringValue(ev.Value); combo != "esc" {
			return nil, false, nil
		}
		action = actionCloseForm
	case actionBranchesDraft, actionBranch, actionCloseForm, actionApply:
	default:
		return nil, false, nil
	}
	f := a.branchesFormOf(ref, a.form(ws, id), b, mac)
	if f.Kind != formBranches {
		return nil, action == actionBranchesDraft || action == actionBranch, nil
	}
	if action == actionCloseForm {
		out, err = a.closeBranches(ctx, ws, id, b, mac)
		return out, true, err
	}
	field, was := a.boardField(ws, id, b, mac), f.Branch
	fields := fieldsValue(ev.Value)
	if action == actionBranch {
		picked, _ := stringValue(ev.Value)
		fields = map[string]string{field.focus(was): picked}
	}
	f = f.withBranches(field, id, fields)
	a.setForm(ws, id, f)
	switch {
	case f.Branch.Typing != was.Typing:
		if mac {
			err = a.focusField(ctx, ws, id, field.focus(f.Branch))
		}
	case action != actionApply:
		if f.Branch.Value != was.Value {
			a.checkTyped(ctx, ws, id, b, f)
		}
	case f.branchesReady():
		out, err = a.applyBranches(ctx, ev, id, b, f, mac)
	case !f.branchesRefused():
		out, err = a.closeBranches(ctx, ws, id, b, mac)
	}
	return out, true, err
}

func (a *app) checkTyped(ctx context.Context, ws, id string, b Board, f pageForm) {
	base, _ := f.nextBranches()
	if base == f.Branches.Base {
		return
	}
	p, refused := f.Branch.refused(a.checkBase(ctx, ws, b.Repo, base, b.Ends == endsPR))
	if now := a.form(ws, id); refused && now.Kind == formBranches && now.Branch == f.Branch {
		now.Branch = p
		a.setForm(ws, id, now)
	}
}

func (a *app) applyBranches(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, f pageForm, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, name := f.nextBranches()
	args := branchesSetArgs{Board: b.ID, Base: base, BranchName: name, ExpectBase: &f.Branches.Base, ExpectName: &f.Branches.Name}
	_, err := a.run(ctx, ev, cmdid.FactoryBranchesSet, args)
	switch {
	case errors.Is(err, errBranchesStale):
		return nil, nil
	case err != nil:
		return nil, a.refuseBranch(ctx, ws, id, f, a.boardField(ws, id, b, mac), err, mac)
	}
	return a.closeBranches(ctx, ws, id, b, mac)
}

func (a *app) closeBranches(ctx context.Context, ws, id string, b Board, mac bool) (any, error) {
	a.setForm(ws, id, pageForm{})
	if !mac {
		return replacePage(howtoPage(b.ID)), nil
	}
	return nil, a.focusKeys(ctx, ws, id)
}
