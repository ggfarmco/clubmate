package main

import (
	"slices"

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
	Mac      bool
	Form     string
	Picks    bool
	Empty    bool
	Left     bool
	Request  string
	Yes      string
	GoesBack bool
	Docs     bool
	AskPost  bool
	Talk     talkKeyFacts
	Review   reviewKeyFacts
	Voters   councilKeyFacts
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

func gateActions(f gateKeyFacts) []pageAction {
	var leave []pageAction
	if f.Mac {
		leave = closeActions(f.Form)
	}
	switch {
	case f.Empty:
		return joinActions(leave, []pageAction{newCardAction()})
	case f.Left:
		return joinActions([]pageAction{held("open a card of the queue", keyReturn)}, leave, []pageAction{newCardAction()})
	case f.Form != "" && f.Form != formReview:
		return joinActions(gateFormActions(f.Form, f.Picks), leave)
	}
	var out []pageAction
	if f.Yes != "" {
		out = append(out, press(lowerFirst(f.Yes), "a").on("/approve/"+f.Request))
	}
	out = append(out, talkActions(f.Talk)...)
	out = append(out, press("ask in thread", "q").on("/askOpen"))
	if f.GoesBack {
		out = append(out, press("send back", keySendBack).on("/backOpen"))
	}
	if f.Docs {
		out = append(out, press("open the first document", keyOpenDoc))
	}
	out = append(out, f.Review.button()...)
	if f.AskPost {
		out = append(out, press("ask about your comment", agentsapi.AskKey))
	}
	out = append(out, newCardAction())
	voters := slices.DeleteFunc(councilActions(f.Voters, true), func(x pageAction) bool { return slices.Contains(x.Combos, keyOpenDoc) })
	return joinActions(f.Review.rows(), out, voters, leave)
}
