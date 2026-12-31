package main

import (
	"cmp"
	"context"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

// agentRoom is the profile of an agent, from a board or on its own.
type agentRoom struct{ roomPicks }

func (r *agentRoom) open(_ context.Context, s *roomScene, p sdui.Params) error {
	if p[paramBoard] != "" {
		if err := s.openBoard(p[paramBoard]); err != nil {
			return err
		}
	}
	ag, ok := s.store.agent(s.ws, p[paramAgent])
	if !ok {
		return pluginsdk.ErrGone
	}
	s.id, s.title, s.stamp = agentPage(p[paramAgent], p[paramBoard]), ag.Name, revisionOf(ag)
	f := r.form(p)
	if f.Kind == formNote && f.Step != "" {
		notes, _ := s.profileNotes(ag)
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == f.Step })
		if i < 0 {
			return pluginsdk.ErrGone
		}
		s.stamp = revisionOf(ag.ID, notes[i])
	}
	s.show(f, r.roomPicks)
	return nil
}

func (r *agentRoom) draw(_ context.Context, s roomScene, mac bool) sdui.Node {
	_, ref := pageOf(s.id)
	return s.profileView(s.ws, s.id, ref, mac)
}

func (r *agentRoom) place(s roomScene, p sdui.Params, _ bool) (place, room) {
	f, x := s.shown()
	return s.address(s.route, p, f, false), &agentRoom{x}
}

// send says how the cards at once count when the form has no field for it: the agent works on fewer than two boards.
func (r *agentRoom) send(s roomScene, _ sdui.Node, action string, value map[string]any) {
	f := s.visit.Forms[s.id]
	if action != actionSave || f.Kind != formEdit {
		return
	}
	_, ref := pageOf(s.id)
	agent, _ := pageQuery(ref)
	if ag, ok := s.store.agent(s.ws, agent); ok && len(s.cardsChoiceOf(s.ws, ag).Boards) < 2 {
		value[s.id+"/form/per"] = cmp.Or(f.Per, ag.CardsPer, cardsPerAll)
	}
}

// agentFields are the fields of the form of an agent. The model and the effort are those of the picked runtime.
func agentFields(id string, fields map[string]string) []string {
	form := id + "/form/"
	runtime := "/" + fields[form+"runtime"]
	return []string{form + "name", form + "roles", form + "runtime", form + "model" + runtime, form + "effort" + runtime, form + "instructions", form + "steps", form + "knowledge"}
}

func (r *agentRoom) submit(s roomScene, ev pluginsdk.UIEvent) error {
	kind := s.visit.Forms[s.id].Kind
	fields := fieldsValue(ev.Value)
	var needs []string
	switch {
	case ev.Action == actionSave && kind == formEdit:
		needs = append(agentFields(s.id, fields), s.id+"/form/cards", s.id+"/form/per")
	case ev.Action == actionSave && kind == formTakeover:
		needs = []string{s.id + takeLimit, s.id + takeQuestion}
	case ev.Action == actionNoteSave && kind == formNote:
		needs = []string{s.id + "/form/text"}
	case ev.Action == actionSave, ev.Action == actionNoteSave:
		return errNoPage
	}
	if !hasFields(fields, needs...) {
		return errNoPage
	}
	return nil
}

func (r *agentRoom) act(ctx context.Context, s roomScene, ev pluginsdk.UIEvent, mac bool) (any, error) {
	_, ref := pageOf(s.id)
	return s.profileAct(ctx, ev, s.id, ref, mac)
}
