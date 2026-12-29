package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"time"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/resources"
	"clubmate/plugins/internal/agentsapi"
)

const (
	slotActPrefix   = "slots-"
	actSlotsOn      = "slots-enabled"
	actSlotsWait    = "slots-maxwait"
	actSlotEdit     = "slots-edit"
	actSlotAdd      = "slots-add"
	actSlotID       = "slots-id"
	actSlotLabel    = "slots-label"
	actSlotCount    = "slots-count"
	actSlotMax      = "slots-max"
	actSlotCPU      = "slots-cpu"
	actSlotMem      = "slots-mem"
	actSlotSettle   = "slots-settle"
	actSlotPatterns = "slots-patterns"
	actSlotSave     = "slots-save"
	actSlotCancel   = "slots-cancel"
	actSlotRemove   = "slots-remove"
	actSlotReset    = "slots-reset"
	actSlotRelease  = "slots-release"
	slotSheetID     = "slots-sheet"
	slotRowID       = "slots-kind/"

	slotsTitle          = "Limit heavy commands"
	slotsHint           = "Agents wait for a free slot. Your own terminals are not limited."
	slotsWaitTitle      = "Max wait"
	slotsUnlimitedAgent = "%s sessions are not limited"
	slotsWaitHint       = "If no slot opens in time, the command is not run."
	slotsAddLabel       = "Add kind…"
	slotPattNote        = "One regular expression per line, matched against the whole Bash command."
	slotNow             = "Now"
	slotHolding         = "Holding"
	slotWaiting         = "Waiting"
	slotSheetNote       = "A Bash command that matches a pattern waits for a free slot."
	slotRemoveAsk       = "Remove this kind? Its commands run without a slot."
	slotNoHolders       = "Nothing in use"
	slotNowFormat       = "%d of %d in use · CPU %.0f %%"
	slotPattHint        = "one regular expression per line"
	slotIDHint          = "id, e.g. build"
	slotRowGap          = 8
	slotLabelHint       = "name, e.g. Builds"
)

var (
	slotWaitChoices   = []int{2, 5, 8, 10, 15, 20, 30, 60}
	slotMaxChoices    = []int{1, 2, 3, 4, 5, 6, 8, 10, 12, 16}
	slotCPUChoices    = []int{0, 50, 60, 70, 80, 90, 100}
	slotMemChoices    = []int{0, 1, 2, 4, 6, 8, 12, 16}
	slotSettleChoices = []int{0, 10, 20, 30, 60}
)

type slotDraft struct {
	orig     string
	kind     resources.Kind
	patterns string
	err      string
}

func (a *app) slotSettingsRows(v resources.View) []sdui.Node {
	rows := []sdui.Node{
		sdui.SettingRow(slotsTitle, slotsHint, sdui.WithAction(sdui.Toggle(actSlotsOn, v.Enabled), actSlotsOn)),
	}
	if !v.Enabled {
		return rows
	}
	for _, label := range liveAgentsWithout(a.allSessions(), func(c agentsapi.Can) bool { return c.Slots }) {
		rows = append(rows, sdui.MutedText(fmt.Sprintf(slotsUnlimitedAgent, label)))
	}
	wait := int(time.Duration(v.MaxWait) / time.Minute)
	rows = append(rows, sdui.SettingRow(slotsWaitTitle, slotsWaitHint, sdui.WithAction(sdui.Select(actSlotsWait, minuteOptions(slotWaitChoices, wait), strconv.Itoa(wait)), actSlotsWait)))
	for _, k := range v.Kinds {
		edit := sdui.WithAction(sdui.Button(actSlotEdit+"/"+k.ID, "Edit…", ""), actSlotEdit)
		rows = append(rows, sdui.WithID(sdui.SettingRow(k.Label, k.Line, edit), slotRowID+k.ID))
	}
	return append(rows, sdui.WithAction(sdui.Button(actSlotAdd, slotsAddLabel, ""), actSlotAdd))
}

