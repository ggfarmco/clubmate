package main

import "slices"

type teamKeyFacts struct {
	Board   string
	Mac     bool
	Form    string
	Done    bool
	Experts bool
	Decides bool
}

func teamFormActions(f teamKeyFacts) []pageAction {
	if f.Done {
		return nil
	}
	switch f.Form {
	case formFill:
		return []pageAction{press("choice", stepCombos...), press("choose", keyReturn), held("apply", keySend)}
	case formRole:
		out := []pageAction{press("row", stepCombos...), press("open", keyReturn), press("change", "c").on(changeSuffix), press("instructions", "e")}
		if f.Experts {
			out = append(out, press("experts", "x"))
		}
		if f.Decides {
			out = append(out, press("who decides", "g"))
		}
		return out
	case formExperts:
		return []pageAction{press("expert", stepCombos...), press("tick", keyReturn), held("apply", keySend)}
	case formDecides:
		return []pageAction{press("choice", stepCombos...), press("choose", keyReturn), held("apply", keySend)}
	case formTexts:
		return []pageAction{held("apply", keySend), newLineAction()}
	case formNewAgent:
		return []pageAction{held("make", keySend), newLineAction()}
	case formInvite:
		return []pageAction{held("go on", keySend)}
	case formJoin:
		return []pageAction{held("let in", keySend)}
	case "":
		return []pageAction{press("row", stepCombos...), press("open", keyReturn), press("change role", "c"), press("instructions", "e")}
	}
	return nil
}

func teamActions(f teamKeyFacts) []pageAction {
	own := teamFormActions(f)
	if !f.Mac {
		own = heldOnly(own)
	}
	leave := press("board", "esc")
	if f.Form != "" {
		leave = press(labelStop, "esc")
	}
	if f.Form == formRole {
		leave = press(labelBack, "esc")
	}
	if f.Done || f.Form == formPerson {
		leave = press(labelClose, "esc")
	}
	return joinActions(own, []pageAction{press("new agent", "n").on("/new"), press("new role", "r").on("/role"), press("invite a person", "p").on("/invite", menuNode+actionInvite)}, viewActions(f.Board), []pageAction{newCardAction(), leave})
}

func heldOnly(actions []pageAction) []pageAction {
	var out []pageAction
	for _, x := range actions {
		if x.Held {
			out = append(out, x)
		}
	}
	return out
}

func personActions(form string, done bool) []pageAction {
	if done || form == "" {
		return []pageAction{press(labelClose, "esc")}
	}
	return joinActions(heldOnly(teamFormActions(teamKeyFacts{Form: form})), []pageAction{press(labelClose, "esc")})
}

type agentKeyFacts struct {
	Mac   bool
	Form  string
	Fresh string
}

func agentActions(f agentKeyFacts) []pageAction {
	var own []pageAction
	switch f.Form {
	case "":
		if f.Mac {
			own = append(own, press("row", stepCombos...), press("open", keyReturn))
		}
	case formEdit, formNote:
		own = append(own, held("save", keySend), newLineAction())
	case formTakeover:
		own = append(own, held("save", keySend))
	}
	own = append(own, press("edit", "e").on("/edit"), press("add a note", "n").on("/note"), press("run a retro", "r").on("/retro"))
	if f.Fresh != "" {
		own = append(own, press("undo the new note", "u").on(undoSuffix+f.Fresh), press("mark all read", "m").on("/read-all"))
	}
	own = append(own, newCardAction())
	part := slices.Contains(profileParts, f.Form)
	if f.Mac && part {
		return append(own, press(labelBack, "esc", keyBack))
	}
	if f.Mac {
		return joinActions(own, closeActions(f.Form))
	}
	if f.Form != "" && !part {
		own = append(own, press(labelStop, "esc"))
	}
	return own
}

type workflowKeyFacts struct {
	Board     string
	Mac       bool
	Form      string
	Alone     bool
	Picture   bool
	Steps     bool
	Checks    bool
	Merges    bool
	Suggested bool
	Switches  bool
}

func workflowFormActions(form string) []pageAction {
	switch form {
	case formChange:
		return []pageAction{held("open the Board writer", keySend), newLineAction()}
	case formMerge:
		return []pageAction{held("choose", keyReturn), held("apply", keySend)}
	case formRule:
		return []pageAction{held("add the rule", keySend)}
	case formBranches:
		return []pageAction{held("apply", keySend)}
	}
	return nil
}

