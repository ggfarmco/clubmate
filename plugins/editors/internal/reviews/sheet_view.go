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
	stepsNode     = "steps"
	plainComment  = "note"
	nothingToSend = "No open comments to send"
	sendToOpener  = "To the session that made these changes:"
	sendToOther   = "To"

	sheetGroupGap   = 16
	sheetCommentGap = 8
	sheetLineGap    = 2
	sheetPathChars  = 60
)

// sheet is one window's Send sheet: only level is the window's own, the rest is the review's.
type sheet struct {
	rec   Record
	offer offer
	level int
	open  []editorapi.ReviewComment
	seen  string
}

func (s sheet) view() sdui.Node {
	switch {
	case len(s.open) == 0:
		return sdui.Empty(nothingToSend)
	case s.rec.Card != nil:
		return s.forCard(*s.rec.Card)
	}
	return s.forSession()
}

func (s sheet) send(action string, value map[string]any) sdui.Action {
	value["seen"] = s.seen
	a := sdui.Event(action)
	a.Value = value
	return a
}

func (s sheet) title(text string) []sdui.Node {
	rows := []sdui.Node{sdui.HStack(sdui.WithTone(sdui.Icon("bubble.left"), "accent"), textStyled(text, "title"))}
	if s.offer.Doubt != "" {
		rows = append(rows, sdui.WithTone(sdui.Text(s.offer.Doubt), "danger"))
	}
	return rows
}

func (s sheet) forCard(card editorapi.ReviewCard) sdui.Node {
	list, picked := agentsapi.ReturnList{ID: stepsNode, Places: card.BackSteps, Earlier: card.Earlier, Level: s.level}.Node()
	children := append(s.title("Send the review to "+cardName(card)+"?"), sdui.FitScroll(commentRows(groupsOf(card, s.open))), sdui.Divider())
	post := withTap(sdui.Button("post", "Post to thread", ""), s.send(actionSendCard, map[string]any{"mode": modePost}))
	buttons := []sdui.Node{cancelButton(sdui.VariantGhost)}
	if picked.ID == "" {
		buttons = append(buttons, sdui.WithShortcut(sdui.WithVariant(post, sdui.VariantPrimary), "cmd+return"))
	} else {
		step := any(picked.ID)
		if list.ID != "" {
			step = sdui.X("field('" + list.ID + "')")
			delete(list.Props, "action")
			list.On = map[string]sdui.Action{sdui.OnChange: {Do: sdui.DoEvent, Action: actionCardStep, Value: map[string]any{"step": step}}}
		}
		label := fmt.Sprintf("Send back with %d %s", len(s.open), plural.Word(len(s.open), "comment", "comments"))
		back := withTap(sdui.Button("back", label, ""), s.send(actionSendCard, map[string]any{"mode": modeSendBack, "step": step}))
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
	return sdui.Form("review", append(children, sdui.MutedText(posting+" and notifies no agent."), sdui.HStack(buttons...))...)
}

func (s sheet) forSession() sdui.Node {
	label := sdui.MutedText(sendToOther)
	if s.rec.Opener != "" && s.offer.To.Default == s.rec.Opener {
		label = sdui.Text(sendToOpener)
	}
	send := sdui.Button("send", fmt.Sprintf("Send %d %s", len(s.open), plural.Word(len(s.open), "comment", "comments")), "bubble.left")
	form := sdui.Form("review", append(s.title("Send review to "+recipientAgent+"?"),
		sdui.HStack(label, sdui.Select("to", s.offer.To.Options, s.offer.To.Default)),
		sdui.FitScroll(commentRows([]commentGroup{{Comments: s.open}})),
		sdui.TextField("note", "", "Anything else for "+recipientAgent+"? (optional)"),
		sdui.MutedText("Resolved comments stay as notes and aren't sent. Files "+recipientAgent+" changes again turn ● here."),
		sdui.HStack(cancelButton(sdui.VariantSecondary), sdui.WithShortcut(sdui.WithVariant(sdui.WithForm(send), sdui.VariantPrimary), "cmd+return")),
	)...)
	form.On = map[string]sdui.Action{sdui.OnSubmit: s.send(actionSendReview, map[string]any{"to": sdui.X("field('to')"), "note": sdui.X("field('note')")})}
	return form
}

func withTap(button sdui.Node, a sdui.Action) sdui.Node {
	button.On = map[string]sdui.Action{sdui.OnTap: a}
	return button
}

func cancelButton(variant string) sdui.Node {
	return withTap(sdui.WithVariant(sdui.Button("cancel", "Cancel", ""), variant), sdui.Action{Do: sdui.DoDismiss})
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
