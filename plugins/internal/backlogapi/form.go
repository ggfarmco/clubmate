package backlogapi

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/sdui"
)

const (
	dismissAction = "dismiss"
	stepWord      = "First step"
	shortRow      = 24
)

var ErrBoardGone = errors.New("this board is gone: open Send to board… again")

type SendForm struct {
	ID      string
	Task    int
	Choices SendChoices
	Board   string
	Action  func(board string) string
	Pick    string
}

func (f SendForm) Node() sdui.Node {
	boards := f.Choices.Boards
	picked := boards[max(0, slices.IndexFunc(boards, func(b Board) bool { return b.ID == f.Board }))]
	title, button := fmt.Sprintf("Send #%d to %s?", f.Task, picked.Title), "Send"
	step := []sdui.Node{sdui.HStack(sdui.MutedText(stepWord), sdui.Text(picked.FirstStep))}
	var rows []sdui.Node
	if len(boards) > 1 {
		title, button, step = fmt.Sprintf("Send #%d to a board", f.Task), "Send to "+picked.Title, nil
		long := slices.ContainsFunc(boards, func(b Board) bool { return utf8.RuneCountInString(b.Title+b.FirstStep) > shortRow })
		for _, b := range boards {
			words := sdui.WithLines(sdui.MutedText(stepWord+" · "+b.FirstStep), 1)
			radio := func(under ...sdui.Node) sdui.Node {
				return sdui.WithAction(sdui.Radio(f.ID+"/board/"+b.ID, b.ID, b.Title, b.ID == picked.ID, under...), f.Pick)
			}
			if long {
				rows = append(rows, radio(words))
			} else {
				rows = append(rows, sdui.HStack(radio(), sdui.Spacer(), words))
			}
		}
	}
	text := sdui.MutedText(f.Choices.Text)
	if f.Choices.Cut {
		text = sdui.Text(f.Choices.Text)
	}
	rows = append(rows, sdui.HStack(sdui.MutedText("Includes"), sdui.Text(f.Choices.Includes)))
	rows = append(append(rows, step...), text, Footer(f.ID, button, sdui.VariantPrimary))
	return sdui.WithAction(sdui.Form(f.ID, append([]sdui.Node{FormTitle(BoardIcon, title)}, rows...)...), f.Action(picked.ID))
}

func FormTitle(icon, title string) sdui.Node {
	return sdui.HStack(sdui.Icon(icon), sdui.TitleText(title))
}

func Footer(id, button, variant string) sdui.Node {
	cancel := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"-cancel", "Cancel", ""), dismissAction), sdui.VariantSecondary)
	return sdui.HStack(
		sdui.WithOn(cancel, sdui.OnTap, sdui.Action{Do: sdui.DoDismiss}),
		sdui.WithVariant(sdui.Button(id+"-go", button, ""), variant),
	)
}

func BoardRef(id string) string {
	return strings.ReplaceAll(id, "_", "-")
}

func BoardByRef(boards []Board, ref string) (Board, bool) {
	i := slices.IndexFunc(boards, func(b Board) bool { return BoardRef(b.ID) == ref })
	if i < 0 {
		return Board{}, false
	}
	return boards[i], true
}