func workflowActions(f workflowKeyFacts) []pageAction {
	leave := press("board", "esc")
	switch f.Form {
	case "":
	case formChange, formRule:
		leave = press(labelStop, "esc")
	default:
		leave = press(labelClose, "esc")
	}
	own := workflowFormActions(f.Form)
	if f.Alone {
		return joinActions(own, []pageAction{leave})
	}
	switch {
	case f.Picture:
		own = append(own, held("step", stepCombos...), held("its moves", "tab", "shift+tab"), held("full screen", "shift+z"))
		leave = press("the steps", "esc")
	case f.Steps:
		own = append(own, press("step, or row of the step", stepCombos...), press("open", keyReturn), press("the rows of the step and back", "tab", "shift+tab"))
	}
	if f.Mac && !f.Picture && flowFree(f.Form) {
		own = append(own, press("full screen picture", "shift+z").on(pictureSuffix))
	}
	own = append(own, press("change", "c").on(changeSuffix, menuNode+actionChange))
	if f.Checks {
		own = append(own, press("check the change", "t").on(menuNode+actionTrial))
	}
	if f.Merges {
		nodes := []string{menuNode + formMerge}
		if f.Suggested {
			nodes = append(nodes, "/suggest")
		}
		own = append(own, press("merge settings", "m").on(nodes...))
	}
	own = append(own, press("branches", "b").on(menuNode+formBranches), press("export", "shift+e").on(menuNode+actionExport))
	if f.Switches {
		own = append(own, held("switch it on", keySend))
	}
	return joinActions(own, viewActions(f.Board), []pageAction{newCardAction(), leave})
}

func pickedStepActions(opens bool) []pageAction {
	out := []pageAction{held("step", stepCombos...), held("its moves", "tab", "shift+tab")}
	if opens {
		out = append(out, held("change who does it", keyReturn))
	}
	return append(out, held("clear", "esc"))
}

func newBoardActions() []pageAction {
	return []pageAction{held("open the Board writer", keySend), newLineAction(), press(labelBack, "esc")}
}

type journalKeyFacts struct {
	Board     string
	Mac       bool
	Rows      bool
	Posts     bool
	OnlyPosts bool
	History   bool
	Spend     bool
}

func journalActions(f journalKeyFacts) []pageAction {
	var out []pageAction
	leave := press("board", "esc")
	switch {
	case f.History:
		out = append(out, press("the cards", "h").on(rowsSuffix), held("visit", "left", "right"), held("open the card", keyReturn))
		leave = press("the cards", "esc")
	case f.Rows:
		out = append(out, press("card", stepCombos...), press("open", keyReturn), press("history", "h").on(historySuffix))
	default:
		out = append(out, held("open", keyReturn), press("history", "h").on(historySuffix))
	}
	switch {
	case f.History || f.OnlyPosts:
	case f.Posts:
		out = append(out, press("hide posts and retros", "f"))
	default:
		out = append(out, press("show posts and retros", "f"))
	}
	if f.Spend {
		out = append(out, press("time and cost", "t").on(spendButton))
	}
	out = append(out, press("period", "p"))
	out = append(out, viewActions(f.Board)...)
	out = append(out, newCardAction())
	if f.Mac {
		out = append(out, leave)
	}
	return out
}

func spendActions(own bool) []pageAction {
	if !own {
		return closeActions("")
	}
	return append([]pageAction{press("period", "p")}, closeActions("")...)
}

type dayKeyFacts struct {
	Rows     bool
	Talk     bool
	TalkNode string
	Others   bool
	Undo     bool
	Run      bool
}

func dayActions(f dayKeyFacts) []pageAction {
	var out []pageAction
	if f.Rows {
		out = append(out, press("row", stepCombos...), press("open or fold", keyReturn))
	}
	if f.Talk {
		out = append(out, press("discussion", "t").on(f.TalkNode))
	}
	if f.Others {
		out = append(out, press("older day", "["), press("newer day", "]"))
	}
	if f.Undo {
		out = append(out, held("undo the cleanup", "u"))
	}
	if f.Run {
		out = append(out, press("run the cleanup", "r").on("/run"))
	}
	return append(out, newCardAction())
}

func dayTalkActions(session bool) []pageAction {
	out := []pageAction{press("problem", stepCombos...)}
	if session {
		out = append(out, press("open the session of the agent", "o").on("/session"))
	}
	return append(append(out, closeActions("")...), newCardAction())
}

type tidyKeyFacts struct {
	Rows bool
	Back string
}

func tidyActions(f tidyKeyFacts) []pageAction {
	var out []pageAction
	if f.Rows {
		out = append(out, press("lesson", stepCombos...), press("open or fold", keyReturn))
	}
	if f.Back != "" {
		out = append(out, press("bring the lesson back", "b").on(f.Back))
	}
	return append(append(out, closeActions("")...), newCardAction())
}

func chooseBoardActions(rows bool) []pageAction {
	if !rows {
		return []pageAction{press(labelStop, "esc")}
	}
	return []pageAction{press("board", stepCombos...), press("pick", keyReturn), press(labelStop, "esc")}
}

func moveBoardActions(hosts bool) []pageAction {
	if !hosts {
		return []pageAction{held("open a link", keySend), press(labelStop, "esc")}
	}
	return []pageAction{held("move", keySend), press(labelStop, "esc")}
}

func movedBoardActions() []pageAction {
	return []pageAction{press("invite a person", "p").on("/invite"), press(labelBack, "esc")}
}

func backActions() []pageAction { return []pageAction{press(labelBack, "esc")} }

func linkActions() []pageAction {
	return []pageAction{held("go on", keySend), press(labelStop, "esc")}
}

func linkedActions(code bool) []pageAction {
	if !code {
		return nil
	}
	return []pageAction{held("copy the code", "cmd+c")}
}
