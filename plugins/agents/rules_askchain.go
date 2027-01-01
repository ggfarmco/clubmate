package main

// chains reports whether a new question of this turn would be the third card in a row: two in this turn, or one now and one in the turn
// before. A card counts when the person answered it or can still answer it. A restart closes a card with no answer, and the agent then
// asks the same again, which is no chain.
func chains(turn int, entries []*entry, open func(id string) bool) bool {
	var now, before int
	for _, en := range entries {
		if en.Kind != entryElicitation || en.Elicitation == nil || en.Response == nil && !open(en.ID) {
			continue
		}
		switch en.Turn {
		case turn:
			now++
		case turn - 1:
			before++
		}
	}
	return now > 1 || now == 1 && before > 0
}
