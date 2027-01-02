package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionBranch       = "branch"
	actionChooseBranch = "chooseBranch"

	branchListTimeout = 3 * time.Second

	anotherBranch = "/another"
	typedSuffix   = "/typed"

	labelLandsIn  = "Merge into"
	labelAgain    = "Try again"
	labelAnother  = "Another branch"
	textEveryStep = "Every step works on the code of this branch, and the card merges into it."
	textOfEpic    = "Fixed: the epic of this card says where its cards land."
	textFixed     = "Fixed: the code of this card already started from "
)

type branchPick struct {
	Value  string
	Typing bool
	Err    string
}

type branchField struct {
	id     string
	action string
	typed  string
	board  string
	empty  string
	quiet  bool
	rows   []string
}

var branchText = strings.NewReplacer("_", `\_`, "`", "\\`", "<", `\<`, "&", `\&`)

func boldBranch(name string) string { return "**" + branchText.Replace(name) + "**" }

func (a *app) warmBranches(ctx context.Context, ws, repo string) {
	if a.exec == nil || a.ui == nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, branchListTimeout)
	defer cancel()
	list, err := a.exec.Branches(rctx, ws, repo)
	if err != nil && !errors.Is(err, errNoRepo) {
		logUI("list the branches", err)
		return
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	a.ui.pages(ws).branches[repo] = list
}

func (a *app) branchRows(ws string, b Board) ([]string, bool) {
	var list BranchList
	read := false
	if a.ui != nil {
		a.ui.mu.Lock()
		list, read = a.ui.pages(ws).branches[b.Repo]
		a.ui.mu.Unlock()
	}
	return branchChoices(b, a.store.cardsAll(ws, ""), list, read)
}

func (f branchField) node(p branchPick) sdui.Node {
	var n sdui.Node
	if p.Typing {
		n = sdui.TextField(f.id+typedSuffix, p.Value, f.board)
		if f.typed != "" {
			n = sdui.WithAction(n, f.typed)
		}
	} else {
		options := []sdui.Option{{Value: f.empty, Label: f.board}}
		names := slices.Clone(f.rows)
		if p.Value != f.empty {
			names = append(names, p.Value)
		}
		for _, name := range names {
			if name != f.board && !slices.ContainsFunc(options, func(o sdui.Option) bool { return o.Label == name }) {
				options = append(options, sdui.Option{Value: name, Label: name})
			}
		}
		n = sdui.Select(f.id, append(options, sdui.Option{Value: anotherBranch, Label: labelAnother}), p.Value)
		if f.action != "" {
			n = sdui.WithAction(n, f.action)
		}
		if f.quiet && p.Value == f.empty && p.Err == "" {
			n = sdui.WithPlain(n)
		}
	}
	if p.Err != "" {
		n = sdui.WithError(n, p.Err)
	}
	return n
}

func (f branchField) focus(p branchPick) string {
	if p.Typing {
		return f.id + typedSuffix
	}
	return f.id
}

func (p branchPick) picked(value string) branchPick {
	if value == anotherBranch {
		return branchPick{Typing: true}
	}
	if value = strings.TrimSpace(value); value != p.Value {
		p.Value, p.Err = value, ""
	}
	return p
}

func (f branchField) read(p branchPick, fields map[string]string) branchPick {
	if value, ok := fields[f.focus(p)]; ok {
		return p.picked(value)
	}
	return p
}

func (p branchPick) refused(err error) (branchPick, bool) {
	bad, ok := errors.AsType[baseError](err)
	if ok {
		p.Err = bad.words()
	}
	return p, ok
}

func (a *app) cardField(ws, id string, b Board) (branchField, bool) {
	rows, show := a.branchRows(ws, b)
	return branchField{id: id + "/form/base/" + b.ID, board: baseOf(b), quiet: true, rows: rows}, show
}

