package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/texts"
)

const partNotes = 6000

func planningStep(b Board, step Step) bool {
	code, ok := developerStep(b)
	return ok && step.Role == code.Role && beforeCode(b, step.ID)
}

func (a *app) swarmPrompt(ctx context.Context, ws string, b Board, c Card, step Step) (string, error) {
	switch {
	case c.Part != nil:
		return a.partPrompt(ctx, ws, b, c, step)
	case c.Split != nil && c.Split.Made:
		if beforeCode(b, step.ID) {
			return replanPrompt(c, a.store.partsOf(ws, c.ID)), nil
		}
		if code, ok := developerStep(b); ok && step.ID == code.ID {
			return a.assemblyPrompt(ctx, ws, b, c)
		}
		if step.Role != "" && c.Split.Done {
			return seamsPrompt(a.store.partsOf(ws, c.ID)), nil
		}
	case planningStep(b, step):
		return cutPrompt(), nil
	case beforeCode(b, step.ID) && c.Split != nil && len(c.Split.Plan) > 0:
		return cutReviewPrompt(c), nil
	}
	return "", nil
}

func cutPrompt() string {
	limit := thousands(maxPartLines)
	return fmt.Sprintf(`## Parts of a big card
When you expect more than about %s lines of code, cut the card into parts. Tests, docs, data and generated files do not count. Different developers build the independent parts at the same time, at most 3 at once, each part lands in the branch of this card, and the card lands as one commit. Do not cut a smaller card, and do not cut when the longest chain of parts is about the whole work.
Give the cut with factory_step_done {…, parts: [{key, title, text, files, after, lines, why}]}, %d to %d parts. Without parts the stored cut stays; parts: [] keeps the card whole. A bad cut is refused with all its faults and the step stays open.
- text: what the part builds and how to prove it. Its developer reads the card, this text and the full path of the plan if you name it, not this session.
- files: each file or folder the part changes, relative to the repo. A folder claims all below it. Two parts that can run at the same time must not claim one file.
- after: the keys of the parts that must land first. Few and short chains make the card fast.
- lines: your estimate of its code lines. Over %s, say why it cannot be cut in why.
- The first part is the foundation: it writes all shared entries at once (lists, manifests, command ids, shared types, stored fields) and gives each later part its own file, already registered, with a stub. A later part fills its file and does not edit the shared lists.
- Docs and the last wiring are no part: after the parts, one developer does them in the branch of this card, merges the base branch and runs all tests.
`, limit, minParts, maxParts, limit)
}

func cutReviewPrompt(c Card) string {
	var p strings.Builder
	fmt.Fprintf(&p, "## The cut of this card\n%s\n", figures(c.Split.Plan))
	numbers := map[string]string{}
	for i, part := range c.Split.Plan {
		numbers[part.Key] = fmt.Sprintf("%d.%d", c.Number, i+1)
	}
	for _, part := range c.Split.Plan {
		order := "goes first"
		if len(part.After) > 0 {
			after := make([]string, 0, len(part.After))
			for _, key := range part.After {
				after = append(after, numbers[key])
			}
			order = "after " + texts.And(after)
		}
		fmt.Fprintf(&p, "- %s %s · %s lines · %s · files: %s", numbers[part.Key], part.Title, thousands(part.Lines), order, strings.Join(part.Files, ", "))
		if part.Why != "" {
			fmt.Fprintf(&p, " · over the limit because: %s", part.Why)
		}
		p.WriteByte('\n')
	}
	p.WriteString("The parts start by themselves when the card reaches the code step. Argue the cut too: is the longest chain much shorter than the whole; can a part start earlier; which file or shared type do two parts need that no part names; does the first part write all shared entries; is each reason over the limit good. When the cut is wrong, send the card back.\n")
	return p.String()
}

func replanPrompt(c Card, parts []Card) string {
	var built, open []string
	for _, part := range parts {
		row := "- " + cardTitle(part)
		if part.State == stateDone {
			built = append(built, row)
			continue
		}
		open = append(open, row)
	}
	text := fmt.Sprintf("## The parts of this card\nThe card was cut into parts once. A second cut is refused: after your step one developer builds the rest in one go, in the branch %s. Plan only the rest.\n", c.Branch)
	if len(built) > 0 {
		text += "In the branch already:\n" + strings.Join(built, "\n") + "\n"
	}
	if len(open) > 0 {
		text += "Not built, or built only in a part's own branch:\n" + strings.Join(open, "\n") + "\n"
	}
	return text
}

