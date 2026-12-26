package reviews

import (
	"fmt"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/plural"
)

const (
	sendSheetID  = "review/sendSheet"
	sendToNode   = sendSheetID + "/to"
	sendNoteNode = sendSheetID + "/note"
	choiceBack   = "back"
	choicePost   = "post"
	choiceSend   = "send"
	plainComment = "note"

	noReview     = "No review open"
	sendToOpener = "To the session that made these changes:"
	sendToOther  = "To"

	sheetGroupGap   = 16
	sheetCommentGap = 8
	sheetLineGap    = 2
	sheetPathChars  = 60
)

func (sheet sendSheet) id() string {
	return fmt.Sprintf("%s/%s/%d/", sendSheetID, sheet.Review, sheet.Gen)
}

func (sheet sendSheet) button(name string) string {
	return sheet.id() + name + "/" + sheet.Drawn
}

func (sheet sendSheet) owns(node string) (sheetNode, bool) {
	rest, ok := strings.CutPrefix(node+"/", sheet.id())
	name, seen, _ := strings.Cut(strings.TrimSuffix(rest, "/"), "/")
	return sheetNode{name: name, seen: seen}, ok
}

func (sheet sendSheet) returns(card editorapi.ReviewCard) agentsapi.ReturnList {
	return agentsapi.ReturnList{ID: sheet.id() + "steps", Places: card.BackSteps, Earlier: card.Earlier, Level: sheet.Level, Picked: sheet.Picked, Action: actionCardStep}
}

type sheetNode struct {
	name string
	seen string
}

func sheetView(rec Record, sheet sendSheet, open []editorapi.ReviewComment) sdui.Node {
	if rec.Card != nil {
		return cardSheetView(*rec.Card, sheet, open)
	}
	return sessionSheetView(rec, sheet, open)
}

func cardSheetView(card editorapi.ReviewCard, sheet sendSheet, open []editorapi.ReviewComment) sdui.Node {
	id := sheet.id()
	list, picked := sheet.returns(card).Node()
	children := []sdui.Node{
		sdui.HStack(sdui.WithTone(sdui.Icon("bubble.left"), "accent"), textStyled("Send the review to "+cardName(card)+"?", "title")),
	}
	if sheet.Err != "" {
		children = append(children, sdui.WithTone(sdui.Text(sheet.Err), "danger"))
	}
	children = append(children, sdui.FitScroll(commentRows(groupsOf(card, open))), sdui.Divider())
	post := sdui.WithForm(sdui.WithAction(sdui.Button(sheet.button(choicePost), "Post to thread", ""), actionSendCard))
	buttons := []sdui.Node{
		sdui.WithVariant(sdui.WithAction(sdui.Button(id+"cancel", "Cancel", ""), actionCancel), sdui.VariantGhost),
	}
	if picked.ID == "" {
		post = sdui.WithShortcut(sdui.WithVariant(post, sdui.VariantPrimary), "cmd+return")
		buttons = append(buttons, post)
	} else {
		label := fmt.Sprintf("Send back with %d %s", len(open), plural.Word(len(open), "comment", "comments"))
		back := sdui.WithForm(sdui.WithAction(sdui.Button(sheet.button(choiceBack), label, ""), actionSendCard))
		children = append(children, textStyled(agentsapi.SendBackTo, "strong"), list)
		buttons = append(buttons,
			sdui.WithShortcut(sdui.WithVariant(post, sdui.VariantSecondary), "opt+return"),
			sdui.WithShortcut(sdui.WithVariant(back, sdui.VariantPrimary), "cmd+return"),
		)
	}
	posting := "Posting keeps " + cardName(card)
	if card.StepTitle != "" {
		posting += " at " + card.StepTitle
	}
	children = append(children, sdui.MutedText(posting+" and notifies no agent."), sdui.HStack(buttons...))
	form := sdui.Form(strings.TrimSuffix(id, "/"), children...)
	form.Props = map[string]any{"sheet": true}
	return form
}

func sessionSheetView(rec Record, sheet sendSheet, open []editorapi.ReviewComment) sdui.Node {
	id := sheet.id()
	to := sdui.HStack(sdui.MutedText(sendToOther), sdui.Select(sendToNode, sheet.To.Options, sheet.To.Default))
	if rec.Opener != "" && sheet.To.Default == rec.Opener {
		to = sdui.HStack(sdui.Text(sendToOpener), sdui.Select(sendToNode, sheet.To.Options, sheet.To.Default))
	}
	children := []sdui.Node{
		sdui.HStack(sdui.WithTone(sdui.Icon("bubble.left"), "accent"), textStyled("Send review to "+recipientAgent+"?", "title")),
	}
	if sheet.Err != "" {
		children = append(children, sdui.WithTone(sdui.Text(sheet.Err), "danger"))
	}
	children = append(children,
		to,
		sdui.FitScroll(commentRows([]commentGroup{{Comments: open}})),
		sdui.TextField(sendNoteNode, "", "Anything else for "+recipientAgent+"? (optional)"),
		sdui.MutedText("Resolved comments stay as notes and aren't sent. Files "+recipientAgent+" changes again turn ● here."),
		sdui.HStack(
			sdui.WithVariant(sdui.WithAction(sdui.Button(id+"cancel", "Cancel", ""), actionCancel), sdui.VariantSecondary),
			sdui.WithShortcut(sdui.WithVariant(sdui.WithForm(sdui.WithAction(sdui.Button(sheet.button(choiceSend), fmt.Sprintf("Send %d %s", len(open), plural.Word(len(open), "comment", "comments")), "bubble.left"), actionSendReview)), sdui.VariantPrimary), "cmd+return"),
		),
	)
	form := sdui.WithAction(sdui.Form(strings.TrimSuffix(id, "/"), children...), actionSendReview)
	form.Props["sheet"] = true
	return form
}

func commentRows(groups []commentGroup) sdui.Node {
	var out []sdui.Node
	for _, g := range groups {
		var rows []sdui.Node
		if g.View.Name != "" {
			rows = append(rows, sdui.StrongText(g.View.Name))
		}
		for _, c := range g.Comments {
			where := fmt.Sprintf("%s:%d", shortPath(c.File), c.LineStart)
			if c.Type != "" && c.Type != plainComment {
				where = c.Type + " · " + where
			}
			if oldVersion(g.View, c) {
				where += " · old version"
			}
			rows = append(rows, sdui.WithGap(sdui.VStack(sdui.MutedText(where), sdui.Text(c.Text)), sheetLineGap))
		}
		out = append(out, sdui.WithGap(sdui.VStack(rows...), sheetCommentGap))
	}
	return sdui.WithGap(sdui.VStack(out...), sheetGroupGap)
}

func shortPath(path string) string {
	parts := strings.Split(path, "/")
	if len([]rune(path)) <= sheetPathChars || len(parts) < 4 {
		return path
	}
	return strings.Join([]string{parts[0], parts[1], "…", parts[len(parts)-1]}, "/")
}

func textStyled(text, style string) sdui.Node {
	return sdui.Node{Type: "text", Props: map[string]any{"text": text, "style": style}}
}