func pickOf(c Card, b Board) branchPick {
	if !ownTarget(c, b) {
		return branchPick{}
	}
	return branchPick{Value: c.Base}
}

func (a *app) editRows(ws, id string, b Board, c Card) []sdui.Node {
	switch {
	case c.Part != nil:
		return nil
	case c.InEpic != nil:
		return []sdui.Node{section(labeled(labelLandsIn, sdui.Text(landsIn(c, b))), sdui.MutedText(textOfEpic))}
	case c.Branch != "":
		return []sdui.Node{section(labeled(labelLandsIn, sdui.Text(landsIn(c, b))), sdui.MutedText(textFixed+landsIn(c, b)+"."))}
	}
	p := pickOf(c, b)
	if s := c.Stuck; s != nil && s.Kind == stuckNoBranch && c.Branch == "" && s.Branch == p.Value {
		p.Err = baseError{Kind: baseNotLocal, Branch: p.Value}.words()
	}
	f, show := a.cardField(ws, id, b)
	if !show && p == (branchPick{}) {
		return nil
	}
	return []sdui.Node{f.localRow(p, f.id+typedSuffix)}
}

func (f branchField) localRow(p branchPick, typedID string) sdui.Node {
	typed := sdui.TextField(typedID, "", f.board)
	typed.ShowIf = fieldIs(f.id, anotherBranch)
	hint := sdui.MutedText("Empty means " + f.board + ", as the board.")
	hint.ShowIf = typed.ShowIf
	every := sdui.MutedText(textEveryStep)
	every.ShowIf = sdui.Expr("!empty(field('" + f.id + "')) && field('" + f.id + "') != '" + anotherBranch + "'")
	return section(labeled(labelLandsIn, f.node(p)), typed, hint, every)
}

func (a *app) openEdit(ctx context.Context, ws, id string, c Card, atBranch, mac bool) error {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	a.setForm(ws, id, pageForm{Kind: formEdit, BranchFirst: atBranch})
	switch {
	case !mac:
		return nil
	case !atBranch:
		return a.focusNode(ctx, ws, id, "form/title")
	}
	f, _ := a.cardField(ws, id, b)
	return a.focusField(ctx, ws, id, f.id)
}

func (a *app) focusField(ctx context.Context, ws, id, node string) error {
	return a.focusNode(ctx, ws, id, strings.TrimPrefix(node, id+"/"))
}

// branchSeen is the name of a branch for the person who reads: nothing without the right to see the work. Each text about where a card merges takes the name from here.
func (a *app) branchSeen(name string) string {
	if !a.seesWork() {
		return ""
	}
	return name
}

// intoSeen adds where the card goes to a text, or leaves the text alone for a person who may not read the name.
func (a *app) intoSeen(text, name string) string {
	if name = a.branchSeen(name); name == "" {
		return text
	}
	return text + " into " + name
}

func (a *app) landsLine(ws string, b Board, c Card) (sdui.Node, bool) {
	if !a.seesWork() || !ownTarget(c, b) || c.State == stateWontDo {
		return sdui.Node{}, false
	}
	if c.Landing != nil && c.Landing.Commit != "" {
		return sdui.Markdown("Merged into " + boldBranch(landsIn(c, b))), true
	}
	return sdui.Markdown("Merges into " + boldBranch(landsIn(c, b)) + ", not " + branchText.Replace(a.store.wholeBase(ws, b, c))), true
}

func (a *app) landNote(b Board, c Card) string {
	if !a.seesWork() || !ownTarget(c, b) || closed(c.State) {
		return ""
	}
	return "merges into " + midCut(landsIn(c, b), maxTileBranch)
}

// approveText says what an approval does. With names false it names no branch.
func approveText(b Board, c Card, names bool) string {
	once := onceDone(b, c)
	if !names {
		return "Approving merges the card" + once + "."
	}
	text := "Approving merges the card into " + mergeTarget(b, c)
	if once != "" && ownTarget(c, b) {
		text += ","
	}
	return text + once + "."
}

