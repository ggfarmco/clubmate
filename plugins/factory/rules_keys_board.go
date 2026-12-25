package main

type boardKeyFacts struct {
	Board     string
	Neighbors bool
}

func boardActions(f boardKeyFacts) []pageAction {
	out := []pageAction{held("card", "j", "k"), held("column", "h", "l"), held("open", keyReturn), newCardAction(), press("Needs you", "i")}
	if f.Neighbors {
		out = append(out, press("previous board", "["), press("next board", "]"))
	}
	return append(out, viewActions(f.Board)...)
}

func needsActions(askDoc string) []pageAction {
	own := []pageAction{held("card", stepCombos...), held("show in the preview", keyReturn), press("to the preview and back", "tab")}
	return joinActions(own, askDocActions(askDoc), []pageAction{newCardAction()})
}

func ideaActions() []pageAction {
	return []pageAction{held("add card", keySend), newLineAction(), press(labelStop, "esc")}
}
