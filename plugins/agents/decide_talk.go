package main

import (
	"context"
	"encoding/json"
	"errors"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
)

func (a *app) talkCatalog(workspace, step string) agentpick.Catalog {
	value, _ := a.readFlow(asking.ReadKey{Workspace: workspace, Step: step, Part: flowTalkPart}, func(ctx context.Context) (any, bool, error) {
		cat, err := agentpick.Fetch(ctx, func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var args catalogArgs
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			out, err := a.modelsCommand(ctx, pluginsdk.CommandRun{WorkspaceID: workspace}, args)
			if err != nil {
				return nil, err
			}
			return json.Marshal(out)
		}, "", agentsapi.ModelsForJob)
		return cat, false, err
	})
	cat, _ := value.(agentpick.Catalog)
	return cat
}

func flowTalkForm(lead, number string, d agentsapi.Decision, cat agentpick.Catalog, pass asking.Pass, phone bool) agentpick.TalkForm {
	var pick agentpick.Pick
	_ = json.Unmarshal([]byte(pass.Pick), &pick)
	return agentpick.TalkForm{
		Owner: lead + "/form/talk", Field: lead + flowTextNode, Number: number,
		Timer: d.Timed || d.Paused, Catalog: cat, Pick: pick, Narrow: phone,
	}
}

func (a *app) pickTalkAgent(ev flowEvent) error {
	pick, err := agentpick.Picked(ev.NodeID, ev.Value)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(pick)
	if err == nil {
		a.flows.PickAgent(ev.id, ev.step.Key, string(raw))
	}
	return err
}

func (a *app) flowDiscuss(ctx context.Context, ev flowEvent) (any, error) {
	d, _, _ := a.readDecision(ev.id.Workspace, ev.step)
	form := flowTalkForm(ev.lead(), cardNumber(*ev.step.Entry), d, a.talkCatalog(ev.id.Workspace, ev.step.Key), a.flows.Pass(ev.id), ev.id.Client == flowPhone)
	args, err := ev.discussArgs(form)
	if err != nil {
		return nil, err
	}
	return flowClaimed(ctx, &a.flows, ev, func(ctx context.Context) (flowOutcome, any, error) {
		var started struct {
			Session string `json:"session"`
		}
		err := a.host.RunCommand(ctx, cmdid.FactoryDiscuss, ev.id.Workspace, args, &started)
		if err != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return flowOutcome{}, nil, err
		}
		a.flows.ShowForm(ev.id, ev.step.Key, "", asking.Draft{})
		a.flows.StaleRead(asking.ReadKey{Workspace: ev.id.Workspace, Step: ev.step.Key})
		if started.Session == "" {
			return flowOutcome{Stay: true}, nil, nil
		}
		reply, err := a.openFlowTalk(ctx, ev, started.Session)
		return flowOutcome{Stay: true}, reply, err
	})
}

func (a *app) openFlowTalk(ctx context.Context, ev flowEvent, session string) (any, error) {
	if session == "" {
		return nil, errFlowNoTalk
	}
	if ev.id.Client == flowPhone {
		return agentcall.Open(session, 0), nil
	}
	return nil, a.reveal(ctx, ev.id.Workspace, session, a.openSession)
}

func (v *flowView) discussion(d agentsapi.Decision, e needEntry) []sdui.Node {
	talk := d.Discuss
	if talk == nil || !talk.Open {
		return nil
	}
	v.head.Icon = agentsapi.TalkIcon
	if v.pass.Form == flowFormBack {
		return nil
	}
	age := agentsapi.AgeText(talk.At, v.now)
	if talk.Note == "" {
		age = talk.Line + sdui.RowSeparator + age
	}
	rows := []sdui.Node{sdui.Divider(), sdui.HStack(sdui.Icon(agentsapi.TalkIcon), sdui.StrongText(discussTitle), sdui.MutedText("· "+age))}
	if talk.Note != "" {
		rows = append(rows, agentsapi.NoteBlock(cardNumber(e), talk.Note)...)
	}
	return rows
}

func (v *flowView) discuss(d agentsapi.Decision, e needEntry) {
	v.typing = true
	form := flowTalkForm(v.lead, cardNumber(e), d, v.Agents, v.pass, v.id.Client == flowPhone)
	v.actions = []sdui.Node{flowForm(append(form.Rows(), flowSends(v.formButton(flowFormTalk, agentsapi.LabelDiscuss, flowSendKey, sdui.VariantPrimary), v.cancel()))...)}
}
