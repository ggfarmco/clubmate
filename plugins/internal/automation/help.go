package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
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

func HelpSelection[P Entry[P]](ctx context.Context, h *pluginsdk.Host, workspace string, items []P) (P, string, error) {
	var stored string
	if _, err := h.StorageGet(ctx, SelectedKey(workspace), &stored); err != nil {
		var none P
		return none, "", err
	}
	if stored == HelpID || len(items) == 0 {
		var none P
		return none, HelpID, nil
	}
	return Selection(ctx, h, workspace, items)
}

func HelpParam[P Entry[P]](items []P, id string) P {
	var none P
	if id == HelpID || len(items) == 0 {
		return none
	}
	resolved := resolve(items, id)
	i := slices.IndexFunc(items, func(p P) bool { return p.Action().ID == resolved })
	return items[i]
}

func AskFromRow(ctx context.Context, ev pluginsdk.UIEvent, ask func(ctx context.Context, workspace, what string, byUser bool) error) error {
	if ev.Action != ActAsk {
		return nil
	}
	var what string
	if err := json.Unmarshal(ev.Value, &what); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	return ask(ctx, ev.WorkspaceID, what, ev.ByUser(pluginsdk.ViaRemote))
}
