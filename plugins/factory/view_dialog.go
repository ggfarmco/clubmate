package main

import (
	"context"
	"encoding/json"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func dialogButton(button sdui.Node, mac, open bool, form func() sdui.Node) sdui.Node {
	switch {
	case !mac:
		return button
	case !open:
		return sdui.WithPopover(sdui.WithOpen(button, false), sdui.Form(button.ID+"/shut"))
	}
	return sdui.WithPopover(sdui.WithOpen(button, true), form())
}

func (a *app) endDialog(ctx context.Context, ws, id, kind string, mac bool) error {
	if !a.dropForm(ws, id, kind) || !mac {
		return nil
	}
	return a.focusKeys(ctx, ws, id)
}

func shutsDialog(ev pluginsdk.UIEvent) bool {
	var asked struct {
		Open *bool `json:"open"`
	}
	return json.Unmarshal(ev.Value, &asked) == nil && asked.Open != nil && !*asked.Open
}
