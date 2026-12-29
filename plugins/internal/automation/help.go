package automation

import (
	"context"
	"strconv"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	HelpID   = "help"
	HelpIcon = "info.circle"
	ActAsk   = "ask"
	AskID    = HelpID + "/" + ActAsk
)

func HelpItem(label string) sdui.TreeItem {
	return sdui.TreeItem{ID: HelpID, Label: label, Icon: HelpIcon, Muted: true}
}

func HelpHeader(title, meta, ask string) sdui.Node {
	button := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(AskID, ask, "sparkles"), ActAsk), sdui.VariantPrimary), "cmd+n")
	return sdui.Header(title, sdui.HeaderProps{Icon: HelpIcon, Meta: meta}, button)
}

func Yours(n int, noun string) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func Facts(facts [][2]string) sdui.Node {
	rows := make([]sdui.Node, 0, len(facts))
	for _, f := range facts {
		rows = append(rows, Property(f[0], f[1], ""))
	}
	return Properties(rows...)
}

type AskFunc = func(ctx context.Context, workspace, what string, byUser bool) error

func AskFromRow(ctx context.Context, ev pluginsdk.UIEvent, ask AskFunc) error {
	if ev.Action != ActAsk {
		return nil
	}
	what, err := EventText(ev)
	if err != nil {
		return err
	}
	return ask(ctx, ev.WorkspaceID, what, pluginsdk.IsPerson(ctx))
}
