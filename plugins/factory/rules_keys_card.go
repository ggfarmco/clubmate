package main

import (
	"slices"

	"clubmate/plugins/internal/agentsapi"
)

type councilKeyFacts struct {
	Picks bool
	Votes bool
	At    bool
	Run   bool
	Open  bool
	Live  bool
	Retry bool
}

func councilActions(f councilKeyFacts, free bool) []pageAction {
	if !f.Picks {
		return nil
	}
	one, fold := "expert", "open or fold the opinion"
	if f.Votes {
		one, fold = "voter", "open or fold the vote"
	}
	out := []pageAction{press(one, stepCombos...)}
	if f.At {
		out = append(out, press(fold, keyReturn))
	}
	if f.Run {
		out = append(out, press("open the session of the "+one, "o"))
	}
	if !free {
		return out
	}
	if f.Live && f.At && f.Open {
		out = append(out, press("continue without the "+one, "x"))
	}
	if f.Live && f.Votes {
		out = append(out, press("decide the vote yourself", "v").on("/decide"))
	}
	if f.Retry {
		out = append(out, press("try again", keySend))
	}
	return out
}

type partsKeyFacts struct {
	Picks    bool
	At       bool
	Bad      bool
	Asks     bool
	Finished bool
	Opened   bool
}

func partsActions(f partsKeyFacts, free bool) []pageAction {
	if !f.Picks {
		return nil
	}
	out := []pageAction{press("part", stepCombos...)}
	switch {
	case !f.At:
	case f.Asks:
		out = append(out, press("answer the part", keyReturn))
	case f.Finished && f.Opened:
		out = append(out, press("close the finished parts", keyReturn))
	case f.Finished:
		out = append(out, press("open the finished parts", keyReturn))
	default:
		out = append(out, press("open the part", keyReturn))
	}
	if f.Bad && free {
		out = append(out, press("try the part again", keySend))
	}
	return out
}

type answerKeyFacts struct {
	Pick bool
	Next bool
	Send bool
	Doc  bool
}

func answerActions(f answerKeyFacts) []pageAction {
	var out []pageAction
	if f.Pick {
		out = append(out, held("pick an answer", optionCombos...))
	}
	if f.Next {
		out = append(out, held("next question", nextKey))
	}
	if f.Send {
		out = append(out, held("send the answer; in the thread field: post", sendKey))
	}
	if f.Doc {
		out = append(out, held("ask in a doc", "opt+d"))
	}
	return out
}

func askDocActions(state string) []pageAction {
	switch state {
	case agentsapi.AskWaitWaits:
		return []pageAction{held("open the doc", docOpenKey)}
	case agentsapi.AskWaitHeld:
		return []pageAction{held("undo the answers", docUndoKey)}
	case agentsapi.AskWaitWhy:
		return []pageAction{held("say why", docWhyHint)}
	case agentsapi.AskWaitNone:
		return []pageAction{held("ask again", docAgainKey), held("answer here", docHereKey)}
	}
	return nil
}

func docPageActions() []pageAction {
	return []pageAction{held("back to the card", docBackKey, docOpenKey)}
}

type cardKeyFacts struct {
	Mac    bool
	Form   string
	Placed bool

	State     string
	Part      bool
	PartMoves bool
	Closing   bool
	BringBack bool
	BacksPR   bool
	ShutsPR   bool
	PRHost    string
	TakeBack  bool
	ToGate    bool
	Skipped   bool
	MayWait   bool
	MayAttach bool
	Copies    bool
	Session   bool
	Agents    bool
	Done      bool
	AskPost   bool
	StuckPart bool
	LeaveOut  bool
	StuckAct  string

	Gate    *gateKeyFacts // the gate that the page asks about
	Answer  answerKeyFacts
	AskDoc  string
	Talk    talkKeyFacts
	Review  reviewKeyFacts
	Council councilKeyFacts
	Rows    bool
	RowAt   bool
}

func cardFormActions(f cardKeyFacts) []pageAction {
	switch f.Form {
	case formWait:
		if f.Placed {
			return []pageAction{held("save", keySend)}
		}
		return []pageAction{held("pick", arrowCombos...), held("take the card", keyReturn)}
	case formWaits:
		return []pageAction{held("save", keySend)}
	case formEdit:
		return []pageAction{held("save", keySend), newLineAction()}
	case formPriority:
		if f.Mac {
			return []pageAction{press("pick", stepCombos...), press("set the priority", keyReturn)}
		}
		return []pageAction{held("pick", arrowCombos...), held("set the priority", keyReturn)}
	case formAttach:
		return []pageAction{held("pick", arrowCombos...), held("attach", keyReturn)}
	case formMove:
		if f.Mac {
			return []pageAction{held("pick the step", stepCombos...), held("move", keySend)}
		}
		return []pageAction{held("move", keySend)}
	case formLeaveOut:
		return []pageAction{held("leave the part out", keySend)}
	case formWithout:
		return []pageAction{held("continue", keySend)}
	}
	return nil
}

func cardWaitsActions(f cardKeyFacts) []pageAction {
	if f.Form != "" || !f.Mac {
		return nil
	}
	var out []pageAction
	if f.Closing {
		out = append(out, held("close the card", "w"), held("keep and restart", "b"), newLineAction())
	}
	if f.StuckPart {
		out = append(out, held("try again", keySend))
		if f.LeaveOut {
			out = append(out, held("leave the part out", "w"))
		}
	}
	if f.StuckAct != "" {
		out = append(out, held(lowerFirst(f.StuckAct), keySend))
	}
	out = append(out, askDocActions(f.AskDoc)...)
	return append(out, answerActions(f.Answer)...)
}

