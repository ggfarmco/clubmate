package main

import (
	"cmp"
	"context"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	actionChoice  = "choice"
	actionHours   = "hours"
	actionBattery = "battery"
	actionDisplay = "display"
	actionLid     = "lid"
	choiceOff     = "off"

	agentsCaption = "An agent running or waiting for you keeps the Mac awake."
	batteryHint   = "Off: agents keep it awake only on power."
	displayHint   = "Off: the screen can sleep while the Mac stays awake."
	lidOffHint    = "Off: closing the lid sleeps the Mac, unless it is on power with an external display, keyboard and mouse."
	lidOnHint     = "On battery too until 10 % is left. It gets hot in a closed bag."
	toggleKey     = "⌥⌘A"
	asleepTitle   = "Not kept awake"
	nowGap        = 6
)

func (a *awake) render(ctx context.Context, v stateView) error {
	a.mu.Lock()
	last := a.k.lastHours()
	a.mu.Unlock()
	_, err := a.h.Render(ctx, "", settingsSlot, settingsPage(v, last))
	return err
}

func settingsPage(v stateView, last int) sdui.Node {
	rows := []sdui.Node{
		nowBlock(v),
		sdui.SettingsMain(choices(v, last)...),
		switchRow("Keep the screen on", displayHint, actionDisplay, v.Display),
	}
	if v.Laptop {
		hint := lidOffHint
		if v.Lid {
			hint = lidOnHint
		}
		rows = append(rows, switchRow("Keep awake with the lid closed", hint, actionLid, v.Lid))
	}
	return sdui.VStack(rows...)
}

func switchRow(label, hint, action string, on bool) sdui.Node {
	return sdui.SettingRow(label, hint, sdui.WithAction(sdui.Toggle(action, on), action))
}

func nowBlock(v stateView) sdui.Node {
	icon := "clubmate.gourd"
	if v.On {
		icon = "clubmate.gourd.fill"
	}
	text := append([]sdui.Node{strong(cmp.Or(v.Text, asleepTitle)), sdui.MutedText(v.Detail)}, holdRows(v)...)
	return sdui.WithGap(sdui.HStack(sdui.Icon(icon), sdui.VStack(text...)), nowGap)
}

func line(children ...sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.HStack(children...), 6)
}

func holdRows(v stateView) []sdui.Node {
	rows := make([]sdui.Node, 0, len(v.Holds))
	for _, h := range v.Holds {
		rows = append(rows, line(sdui.MutedText(h.Title), sdui.Spacer(), sdui.Text(h.Trailing)))
	}
	return rows
}

func choices(v stateView, last int) []sdui.Node {
	hours := last
	if v.Mode == modeHours && validHours(v.Hours) {
		hours = v.Hours
	}
	options := make([]sdui.Option, 0, len(v.Labels.Hours.Options))
	for _, o := range v.Labels.Hours.Options {
		options = append(options, sdui.Option{Value: strconv.Itoa(o.Hours), Label: strings.ToLower(o.Title)})
	}
	hoursRow := []sdui.Node{
		radio(modeHours, "For", v.Mode == modeHours),
		sdui.WithAction(sdui.Select(actionHours, options, strconv.Itoa(hours)), actionHours),
	}
	if v.Ends != "" {
		hoursRow = append(hoursRow, sdui.MutedText(v.Ends))
	}
	var agents []sdui.Node
	agents = append(agents, sdui.MutedText(agentsCaption))
	if v.Laptop {
		agents = append(agents, switchRow("On battery too", batteryHint, actionBattery, v.Battery))
	}
	return []sdui.Node{
		radio(choiceOff, "Off", v.Mode == modeOff),
		line(hoursRow...),
		radio(modeAgents, "While agents work", v.Mode == modeAgents, agents...),
		sdui.HStack(radio(modeOn, "Until turned off", v.Mode == modeOn), sdui.Spacer(), sdui.MutedText(toggleKey)),
	}
}

func radio(value, label string, on bool, children ...sdui.Node) sdui.Node {
	return sdui.WithAction(sdui.Radio("choice-"+value, value, label, on, children...), actionChoice)
}

func strong(text string) sdui.Node {
	return sdui.Node{Type: "text", Props: map[string]any{"text": text, "style": "strong"}}
}