func minuteOptions(values []int, cur int) []sdui.Option {
	if !slices.Contains(values, cur) {
		values = append(slices.Clone(values), cur)
		slices.Sort(values)
	}
	out := make([]sdui.Option, 0, len(values))
	for _, m := range values {
		out = append(out, sdui.Option{Value: strconv.Itoa(m), Label: fmt.Sprintf("%d min", m)})
	}
	return out
}

func numberOptions(values []int, cur int, unit, off string) []sdui.Option {
	if !slices.Contains(values, cur) {
		values = append(slices.Clone(values), cur)
		slices.Sort(values)
	}
	out := make([]sdui.Option, 0, len(values))
	for _, n := range values {
		label := strconv.Itoa(n) + unit
		if n == 0 && off != "" {
			label = off
		}
		out = append(out, sdui.Option{Value: strconv.Itoa(n), Label: label})
	}
	return out
}

func limitSheet(v resources.View, d slotDraft) sdui.Node {
	k := d.kind
	field := func(id, value, hint, act string) sdui.Node {
		return sdui.WithAction(sdui.WithLive(sdui.TextField(slotSheetID+"/"+id, value, hint)), act)
	}
	mono := func(n sdui.Node) sdui.Node { return sdui.WithMono(n) }
	pick := func(id string, options []sdui.Option, value int, act string) sdui.Node {
		return sdui.WithAction(sdui.Select(slotSheetID+"/"+id, options, strconv.Itoa(value)), act)
	}
	count := sdui.WithAction(sdui.Select(slotSheetID+"/count", []sdui.Option{{Value: resources.CountProcesses, Label: "commands that hold it"}, {Value: resources.CountSimulators, Label: "booted cm-* simulators"}}, k.Count), actSlotCount)
	note := sdui.MutedText(slotSheetNote)
	if d.err != "" {
		note = sdui.WithTone(sdui.Text(d.err), "danger")
	}
	rows := []sdui.Node{
		sdui.HStack(sdui.MutedText("Id"), mono(field("id", k.ID, slotIDHint, actSlotID))),
		sdui.HStack(sdui.MutedText("Name"), field("label", k.Label, slotLabelHint, actSlotLabel)),
		sdui.HStack(sdui.MutedText("In use counts"), count),
		sdui.HStack(sdui.MutedText("Slots"), pick("max", numberOptions(slotMaxChoices, k.Max, "", ""), k.Max, actSlotMax)),
		sdui.HStack(sdui.MutedText("CPU limit"), pick("cpu", numberOptions(slotCPUChoices, int(k.CPU), " %", "no check"), int(k.CPU), actSlotCPU)),
		sdui.HStack(sdui.MutedText("Free memory"), pick("mem", numberOptions(slotMemChoices, int(k.MemFreeGB), " GB", "no check"), int(k.MemFreeGB), actSlotMem)),
		sdui.HStack(sdui.MutedText("Settle pause"), pick("settle", numberOptions(slotSettleChoices, int(time.Duration(k.Settle)/time.Second), " s", ""), int(time.Duration(k.Settle)/time.Second), actSlotSettle)),
		sdui.HStack(sdui.MutedText("Patterns"), mono(sdui.WithLines(field("patterns", d.patterns, slotPattHint, actSlotPatterns), 5))),
		sdui.HStack(sdui.MutedText(""), sdui.MutedText(slotPattNote)),
	}
	body := []sdui.Node{sdui.VStack(rows...)}
	if i := slices.IndexFunc(v.Kinds, func(kv resources.KindView) bool { return kv.ID == d.orig }); i >= 0 {
		body = append(body, sdui.Divider(), slotNowBlock(v.Kinds[i], v.CPU, time.Now()))
	}
	buttons := []sdui.Node{}
	if d.orig != "" {
		buttons = append(buttons, sdui.WithVariant(sdui.WithConfirm(sdui.WithAction(sdui.Button(slotSheetID+"/remove", "Remove…", ""), actSlotRemove), slotRemoveAsk), sdui.VariantDanger))
	}
	if slices.ContainsFunc(resources.DefaultKinds(runtime.NumCPU()), func(dk resources.Kind) bool { return dk.ID == k.ID }) {
		buttons = append(buttons, sdui.WithVariant(sdui.WithAction(sdui.Button(slotSheetID+"/reset", "Reset to defaults", ""), actSlotReset), sdui.VariantSecondary))
	}
	buttons = append(buttons,
		sdui.WithVariant(sdui.WithAction(sdui.Button(slotSheetID+"/cancel", "Cancel", ""), actSlotCancel), sdui.VariantSecondary),
		sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(slotSheetID+"/save", "Save", ""), actSlotSave), sdui.VariantPrimary), "cmd+return"),
	)
	return sdui.Sheet(slotSheetID, sdui.SheetProps{Cancel: actSlotCancel},
		append([]sdui.Node{note}, append(body, sdui.Divider(), sdui.WithGap(sdui.HStack(buttons...), slotRowGap))...)...,
	)
}