func cardRowActions(f cardKeyFacts) []pageAction {
	if !f.Mac || holdsRows(f.Form) {
		return nil
	}
	var out []pageAction
	if f.Rows && f.RowAt {
		out = append(out, press("open the row", keyReturn))
	}
	free := f.Form == ""
	out = append(out, councilActions(f.Council, free)...)
	if f.Rows {
		out = append(out, press("row", stepCombos...))
	}
	return out
}

func cardStateActions(f cardKeyFacts) []pageAction {
	var out []pageAction
	if f.TakeBack {
		out = append(out, press("take it back", "g").on("/takeBack"))
	}
	if f.ToGate && f.Form == "" {
		out = append(out, press("open the gate", keyReturn).on("/toGate"))
	}
	if f.PRHost != "" && f.Mac {
		out = append(out, press("open on "+f.PRHost, keyPR))
	}
	switch {
	case f.BacksPR:
		out = append(out, press("send back", keySendBack).on("/pr/back"))
	case f.BringBack:
		out = append(out, press("bring back", keySendBack).on("/bringBack"))
	}
	switch {
	case f.Part && f.LeaveOut && !f.StuckPart:
		out = append(out, press("leave the part out", "w").on("/part/leave"))
	case f.Part, f.Closing, closed(f.State):
	case f.ShutsPR:
		out = append(out, press("won't do", "w").on("/pr/close"))
	default:
		out = append(out, press("won't do", "w").on("/wontDo"))
	}
	return out
}

func cardOwnActions(f cardKeyFacts) []pageAction {
	var out []pageAction
	if !f.Part || f.PartMoves {
		out = append(out, press("move to a step", "s").on("/moveOpen", "/stuck/move", "/answer/move"))
	}
	out = append(out, press("edit", "e").on("/editOpen"))
	if !f.Part {
		out = append(out, press("priority", "p").on("/priorityOpen"))
	}
	if f.Done {
		out = append(out, press("done", "d"))
	}
	out = append(out, press("timeline", "f").on("/timelineOpen"))
	if f.Agents {
		out = append(out, press("open in Agents", "o").on("/agentsOpen"))
	}
	if f.Skipped {
		out = append(out, press("make this gate apply", "y").on("/gateApply"))
	}
	if f.MayWait && f.Mac {
		out = append(out, press("wait for a card", keyWait).on("/waitOpen", "/wait/change"))
	}
	if f.MayAttach {
		out = append(out, press("attach", keyAttach).on("/attachOpen"))
	}
	if f.Copies {
		out = append(out, held("copy link", keyCopyLink))
	}
	if f.AskPost {
		out = append(out, press("ask about your comment", agentsapi.AskKey))
	}
	if f.Session && f.Mac {
		out = append(out, held("show or hide the session", "cmd+b").on("/session"))
	}
	return out
}

func threadActions(mac bool) []pageAction {
	if !mac {
		return nil
	}
	return []pageAction{press("thread", "t"), press("mention", "shift+2"), held("post to thread", keySend), newLineAction()}
}

// gateForm says that a form stands in the place of the buttons of a gate.
func gateForm(kind string) bool {
	return slices.Contains([]string{formAsk, formAskRun, formBack, formDiscuss}, kind)
}

func cardActions(f cardKeyFacts) []pageAction {
	leave := closeActions(f.Form)
	if !f.Mac {
		leave = nil
		if f.Form == formStop || gateForm(f.Form) {
			leave = []pageAction{press(labelStop, "esc")}
		}
	}
	if gateForm(f.Form) {
		return joinActions(gateFormActions(f.Form, f.Gate == nil || f.Gate.Picks || f.Form != formAsk), leave)
	}
	var gate []pageAction
	if f.Gate != nil {
		gate = gateActions(*f.Gate)
	}
	return joinActions(
		gate, cardFormActions(f), cardWaitsActions(f), f.Review.rows(), cardRowActions(f), cardStateActions(f),
		talkActions(f.Talk), []pageAction{press("thread", "t", "shift+2").on("/threadOpen")}, f.Review.button(), cardOwnActions(f),
		leave,
	)
}

type timelineKeyFacts struct {
	Card  string
	Mac   bool
	Form  string
	Moves bool
	Ask   bool
}

func timelineActions(f timelineKeyFacts) []pageAction {
	leave := subpageLeave(f.Form, f.Mac)
	if f.Form == formAskRun {
		return joinActions(gateFormActions(f.Form, true), leave)
	}
	show := press("moves only", "f").tab(timelineAt(f.Card, "", "", true))
	if f.Moves {
		show = press("all entries", "f").tab(timelinePage(f.Card))
	}
	own := []pageAction{show}
	if f.Ask {
		own = append(own, press("ask about your comment", agentsapi.AskKey))
	}
	return joinActions(own, threadActions(f.Mac), leave)
}

func subpageLeave(form string, mac bool) []pageAction {
	var out []pageAction
	switch {
	case mac:
		return append(out, closeActions(form)...)
	case form != "":
		return append(out, press(labelStop, "esc"))
	}
	return out
}

func stepsActions(skipped, mac bool) []pageAction {
	var own []pageAction
	if skipped {
		own = append(own, press("make this gate apply", "y").on("/gateApply"))
	}
	return joinActions(own, subpageLeave("", mac))
}
