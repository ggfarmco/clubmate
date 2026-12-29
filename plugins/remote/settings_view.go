package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/parallel"
)

const (
	routeSettings = "remote.settings"

	actAllow   = "allow"
	actRevoke  = "revoke"
	actPushOn  = "push"
	actTunnel  = "tunnel"
	actRotate  = "rotate"
	pairNative = "pairDevice"

	rulesWait = 3 * time.Second
	ruleReads = 4

	allowWords  = "remote tailscale companion phone iphone ipad"
	pairWords   = "remote pair device qr code scan"
	deviceWords = "revoke remove a device"
	relayWords  = "tailscale tunnel"
)

var errSettingsUser = errors.New("only the user changes these settings, on this Mac")

type settingsPage struct {
	status  status
	devices []deviceView
	rules   []workspaceRule
}

type workspaceRule struct {
	ID, Name string
	On       bool
	Err      string
}

type settingsChange struct {
	On        *bool  `json:"on"`
	Device    string `json:"device"`
	Workspace string `json:"workspace"`
}

func (g *access) addSettings(h *pluginsdk.Host) {
	h.Route(routeSettings, func(ctx context.Context, _ pluginsdk.ScreenRequest) (sdui.Screen, error) {
		a := g.app()
		if a == nil {
			return sdui.Screen{}, errAdmission
		}
		page := settingsPage{status: a.status(), devices: a.devices(), rules: a.pushRules(ctx)}
		return sdui.Screen{Tree: page.tree(), Meta: sdui.ScreenMeta{Title: "Phone and iPad"}}, nil
	})
	for _, action := range []string{actAllow, actRevoke, actPushOn, actTunnel, actRotate, "verify", "recover", "reset", "invite", "cancelInvite", "replace"} {
		h.On(routeSettings, action, g.settingsAction)
	}
}

// accessActions are the settings actions that run a command of the same meaning.
var accessActions = map[string]string{
	"verify": cmdid.RemoteVerify, "recover": cmdid.RemoteRecover, "reset": cmdid.RemoteReset,
	"invite": cmdid.RemoteInvite, "replace": cmdid.RemoteReplace, "cancelInvite": cmdid.RemoteCancelInvite,
}

func (g *access) settingsAction(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !ev.IsOwnerHere() {
		return sdui.Result{}, fmt.Errorf("%s: %w", ev.Action, errSettingsUser)
	}
	if id, ok := accessActions[ev.Action]; ok {
		out, err := g.run(ctx, id)
		return sdui.Result{Value: out}, err
	}
	a := g.app()
	if a == nil {
		return sdui.Result{}, errAdmission
	}
	var to settingsChange
	if ev.Action != actRotate {
		if err := json.Unmarshal(ev.Value, &to); err != nil {
			return sdui.Result{}, fmt.Errorf("%s: %w", ev.Action, err)
		}
	}
	if err := a.applySetting(ctx, ev.Action, to); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{}, a.host.Invalidate(ctx, "", routeSettings, nil)
}

func (a *app) applySetting(ctx context.Context, action string, to settingsChange) error {
	switch action {
	case actRevoke:
		return a.srv.revoke(ctx, to.Device)
	case actRotate:
		return a.rotate(ctx)
	}
	if to.On == nil {
		return fmt.Errorf("%s: name the new state in on", action)
	}
	switch action {
	case actAllow:
		return a.setEnabled(ctx, *to.On)
	case actTunnel:
		return a.tun.configure(ctx, *to.On)
	}
	_, err := a.pushRule(ctx, to.Workspace, pushRuleArgs{On: to.On})
	return err
}

func (a *app) pushRules(ctx context.Context) []workspaceRule {
	ctx, cancel := context.WithTimeout(ctx, rulesWait)
	defer cancel()
	list, err := a.srv.backend.Workspaces(ctx)
	if err != nil {
		logf("list workspaces for the settings: %v", err)
		return nil
	}
	slices.SortFunc(list, func(x, y pluginsdk.Workspace) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), strings.Compare(x.ID, y.ID))
	})
	out := make([]workspaceRule, len(list))
	parallel.ForEach(len(list), ruleReads, func(i int) {
		out[i] = workspaceRule{ID: list[i].ID, Name: list[i].Name}
		rule, err := a.readPushRule(ctx, list[i].ID)
		if err != nil {
			out[i].Err = err.Error()
		}
		out[i].On = rule.On
	})
	return out
}

func (p settingsPage) tree() sdui.Node {
	rows := []sdui.Node{p.allowed()}
	if len(p.devices) > 0 {
		rows = append(rows, p.paired())
	}
	if len(p.rules) > 0 {
		rows = append(rows, p.push())
	}
	if p.status.Enabled {
		rows = append(rows, p.relay())
	}
	return sdui.VStack(rows...)
}

func (p settingsPage) allowed() sdui.Node {
	line := dotted(p.status.Tailnet.Detail, severityTone(p.status.Tailnet.Severity))
	pair := sdui.Button("pair", "Pair Device…", "")
	pair.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoNative, Kind: pairNative}}
	return sdui.SettingsMain(
		sdui.WithKeywords(sdui.SettingRowUnder("Allow companion devices", settingsToggle(actAllow, actAllow, p.status.Enabled, settingsChange{}), line), allowWords),
		sdui.WithKeywords(sdui.SettingRow("Pair a device", "Shows a code to scan with Clubmate on your iPhone or iPad.", pair), pairWords),
	)
}

