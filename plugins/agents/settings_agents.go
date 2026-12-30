package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/agents/internal/runtime"
)

const (
	agentPickID    = "agentPick"
	agentFixID     = "agentFix"
	agentsHead     = "New sessions start with"
	agentsHeadHint = "⌘N, + and your phone."
	nodeRowTitle   = "Node 22 or later"
	nodeRowHint    = "No agent can start without it."
)

type agentRow struct {
	ID     string
	Label  string
	Picked bool
	Line   runtime.AgentLine
}

func (a *app) agentRows() []agentRow {
	ids, pick := agent.IDs(), a.pick()
	out := make([]agentRow, 0, len(ids))
	for _, id := range ids {
		facts := a.factsNow(id)
		out = append(out, agentRow{ID: id, Label: agentLabel(id), Picked: id == pick, Line: facts.State().Line(id == pick, installSize(id), facts.Failure())})
	}
	return out
}

func agentsSection(st setupState, rows []agentRow, jobs []roleRow) sdui.Node {
	var out []sdui.Node
	if st.node != "" {
		out = append(out, nodeRow(st))
	}
	out = append(out, sdui.SettingRow(agentsHead, agentsHeadHint, sdui.Spacer()))
	for _, r := range rows {
		out = append(out, r.node(jobs))
	}
	for _, r := range jobs {
		if r.Role == roles.Main {
			out = append(out, sdui.SettingRow(mainModel, "", roleSheetButton(actMainModel, r.mainValue(), roleKind+string(r.Role))))
		}
	}
	return sdui.SettingsMain(out...)
}

func nodeRow(st setupState) sdui.Node {
	found := "Not found."
	if st.found.Node != "" {
		found = "Found " + shortVersion(st.found.Node) + "."
	}
	return sdui.SettingRowUnder(nodeRowTitle, setupButton(st.nodeFix, sdui.VariantSecondary), sdui.WithTone(sdui.Text(found), runtime.ToneWarning), sdui.MutedText(nodeRowHint))
}

func (r agentRow) node(jobs []roleRow) sdui.Node {
	var caption []sdui.Node
	if r.Line.Lead != "" {
		lead := sdui.MutedText(r.Line.Lead)
		if r.Line.Tone != "" {
			lead = sdui.WithTone(sdui.Text(r.Line.Lead), r.Line.Tone)
		}
		caption = append(caption, lead)
	}
	if r.Line.Text != "" {
		caption = append(caption, sdui.MutedText(r.Line.Text))
	}
	if slices.ContainsFunc(jobs, func(j roleRow) bool { return j.Role == roles.Dictation && j.Now.Agent == r.ID && j.Now.Unready != "" }) {
		caption = append(caption, sdui.MutedText("Dictation cleanup is unavailable. "+wordsInserted))
	}
	radio := sdui.WithAction(sdui.Radio(agentPickID+"/"+r.ID, r.ID, r.Label, r.Picked, caption...), agentPickID)
	if r.Line.Button == "" {
		return radio
	}
	id := strings.Join([]string{agentFixID, string(r.Line.Fix), r.ID}, "/")
	fix := sdui.WithAction(sdui.WithVariant(sdui.Button(id, r.Line.Button, ""), sdui.VariantSecondary), agentFixID)
	return sdui.HStack(radio, sdui.Spacer(), fix)
}

func (a *app) agentSettingsEvent(ctx context.Context, ev pluginsdk.UIEvent) error {
	switch ev.Action {
	case actSetupFix:
		return a.setupChecks.runShownFix(ctx, ev.WorkspaceID)
	}
	parts := strings.Split(ev.NodeID, "/")
	if len(parts) != 3 {
		return fmt.Errorf("unknown agent action %q", ev.NodeID)
	}
	return a.fixAgent(ctx, runtime.Fix(parts[1]), parts[2])
}

func (a *app) fixAgent(ctx context.Context, fix runtime.Fix, agentID string) error {
	if _, ok := agent.Get(agentID); !ok {
		return agent.Unknown(agentID)
	}
	switch fix {
	case runtime.FixInstall:
		return a.setupChecks.install(ctx, agentID)
	case runtime.FixSignIn:
		return a.signInAgent(agentID)
	case runtime.FixCancel:
		a.setupChecks.work.CancelSignIn(agentID)
		return nil
	}
	return fmt.Errorf("unknown agent action %q", fix)
}

func installSize(agentID string) string {
	if s, ok := agentByID(agentID).(agent.Sized); ok {
		return s.InstallSize()
	}
	return ""
}