func (a *app) partPrompt(ctx context.Context, ws string, b Board, c Card, step Step) (string, error) {
	parent, ok := a.parentOf(ws, c)
	if !ok {
		return "", errCardNotFound
	}
	if err := a.tl.load(ctx, ws, parent.ID); err != nil {
		return "", err
	}
	limit := thousands(maxPartLines)
	var p strings.Builder
	fmt.Fprintf(&p, "## The card this part belongs to\nThis is part %d of card #%s: %s\n", c.part(), cardNo(parent), parent.Title)
	if parent.Text != "" {
		p.WriteString(parent.Text + "\n")
	}
	if parent.AcceptWhen != "" {
		p.WriteString("The whole card is accepted when: " + parent.AcceptWhen + "\n")
	}
	if live, ok := a.store.board(ws, parent.Board); ok {
		if post, ok := lastPost(a.tl.list(ws, parent.ID, 0, a.tl.count(ws, parent.ID)), func(e Entry) bool { return planned(live, e.Step) }); ok {
			fmt.Fprintf(&p, "\n## The plan of the card\n%s\n", clip(post.Text, partNotes))
		}
	}
	fmt.Fprintf(&p, "\n## This part\nFiles it claims: %s\nPlanned: %s lines of code. The limit is %s; tests, docs, data and generated files do not count.\n", strings.Join(c.Part.Files, ", "), thousands(c.Part.Lines), limit)
	if live, ok := a.store.board(ws, parent.Board); ok {
		if labels := riskLabels(live.Risk); len(labels) > 0 {
			fmt.Fprintf(&p, "On this board only the user approves the merge of a card with one of these labels: %s. Add a label that is true of this part with conditions: the whole card gets it.\n", strings.Join(labels, ", "))
		}
	}
	var on, others []string
	for _, part := range a.store.partsOf(ws, parent.ID) {
		switch {
		case part.ID == c.ID:
		case slices.Contains(c.Part.After, part.ID):
			on = append(on, "- "+partLine(part))
		case !partClosed(part):
			others = append(others, fmt.Sprintf("- %s · files: %s", cardTitle(part), strings.Join(part.Part.Files, ", ")))
		}
	}
	if len(on) > 0 {
		fmt.Fprintf(&p, "It builds on these parts, already in %s:\n%s\n", parent.Branch, strings.Join(on, "\n"))
	}
	if len(others) > 0 {
		p.WriteString("Other parts, built by others:\n" + strings.Join(others, "\n") + "\n")
	}
	if code, ok := developerStep(b); ok && step.ID == code.ID {
		fmt.Fprintf(&p, `
- Build only this part. It lands in %[1]s, the branch of the card, not in the main branch: compare with %[1]s, and merge %[1]s (never the main branch) when you need newer code.
- Stay in the files it claims. A shared list, the docs and the last wiring belong to the first part and to the developer who puts the card together. When you must change another file, say so in your notes.
- Run the tests of the packages you change. The full run is at the landing and at the end of the card.
- Clubmate counts the code lines when you end the step. Over the limit, give over: "why it is larger" with factory_step_done; you do not send the number. It counts again before the landing.
- In your notes say what the developer who puts the parts together must know: names, open ends, files outside the claim.
`, parent.Branch)
		return p.String(), nil
	}
	fmt.Fprintf(&p, "\n- Review only this part: compare its branch %s with %s. A thing that another part or the last step builds is no fault of this one.\n- Check that it can be built on: the names and types the other parts need are there and do what the plan says.\n", c.Branch, parent.Branch)
	return p.String(), nil
}

func (a *app) assemblyPrompt(ctx context.Context, ws string, b Board, c Card) (string, error) {
	var p strings.Builder
	p.WriteString("## The parts of this card\n")
	for _, part := range a.store.partsOf(ws, c.ID) {
		p.WriteString("- " + partLine(part) + "\n")
		if part.State == stateDone {
			if err := a.tl.load(ctx, ws, part.ID); err != nil {
				return "", err
			}
			code, _ := developerStep(b)
			if post, ok := lastPost(a.tl.list(ws, part.ID, 0, a.tl.count(ws, part.ID)), func(e Entry) bool { return e.Step == code.ID }); ok {
				p.WriteString("  Its notes: " + clip(post.Text, partNotes/4) + "\n")
			}
		}
	}
	fmt.Fprintf(&p, `
The parts are in %s, each reviewed alone. You put the card together there, in one session:
- build what no part has built: the rows above with no commit, unless the user left the part out; the shared files, the last wiring and the docs;
- look at the seams: a stub nobody filled, one thing built twice, a name two parts use in different ways;
- merge %s into the branch and run all tests, for they never ran with all parts together;
- check the card against its "Accept when".
`, c.Branch, cmp.Or(b.Base, defaultBase))
	return p.String(), nil
}

func seamsPrompt(parts []Card) string {
	rows := make([]string, 0, len(parts))
	for _, part := range parts {
		rows = append(rows, "- "+partLine(part))
	}
	return "## The parts of this card\n" + strings.Join(rows, "\n") + "\nEach part with a commit was reviewed alone before it landed. Look first at the commits after them and at the seams between the parts: a stub nobody filled, one thing built twice, a name used in different ways.\n"
}

func partLine(part Card) string {
	row := cardTitle(part)
	switch {
	case part.State == stateDone && part.Landing != nil:
		row += " · commit " + short(part.Landing.Commit)
	case part.Part.Left != nil && part.Part.Left.By != "":
		return row + " · left out by the user, branch " + part.Branch
	default:
		return row + " · not in the branch; work may be in " + part.Branch
	}
	size := part.Part.Size
	if size == nil {
		return row
	}
	row += " · " + thousands(size.Lines) + " lines"
	if size.Over != "" {
		row += " · over the limit because: " + size.Over
	}
	return row
}

func planned(b Board, step string) bool {
	s, ok := stepOf(b, step)
	return ok && planningStep(b, s)
}

func lastPost(entries []Entry, from func(Entry) bool) (Entry, bool) {
	for _, e := range slices.Backward(entries) {
		if e.Kind == entryPost && from(e) {
			return e, true
		}
	}
	return Entry{}, false
}
