package main

import (
	"clubmate/plugins/internal/agentsapi"
)

type talkKeyFacts struct {
	Node string
	Open bool
}

func talkActions(f talkKeyFacts) []pageAction {
	switch {
	case f.Node == "":
		return nil
	case f.Open:
		return []pageAction{press("open discussion", agentsapi.DiscussKey).on(f.Node)}
	}
	return []pageAction{press("discuss", agentsapi.DiscussKey).on(f.Node)}
}

type reviewKeyFacts struct {
	Label string
	List  bool
}

func (f reviewKeyFacts) rows() []pageAction {
	if !f.List {
		return nil
	}
	return []pageAction{press("review", stepCombos...), press("open the review", keyReturn)}
}

func (f reviewKeyFacts) button() []pageAction {
	switch {
	case f.List:
		return []pageAction{press(lowerFirst(agentsapi.LabelHideReviews), reviewKey).on(reviewSuffix)}
	case f.Label != "":
		return []pageAction{press(lowerFirst(f.Label), reviewKey).on(reviewSuffix)}
	}
	return nil
}

type gateKeyFacts struct {
	Form     string
	Picks    bool
	Busy     bool // a form of the card is open above the gate
	Request  string
	Yes      string
	GoesBack bool
	Docs     bool
	Review   string // the node of the button that opens the document which the gate asks about
}

func gateFormActions(form string, picks bool) []pageAction {
	var out []pageAction
	switch form {
	case formAsk, formAskRun:
		out = append(out, held("ask", keySend))
		if picks {
			out = append(out, held("pick an agent", optionCombos...))
		}
		if form == formAsk {
			out = append(out, newLineAction())
		}
	case formBack:
		out = append(out, held("send back", keySend), held("pick a step", optionCombos...), newLineAction())
	case formDiscuss:
		out = append(out, held("discuss", keySend), newLineAction())
	case formWithout:
		out = append(out, held("continue", keySend))
	}
	return out
}

// gateActions are the keys that a card has only while its gate waits. They come before the keys of the card.
func gateActions(f gateKeyFacts) []pageAction {
	if f.Busy || (pageForm{Kind: f.Form}).fills() {
		return nil
	}
	var out []pageAction
	if f.Yes != "" {
		out = append(out, press(lowerFirst(f.Yes), "a").on("/approve/"+f.Request))
		out = append(out, press("ask in thread", "q").on("/askOpen"))
	}
	if f.GoesBack {
		out = append(out, press("send back", keySendBack).on("/backOpen"))
	}
	if f.Docs {
		out = append(out, press("open the first document", keyOpenDoc))
	}
	if f.Review != "" {
		out = append(out, press("review the document", reviewKey).on(f.Review))
	}
	return out
}