func slotNowBlock(k resources.KindView, cpu float64, now time.Time) sdui.Node {
	rows := []sdui.Node{sdui.WithGap(sdui.HStack(sdui.StrongText(slotNow), sdui.MutedText(fmt.Sprintf(slotNowFormat, k.InUse, k.Max, cpu))), slotRowGap)}
	if len(k.Holders) == 0 && len(k.Waiters) == 0 {
		return sdui.VStack(append(rows, sdui.MutedText(slotNoHolders))...)
	}
	if len(k.Holders) > 0 {
		rows = append(rows, sdui.MutedText(slotHolding))
	}
	for _, h := range k.Holders {
		release := sdui.WithVariant(sdui.WithAction(sdui.Button(actSlotRelease+"/"+h.ID, "Release", ""), actSlotRelease), sdui.VariantSecondary)
		rows = append(rows, slotPerson(nil, h.Title, h.Command, elapsed(now.Sub(h.Since)), release))
	}
	if len(k.Waiters) > 0 {
		rows = append(rows, sdui.MutedText(slotWaiting))
	}
	for _, w := range k.Waiters {
		place := sdui.MutedText(strconv.Itoa(w.Place))
		rows = append(rows, slotPerson(&place, w.Title, w.Command, elapsed(now.Sub(w.Since))))
	}
	return sdui.VStack(rows...)
}

func slotPerson(place *sdui.Node, title, command, since string, end ...sdui.Node) sdui.Node {
	var row []sdui.Node
	if place != nil {
		row = append(row, *place)
	}
	row = append(row, sdui.WithLines(sdui.Text(title), 1), sdui.WithTruncate(sdui.WithLines(sdui.MonoText(command), 1), sdui.TruncateMiddle), sdui.Spacer(), sdui.MutedText(since))
	return sdui.WithGap(sdui.HStack(append(row, end...)...), slotRowGap)
}

func isSlotAction(action string) bool {
	return strings.HasPrefix(action, slotActPrefix)
}

func (a *app) slotSettingsEvent(ctx context.Context, ev pluginsdk.UIEvent) error {

	str := func() (string, error) {
		var s string
		if err := json.Unmarshal(ev.Value, &s); err != nil {
			return "", fmt.Errorf("%s value: %w", ev.Action, err)
		}
		return s, nil
	}
	num := func() (int, error) {
		s, err := str()
		if err != nil {
			return 0, err
		}
		return strconv.Atoi(s)
	}
	switch ev.Action {
	case actSlotsOn:
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return fmt.Errorf("%s value: %w", ev.Action, err)
		}
		cfg := a.resources.Config()
		cfg.Enabled = on
		return a.setSlotConfig(ctx, cfg)
	case actSlotsWait:
		m, err := num()
		if err != nil {
			return err
		}
		cfg := a.resources.Config()
		cfg.MaxWait = resources.Seconds(time.Duration(m) * time.Minute)
		return a.setSlotConfig(ctx, cfg)
	case actSlotRelease:
		return a.resources.Release(ctx, strings.TrimPrefix(ev.NodeID, actSlotRelease+"/"))
	default:
		return pluginsdk.ErrGone
	}
}