func (p settingsPage) paired() sdui.Node {
	rows := []sdui.Node{sdui.MutedText("Paired devices")}
	for _, d := range p.devices {
		revoke := sdui.WithVariant(sdui.Button(actRevoke+"/"+d.ID, "Revoke…", ""), sdui.VariantGhost)
		revoke.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: actRevoke, Title: "Revoke", Value: settingsChange{Device: d.ID}.wire(), Confirm: "Revoke this device's access to Clubmate?"}}
		icon := "iphone"
		if strings.Contains(strings.ToLower(d.Name+" "+d.Model), "ipad") {
			icon = "ipad"
		}
		since := ""
		if !d.PairedAt.IsZero() {
			since = "Paired " + d.PairedAt.Local().Format("Jan 2, 2006")
		}
		about := sdui.MutedText(joined(d.Model, since))
		row := sdui.HStack(sdui.VStack(sdui.HStack(sdui.Icon(icon), sdui.Text(cmp.Or(d.Name, d.Model, "Unnamed device"))), d.presence(), about), revoke)
		rows = append(rows, sdui.WithKeywords(sdui.WithID(row, "device/"+d.ID), deviceWords))
	}
	return sdui.SettingsMain(rows...)
}

func (d deviceView) presence() sdui.Node {
	switch {
	case d.Connected:
		return dotted("Connected", sdui.ToneSuccess)
	case d.LastSeen.IsZero():
		return dotted("Never connected", "")
	}
	line := dotted("Last seen "+d.LastSeen.Local().Format("Jan 2, 15:04"), "")
	line.Children[1].Bind = map[string]sdui.Expr{"text": sdui.Expr("'Last seen ' + ago('" + d.LastSeen.UTC().Format(time.RFC3339) + "') + ' ago'")}
	return line
}

func (p settingsPage) push() sdui.Node {
	rows := []sdui.Node{sdui.MutedText("Push to phone")}
	for i, r := range p.rules {
		var under []sdui.Node
		if i == 0 {
			under = append(under, sdui.MutedText("Questions, finished turns and stopped runs"))
		}
		control := settingsToggle(actPushOn+"/"+r.ID, actPushOn, r.On, settingsChange{Workspace: r.ID})
		if r.Err != "" {
			control = sdui.Spacer()
			under = append(under, sdui.WithTone(sdui.Text(r.Err), sdui.ToneDanger))
		}
		rows = append(rows, sdui.SettingRowUnder(r.Name, control, under...))
	}
	return sdui.SettingsMain(rows...)
}

func (p settingsPage) relay() sdui.Node {
	relay, tunnel := p.status.Relay, p.status.Tunnel
	summary := "Off"
	switch {
	case relay.State == relayStateError && relay.Detail != "":
		summary = relay.Detail
	case tunnel.On && tunnel.State == tunnelError && tunnel.Detail != "":
		summary = tunnel.Detail
	case tunnel.On:
		summary = "On, for when Tailscale can’t reach this Mac"
	}
	rows := []sdui.Node{sdui.WithKeywords(sdui.SettingRow("Connect through Clubmate relay", "Phones reach this Mac through Clubmate’s relay when Tailscale can’t. End‑to‑end encrypted.", settingsToggle(actTunnel, actTunnel, tunnel.On, settingsChange{})), relayWords)}
	if u, err := url.Parse(relay.URL); relay.Mode == relayManual && err == nil && u.Host != "" {
		rows = append(rows, sdui.SettingRow("Relay server", "", sdui.Text(u.Host)))
	}
	switch {
	case (relay.State == relayStateSigningUp || relay.State == relayStateError) && relay.Detail != "":
		tone := sdui.ToneWarning
		if relay.State == relayStateError {
			tone = sdui.ToneDanger
		}
		rows = append(rows, dotted(relay.Detail, tone))
	case tunnel.Detail != "":
		rows = append(rows, dotted(tunnel.Detail, tunnelTone(tunnel.State)))
	}
	rotate := sdui.Button(actRotate, "Make a new relay key", "")
	rotate.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: actRotate, Title: "Make New Key", Confirm: "Make a new relay key? Phones switch to it when they next connect."}}
	return sdui.SettingsGroup("relay", "Relay", summary, append(rows, sdui.SettingRow("Relay key", "", rotate))...)
}

func (c settingsChange) wire() map[string]any {
	out := map[string]any{}
	if c.On != nil {
		out["on"] = *c.On
	}
	if c.Device != "" {
		out["device"] = c.Device
	}
	if c.Workspace != "" {
		out["workspace"] = c.Workspace
	}
	return out
}

// settingsToggle names the state that it asks for, so a second press of an old page changes nothing.
func settingsToggle(id, action string, on bool, to settingsChange) sdui.Node {
	to.On = new(!on)
	n := sdui.Toggle(id, on)
	n.On = map[string]sdui.Action{sdui.OnChange: {Do: sdui.DoEvent, Action: action, Value: to.wire()}}
	return n
}

func dotted(text, tone string) sdui.Node {
	return sdui.WithGap(sdui.HStack(sdui.WithTone(sdui.Icon("circle.fill"), tone), sdui.MutedText(text)), 6)
}

func severityTone(severity string) string {
	return map[string]string{severityOK: sdui.ToneSuccess, severityWarn: sdui.ToneWarning, severityError: sdui.ToneDanger}[severity]
}

func tunnelTone(state string) string {
	return map[string]string{tunnelConnected: sdui.ToneSuccess, tunnelConnecting: sdui.ToneWarning, tunnelError: sdui.ToneDanger}[state]
}

func joined(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " · ")
}
