package main

import (
	"context"
	"encoding/json"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

// teamRoom is the team of a board with its councils: the routes team and council.
type teamRoom struct {
	roomPicks
	Workers    *[]Address       `json:"workers,omitempty"`
	MoreAgents bool             `json:"agents,omitempty"`
	MoreModels bool             `json:"models,omitempty"`
	Seats      *councilSettings `json:"seats,omitempty"`
	Others     bool             `json:"others,omitempty"`
}

func (r *teamRoom) open(_ context.Context, s *roomScene, p sdui.Params) error {
	if err := s.openBoard(p[paramBoard]); err != nil {
		return err
	}
	s.id, s.stamp = teamPage(p[paramBoard]), revisionOf(s.stamp, s.store.agents(s.ws))
	f := r.form(p)
	role, known := roleOf(s.b, f.Step)
	switch {
	case known:
	case f.Step != "" && f.Kind != formResult:
		return pluginsdk.ErrGone
	case slices.Contains([]string{formRole, formFill, formTexts, formExperts, formDecides}, f.Kind):
		return pluginsdk.ErrGone
	}
	switch f.Kind {
	case formFill, formNewAgent:
		if known {
			r.fillWorkers(&f, s.workers(s.ws, role))
		}
	case formTexts:
		f.Texts = s.newTextsForm(s.b, role).Texts
	case formExperts, formDecides:
		step, ok := stepOf(s.b, f.At)
		if !ok || step.Role != f.Step || councilBlocked(step, f.Kind) != "" {
			return pluginsdk.ErrGone
		}
		f.Council = newCouncilDraft(step)
		if r.Seats != nil {
			f.Council.Now, f.Council.Others = *r.Seats, r.Others
		}
	}
	s.show(f, r.roomPicks)
	return nil
}

func (r *teamRoom) fillWorkers(f *pageForm, now []Address) {
	f.Base, f.Draft = now, slices.Clone(now)
	if r.Workers != nil {
		f.Draft = *r.Workers
	}
	f.MoreAgents, f.MoreModels = r.MoreAgents, r.MoreModels
}

func (r *teamRoom) draw(_ context.Context, s roomScene, mac bool) sdui.Node {
	_, ref := pageOf(s.id)
	return s.teamView(s.ws, s.id, ref, mac)
}

func staffs(form string) bool { return form == formFill || form == formNewAgent }

func (r *teamRoom) place(s roomScene, p sdui.Params, _ bool) (place, room) {
	f, x := s.shown()
	next, route := &teamRoom{roomPicks: x}, screenTeam
	switch {
	case staffs(f.Kind):
		draft := append([]Address{}, f.Draft...)
		next.Workers, next.MoreAgents, next.MoreModels = &draft, f.MoreAgents, f.MoreModels
	case isCouncilForm(f.Kind):
		route = screenCouncil
		next.Seats, next.Others = &f.Council.Now, f.Council.Others
	}
	return s.address(route, p, f, staffs(f.Kind) && staffs(p[paramForm]) && f.Step == p["role"]), next
}

func (r *teamRoom) send(s roomScene, n sdui.Node, action string, value map[string]any) {
	if action != actionApply && action != actionMake {
		return
	}
	f := s.visit.Forms[s.id]
	value["workers"] = f.Draft
	// The yes to the access goes only with the button that asked for it.
	if label, _ := n.Props["label"].(string); label == wordGiveAccess {
		value["access"] = true
	}
	if isCouncilForm(f.Kind) {
		value["council"], value["others"] = f.Council.Now, f.Council.Others
	}
}

func (r *teamRoom) submit(s roomScene, ev pluginsdk.UIEvent) error {
	f, fields := s.visit.Forms[s.id], fieldsValue(ev.Value)
	switch ev.Action {
	case actionMake:
		if f.Kind != formNewAgent || !hasFields(fields, agentFields(s.id, fields)...) {
			return errNoPage
		}
		return r.takeWorkers(s, f, ev)
	case actionApply:
		switch {
		case isCouncilForm(f.Kind):
			return r.takeCouncil(s, f, ev)
		case f.Kind == formFill:
			return r.takeWorkers(s, f, ev)
		}
		return errNoPage
	case actionTextsApply:
		ids := []string{f.Texts.field(s.id, keyOfRole)}
		for _, step := range roleSteps(s.b, Role{ID: f.Step}) {
			if step.Instructions != "" {
				ids = append(ids, f.Texts.field(s.id, keyOfStep+step.ID))
			}
		}
		if f.Kind != formTexts || !hasFields(fields, ids...) {
			return errNoPage
		}
	}
	return nil
}

func (r *teamRoom) takeWorkers(s roomScene, f pageForm, ev pluginsdk.UIEvent) error {
	var val struct {
		Workers json.RawMessage
		Access  bool
	}
	if json.Unmarshal(ev.Value, &val) != nil || val.Workers == nil {
		return errNoPage
	}
	f.Draft, f.Access = nil, val.Access
	if json.Unmarshal(val.Workers, &f.Draft) != nil {
		return errNoPage
	}
	s.visit.Forms[s.id] = f
	return nil
}

func (r *teamRoom) takeCouncil(s roomScene, f pageForm, ev pluginsdk.UIEvent) error {
	var val struct {
		Council *councilSettings
		Others  bool
	}
	if json.Unmarshal(ev.Value, &val) != nil || val.Council == nil {
		return errNoPage
	}
	f.Council.Now, f.Council.Others = *val.Council, val.Others
	s.visit.Forms[s.id] = f
	return nil
}

func (r *teamRoom) act(ctx context.Context, s roomScene, ev pluginsdk.UIEvent, mac bool) (any, error) {
	_, ref := pageOf(s.id)
	return s.teamAct(ctx, ev, s.id, ref, mac)
}

// workflowRoom is the workflow of a board: its steps, merge and branches.
type workflowRoom struct {
	roomPicks
	Merge *mergeDraft `json:"merge,omitempty"`
	Ends  string      `json:"ends,omitempty"`
}

func (r *workflowRoom) open(_ context.Context, s *roomScene, p sdui.Params) error {
	if err := s.openBoard(p[paramBoard]); err != nil {
		return err
	}
	f, x := r.form(p), r.roomPicks
	s.id = howtoPage(p[paramBoard])
	if f.At != "" {
		s.id, x.Cursor = stepPage(p[paramBoard], f.At), rowStep+f.At
	}
	switch f.Kind {
	case formMerge, formRule:
		f.Merge = newMergeForm(s.b).Merge
		if r.Merge != nil {
			f.Merge.Now, f.Merge.Off, f.Merge.Rule = r.Merge.Now, r.Merge.Off, r.Merge.Rule
			f.Merge.Now.Ends = r.Ends
		}
	case formBranches:
		f = newBranchesForm(s.b)
	}
	s.show(f, x)
	return nil
}

func (r *workflowRoom) draw(_ context.Context, s roomScene, mac bool) sdui.Node {
	return drawHowto(s, mac)
}

func (r *workflowRoom) place(s roomScene, p sdui.Params, _ bool) (place, room) {
	f, x := s.shown()
	next := &workflowRoom{roomPicks: x}
	if merging(f) {
		next.Merge, next.Ends = &mergeDraft{Now: f.Merge.Now, Rule: f.Merge.Rule, Off: f.Merge.Off}, f.Merge.Now.Ends
	}
	return s.address(s.route, p, f, merging(f) && merging(pageForm{Kind: p[paramForm]})), next
}

func (r *workflowRoom) send(roomScene, sdui.Node, string, map[string]any) {}

func (r *workflowRoom) submit(roomScene, pluginsdk.UIEvent) error { return nil }

func (r *workflowRoom) act(ctx context.Context, s roomScene, ev pluginsdk.UIEvent, mac bool) (any, error) {
	return pressHowto(ctx, s, ev, mac)
}

// howtoRoom is the page that explains a new board. It has no board of its own.
type howtoRoom struct{ roomPicks }

func (r *howtoRoom) open(_ context.Context, s *roomScene, p sdui.Params) error {
	s.id = howtoPage(boardNew)
	s.stamp = revisionOf(s.route, s.id)
	s.show(r.form(p), r.roomPicks)
	return nil
}

func (r *howtoRoom) draw(_ context.Context, s roomScene, mac bool) sdui.Node {
	return drawHowto(s, mac)
}

func (r *howtoRoom) place(s roomScene, p sdui.Params, _ bool) (place, room) {
	f, x := s.shown()
	return s.address(s.route, p, f, false), &howtoRoom{x}
}

func (r *howtoRoom) send(roomScene, sdui.Node, string, map[string]any) {}

func (r *howtoRoom) submit(roomScene, pluginsdk.UIEvent) error { return nil }

func (r *howtoRoom) act(ctx context.Context, s roomScene, ev pluginsdk.UIEvent, mac bool) (any, error) {
	return pressHowto(ctx, s, ev, mac)
}

func drawHowto(s roomScene, mac bool) sdui.Node {
	_, ref := pageOf(s.id)
	return s.howtoView(s.ws, s.id, ref, mac)
}

func pressHowto(ctx context.Context, s roomScene, ev pluginsdk.UIEvent, mac bool) (any, error) {
	_, ref := pageOf(s.id)
	return s.howtoAct(ctx, ev, s.id, ref, mac)
}
