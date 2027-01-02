package main

import "clubmate/pkg/sdui"

// epicLines is what the prompt of a step says about epics: how to check one, how to land one, or when to cut a card into one.
func (s *store) epicLines(ws string, b Board, c Card, step Step) string {
	if c.Epic != nil {
		return checkLines(b, c, s.membersOf(ws, c.ID), s.returnedCut(ws, c, true))
	}
	if c.InEpic == nil {
		// The step of the prompt is the one that the card stands on.
		if c.Step = step.ID; s.mayCut(ws, b, c) != nil {
			return ""
		}
		return cutLines(b, c, s.returnedCut(ws, c, false))
	}
	if e, ok := s.epicOf(ws, c); ok && c.accepts() {
		return acceptLines(b, e, c, s.membersOf(ws, e.ID))
	}
	return ""
}

// membersOf gives the cards of an epic by their numbers. A line of the list with no card yet is not in it.
func (s *store) membersOf(ws, epic string) []Card {
	return s.cardsWhere(ws, func(c Card) bool { return c.InEpic != nil && c.InEpic.ID == epic })
}

// openMembers gives the cards of an epic that are not closed, Accept and land too. A decision about them reads it under the store's lock.
func (s *store) openMembers(ws, epic string) []Card { return openOf(s.membersOf(ws, epic)) }

// epicOf gives the epic that the card is in.
func (s *store) epicOf(ws string, c Card) (Card, bool) {
	if c.InEpic == nil {
		return Card{}, false
	}
	e, ok := s.card(ws, c.InEpic.ID)
	return e, ok && e.Epic != nil
}

// unmadeCard gives the card of a line that has its number and waits to be made. An epic that is closed makes none.
func (s *store) unmadeCard(ws, id string) (Card, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil || id == "" {
		return Card{}, false
	}
	for _, e := range st.cards {
		if e.Epic == nil || closed(e.State) {
			continue
		}
		for _, l := range e.Epic.Cards {
			if l.ID == id {
				return Card{ID: l.ID, Number: l.Number, Board: e.Board, Title: l.Title, State: stateQueued}, true
			}
		}
	}
	return Card{}, false
}

// epicTile gives what the tile of a card says about its epic: the link, and the shared branch that the card goes into.
func (s *store) epicTile(ws string, c Card) (*sdui.EpicLink, string) {
	e, ok := s.epicOf(ws, c)
	if !ok {
		return nil, ""
	}
	into := ""
	if c.landsShared() && e.Epic.Branch != "" {
		into = e.Epic.Branch
	}
	return &sdui.EpicLink{ID: e.ID, Number: e.Number, Title: e.Title, Activity: pageActivity(kindEpic + ":" + e.ID)}, into
}