func (p agentPages) limitScreen(r pluginsdk.ScreenRequest, key string) (sdui.Screen, error) {
	cfg := p.a.resources.Config()
	if !cfg.Enabled {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	d := slotDraft{kind: resources.Kind{Max: 1, CPU: resources.DefaultCPU, Settle: resources.Seconds(resources.DefaultSettle), Count: resources.CountProcesses}}
	if key != "+" {
		k, ok := cfg.Kind(key)
		if !ok {
			return sdui.Screen{}, pluginsdk.ErrGone
		}
		if r.Params["reset"] == "yes" {
			reset, err := resources.Reset(resources.Config{Kinds: []resources.Kind{k}}, key)
			if err != nil {
				return sdui.Screen{}, err
			}
			k = reset.Kinds[0]
		}
		d = slotDraft{orig: key, kind: k, patterns: strings.Join(k.Patterns, "\n")}
	}
	seen, _ := pluginsdk.Seen(cfg)
	sheet := limitSheet(p.a.resources.Snapshot(), d)
	tree := sdui.Form(slotSheetID, sheet.Children...)
	tree.On = map[string]sdui.Action{sdui.OnSubmit: pageEventAction(actSlotSave, map[string]any{"seen": seen})}
	pageNodes(&tree, func(n *sdui.Node, name string) {
		var action sdui.Action
		switch name {
		case actSlotRemove:
			action = pageEventAction(name, map[string]any{"seen": seen})
			action.Confirm = slotRemoveAsk
		case actSlotReset:
			action = sdui.Action{Do: sdui.DoReplace, Route: routeSettings, Params: map[string]any{"kind": key, "reset": "yes"}}
		case actSlotCancel:
			action = sdui.Action{Do: sdui.DoDismiss}
		case actSlotRelease:
			action = pageEventAction(name, nil)
		case actSlotSave:
			n.ID = "submit"
			delete(n.Props, "action")
			return
		default:
			if strings.HasPrefix(n.ID, slotSheetID+"/") {
				n.ID = strings.TrimPrefix(n.ID, slotSheetID+"/")
				delete(n.Props, "action")
			}
			return
		}
		if action.Do != sdui.DoEvent {
			delete(n.Props, "action")
		}
		n.On = map[string]sdui.Action{sdui.OnTap: action}
	})
	return sdui.Screen{Tree: tree}, nil
}

func (p agentPages) saveLimit(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	var res sdui.Result
	var v map[string]string
	if err := json.Unmarshal(e.Value, &v); err != nil {
		return res, err
	}
	cfg := p.a.resources.Config()
	seen, _ := pluginsdk.Seen(cfg)
	key := e.Params["kind"]
	i := slices.IndexFunc(cfg.Kinds, func(k resources.Kind) bool { return k.ID == key })
	if !cfg.Enabled || key == "" || key != "+" && i < 0 {
		return res, pluginsdk.ErrGone
	}
	if seen != cmp.Or(e.Seen, v["seen"]) {
		return res, fmt.Errorf("Limits changed. Open the form again.")
	}
	if e.Action == actSlotRemove {
		if i < 0 {
			return res, pluginsdk.ErrGone
		}
		cfg.Kinds = slices.Delete(cfg.Kinds, i, i+1)
	} else {
		k := resources.Kind{ID: v["id"], Label: v["label"], Count: v["count"], Patterns: strings.Split(v["patterns"], "\n")}
		if k.ID != key && utf8.RuneCountInString(k.ID) > slotWordRunes {
			return res, fmt.Errorf("%s", errSlotIDLong)
		}
		nums := map[string]int{}
		for _, name := range []string{"max", "cpu", "mem", "settle"} {
			value, err := strconv.Atoi(v[name])
			if err != nil {
				return res, err
			}
			nums[name] = value
		}
		k.Max, k.CPU, k.MemFreeGB, k.Settle = nums["max"], float64(nums["cpu"]), float64(nums["mem"]), resources.Seconds(time.Duration(nums["settle"])*time.Second)
		if i < 0 {
			cfg.Kinds = append(cfg.Kinds, k)
		} else {
			cfg.Kinds[i] = k
		}
	}
	if err := p.a.setSlotConfig(ctx, cfg); err != nil {
		return res, err
	}
	res.Nav = &sdui.Nav{Pop: true}
	return res, nil
}
