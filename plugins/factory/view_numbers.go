package main

import (
	"context"
	"errors"
	"strconv"

	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

var errTaskOnMac = errors.New("this version of the app cannot open it here: open the task in the Backlog tab")

func (a *app) numbersIn(ws string, c Card, text string) map[int]docrender.Target {
	return docrender.Lookup{
		Bare:       docrender.BareCard,
		CardsKnown: true,
		Task:       a.taskTitle(ws, c.ID),
		Card: func(number int) (docrender.Target, bool) {
			other, ok := a.store.cardNumbered(ws, number)
			if !ok {
				return docrender.Target{}, false
			}
			return a.cardRef(ws, other).Target(), true
		},
	}.Targets([]byte(text))
}

func (a *app) prose(ws string, c Card, text string) sdui.Node {
	tasks, cards := docrender.Split(a.numbersIn(ws, c, text))
	n := sdui.WithNumberLinks(sdui.Markdown(text), tasks, cards)
	if len(tasks)+len(cards) == 0 {
		return n
	}
	return sdui.WithOn(n, sdui.OnSelect, sdui.Event(actionOpenDoc))
}

func (s *store) cardNumbered(ws string, number int) (Card, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if st := s.state[ws]; st != nil {
		for _, c := range st.cards {
			if c.Number == number && c.Part == nil {
				return c.clone(), true
			}
		}
	}
	return Card{}, false
}

func (a *app) openNumber(ctx context.Context, ev pluginsdk.UIEvent, path string, mac bool) (any, bool, error) {
	kind, ref := placeCard, ""
	if card, ok := docrender.CardID(path); ok {
		ref = card
	} else if task, ok := docrender.TaskID(path); ok {
		kind, ref = placeTask, strconv.Itoa(task)
	} else {
		return nil, false, nil
	}
	out, err := a.openPlace(ctx, ev, kind, ref, mac)
	return out, true, err
}