func mergeTarget(b Board, c Card) string {
	if ownTarget(c, b) {
		return landsIn(c, b) + ", not " + baseOf(b)
	}
	return landsIn(c, b)
}

func (a *app) stuckBranchNode(id string, b Board, c Card, s Stuck, formOpen, mac bool) (card sdui.Node, act string) {
	step, _ := stepOf(b, c.Step)
	w := s.words(c, a.seesWork())
	button := func(node, label, action string) sdui.Node {
		return sdui.WithAction(sdui.Button(id+"/stuck/"+node, label, ""), action)
	}
	again := button("again", labelAgain, actionTryAgain)
	choose := button("choose", labelAnother, actionChooseBranch)
	buttons, first := []sdui.Node{again, choose}, labelAgain
	switch {
	case c.Branch != "":
		buttons = []sdui.Node{again}
	case s.Kind == stuckNoBranch && c.Base != "":
		buttons, first = []sdui.Node{choose, again}, labelAnother
	case s.Kind == stuckNoBranch:
		buttons, first = []sdui.Node{button("branches", branchesLabel, actionBranchesOpen), again}, branchesLabel
	}
	for i := range buttons {
		if i > 0 || formOpen {
			buttons[i] = sdui.WithVariant(buttons[i], sdui.VariantSecondary)
			continue
		}
		buttons[i] = sdui.WithVariant(buttons[i], sdui.VariantPrimary)
		if mac {
			buttons[i], act = sdui.WithShortcut(buttons[i], keySend), first
		}
	}
	nodes := []sdui.Node{sdui.MutedText(holderTitle(b, step) + keySeparator + w.State), sdui.Markdown(boldBranch(w.Title))}
	if w.Text != "" {
		nodes = append(nodes, sdui.Text(w.Text))
	}
	return sdui.Card("danger", "exclamationmark.triangle", append(nodes, sdui.WithGap(sdui.HStack(buttons...), buttonGap))...), act
}

func editRevision(c Card, b Board) string {
	return revisionOf(c.ID, c.Title, c.Text, c.Base, c.Branch, baseOf(b))
}

func (a *app) saveEdit(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, fields map[string]string) error {
	ws := ev.WorkspaceID
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	if ev.Seen != editRevision(c, b) || a.form(ws, id).Kind != formEdit {
		return errFormChanged
	}
	title, text := fields[id+"/form/title"], fields[id+"/form/text"]
	args := cardSetArgs{Seen: ev.Seen, Card: c.ID, Title: &title, Text: &text}
	field, _ := a.cardField(ws, id, b)
	if base, ok := fields[field.id]; ok && c.Branch == "" && c.Part == nil {
		if base == anotherBranch {
			base = strings.TrimSpace(fields[field.id+typedSuffix])
		}
		if base != pickOf(c, b).Value {
			args.Base = &base
		}
	}
	if _, err := a.run(ctx, ev, cmdid.FactoryCardSet, args); err != nil {
		if bad, ok := errors.AsType[baseError](err); ok {
			return errors.New(bad.words())
		}
		return err
	}
	a.setForm(ws, id, pageForm{})
	return nil
}

func (a *app) showBranches(ctx context.Context, ws, board string, mac bool) (any, error) {
	b, ok := a.store.board(ws, board)
	if !ok {
		return nil, errBoardNotFound
	}
	if !mac {
		a.setForm(ws, branchesFormPage(b.ID), a.openedBranches(ctx, ws, b))
		return a.show(ctx, ws, branchesFormPage(b.ID), mac)
	}
	page := howtoPage(b.ID)
	a.setForm(ws, page, a.openedBranches(ctx, ws, b))
	if _, err := a.show(ctx, ws, page, mac); err != nil {
		return nil, err
	}
	return nil, a.focusNode(ctx, ws, page, "form/base")
}
