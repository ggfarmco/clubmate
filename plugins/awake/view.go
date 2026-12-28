package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	routeSettings = "awake.settings"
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

type pressed struct {
	Mode  string `json:"mode"`
	Hours any    `json:"hours"`
	On    *bool  `json:"on"`
}

func (a *awake) addRoutes(h *pluginsdk.Host) {
	h.Route(routeSettings, a.settingsScreen)
	for _, name := range []string{actionChoice, actionHours, actionBattery, actionDisplay, actionLid} {
		h.On(routeSettings, name, a.press)
	}
}

func (a *awake) settingsScreen(context.Context, pluginsdk.ScreenRequest) (sdui.Screen, error) {
	a.mu.Lock()
	v, last := a.k.view(), a.k.lastHours()
	a.mu.Unlock()
	return sdui.Screen{Tree: settingsPage(v, last), Meta: sdui.ScreenMeta{Title: "Keep Awake"}}, nil
}

func (a *awake) press(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	var in pressed
	if err := json.Unmarshal(ev.Value, &in); err != nil {
		return sdui.Result{}, fmt.Errorf("%s: %w", ev.Action, err)
	}
	switch ev.Action {
	case actionChoice, actionHours:
		hours, err := in.hours()
		if err != nil {
			return sdui.Result{}, err
		}
		_, err = a.choose(ctx, in.Mode, hours)
		return sdui.Result{}, err
	}
	if in.On == nil {
		return sdui.Result{}, fmt.Errorf("%s: want {on}", ev.Action)
	}
	a.setSettings(ctx, map[string]settingsArgs{actionBattery: {Battery: in.On}, actionDisplay: {Display: in.On}, actionLid: {Lid: in.On}}[ev.Action])
	return sdui.Result{}, nil
}

func (p pressed) hours() (int, error) {
	if p.Mode != modeHours {
		return 0, nil
	}
	n, err := strconv.Atoi(fmt.Sprint(p.Hours))
	if err != nil {
		return 0, fmt.Errorf("hours: %w", err)
	}
	return n, nil
}

func changes(n sdui.Node, action string, value map[string]any) sdui.Node {
	n.On = map[string]sdui.Action{sdui.OnChange: {Do: sdui.DoEvent, Action: action, Value: value}}
	return n
}

func valueOf(id string) map[string]sdui.Expr { return sdui.X("field('" + id + "')") }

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
	return sdui.SettingRow(label, hint, changes(sdui.Toggle(action, on), action, map[string]any{"on": valueOf(action)}))
}

func nowBlock(v stateView) sdui.Node {
	icon := "clubmate.gourd"
	if v.On {
		icon = "clubmate.gourd.fill"
	}
	text := append([]sdui.Node{sdui.StrongText(cmp.Or(v.Text, asleepTitle)), sdui.MutedText(v.Detail)}, holdRows(v)...)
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
		changes(sdui.Select(actionHours, options, strconv.Itoa(hours)), actionHours, map[string]any{"mode": modeHours, "hours": valueOf(actionHours)}),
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
	chosen := map[string]any{"mode": value}
	if value == modeHours {
		chosen["hours"] = valueOf(actionHours)
	}
	return changes(sdui.Radio("choice-"+value, value, label, on, children...), actionChoice, chosen)
}
