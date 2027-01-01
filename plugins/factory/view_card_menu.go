package main

import (
	"errors"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func (s cardSheet) cardHeader() sdui.Node {
	props := sdui.HeaderProps{Number: "#" + cardNo(s.c), State: s.headState(s.ws, s.b, s.c, s.line), Large: true}
	switch {
	case s.isPart:
		props.Meta = "Part of #" + cardNo(s.parent)
	case !s.mac:
		props.Meta = s.b.Title
	}
	return sdui.Header(cardTitle(s.c), props, s.menu()...)
}

// gateAnswer is the gate that this reader can answer on the page.
func (s cardSheet) gateAnswer() (Request, bool) {
	r, ok := s.acceptOf(s.ws, s.c)
	return r, ok && !s.watches() && s.mayAnswerHere(s.ws, s.b, r) == nil
}

// showsAnswer says that the page of the card draws the buttons of this gate for the reader. The merge alone may be out of their reach: then they see why, and only the merge is off.
func (s cardSheet) showsAnswer(r Request) bool {
	err := s.mayAnswerHere(s.ws, s.b, r)
	return !s.watches() && (err == nil || errors.Is(err, errNeedsMerge))
}

// reviewsCode says that Review of the changes stands beside the answer, so the menu leaves it out.
func (s cardSheet) reviewsCode() bool {
	r, ok := s.acceptOf(s.ws, s.c)
	step, _ := stepOf(s.b, r.Step)
	return ok && isFinal(step) && s.showsAnswer(r)
}

// menu is all that the card can do beside what its page shows. Details has it too, without what only the page of the card draws.
func (s cardSheet) menu() []sdui.Node {
	var out []sdui.Node
	put := func(n sdui.Node, label, group string) {
		out = append(out, sdui.WithMenu(n, sdui.MenuWords{Label: label, Group: group}))
	}
	entry := func(node, label, icon, action, group string) {
		put(sdui.WithAction(sdui.Button(s.id+node, label, icon), action), label, group)
	}
	kind, _ := pageOf(s.id)
	onCard := kind == kindCard
	r, answers := s.gateAnswer()
	step, _ := stepOf(s.b, r.Step)
	if onCard {
		entry("/detailsOpen", nameDetails, "list.bullet.rectangle", actionDetailsOpen, menuOpen)
		if answers && goesBack(s.b, step) {
			entry("/backOpen", agentsapi.SendBack, "arrow.uturn.backward", actionBackOpen, menuOpen)
		}
		switch {
		case answers:
			entry("/askOpen", agentsapi.LabelAsk, "text.bubble", actionAskOpen, menuOpen)
		case !s.watches():
			entry("/threadOpen", agentsapi.LabelAsk, "text.bubble", actionThreadOpen, menuOpen)
		}
	}
	if s.menuRun(s.ws, s.b, s.c) != "" {
		entry("/agentsOpen", labelSession, "bubble.left", actionAgents, menuOpen)
	}
	if label, hint, ok := s.reviewLabel(s.ws, s.c, s.mac); ok && onCard && !s.reviewsCode() {
		put(s.reviewButton(s.id, label, hint, s.mac && s.f.Kind == formReview), label, menuOpen)
	}
	if !s.isPart {
		entry("/moveOpen", "Move", "arrow.right", actionMoveOpen, menuCard)
	}
	entry("/editOpen", "Edit", "pencil", actionEditOpen, menuCard)
	if !s.isPart {
		entry("/priorityOpen", "Priority", "flag", actionPriorityOpen, menuCard)
	}
	if s.mayWait(s.c) {
		entry("/waitOpen", labelWait, "clock", actionWaitOpen, menuCard)
	}
	out = append(out, s.attachButtons(s.id, s.c)...)
	_, forYou := s.landedForYou(s.ws, s.b, s.c)
	if !s.isPart && checkRevertable(s.c) == nil && !forYou {
		put(s.revertButton(s.ws, s.id, s.b, s.c), "Revert", menuClose)
	}
	if s.isPart && !stuckPart(s.parent, s.c) && s.mayLeaveOut(s.ws, s.c) == nil {
		put(s.leaveButton(s.id+"/part/leave", s.parent, s.c), "Leave out", menuClose)
	}
	if _, suggested := s.closeAsk(s.ws, s.c); !s.isPart && !suggested && !closed(s.c.State) {
		drop := sdui.WithAction(sdui.Button(s.id+"/wontDo", "Won't do", iconClose), actionWontDo)
		put(sdui.WithVariant(drop, sdui.VariantDanger), "Won't do", menuClose)
	}
	return out
}

func (s cardSheet) doneNode(b Board, c Card) sdui.Node {
	text := "Done"
	var facts []string
	if l := c.Landing; l != nil && l.Commit != "" {
		if c.PR == nil {
			text = "Merged into " + landsIn(c, b)
		}
		facts = append(facts, whenText(l.At, s.now()), short(l.Commit))
	}
	if c.Landing != nil && c.Landing.Reverted {
		facts = append(facts, "reverted")
	}
	nodes := []sdui.Node{sdui.WithTone(sdui.StrongText(text), "success")}
	if len(facts) > 0 {
		nodes = append(nodes, sdui.MutedText(joinRow(facts...)))
	}
	return sdui.Card("success", "checkmark", nodes...)
}

func (s cardSheet) cardKeyed() cardKeyFacts {
	ws, c := s.ws, s.c
	_, closing := s.closeAsk(ws, c)
	_, takeBack := s.finalYes(ws, c)
	_, toGate := s.stuckReturn(ws, s.b, c)
	_, _, inDoc := s.docOnCard(ws, c)
	_, finishes := doneStep(s.b)
	out := cardKeyFacts{
		Mac: s.mac, Form: s.f.Kind, Placed: s.f.At != "", State: c.State, Part: s.isPart, PartMoves: s.isPart && len(s.partMovesOf(ws, c)) > 0, Closing: closing,
		BringBack: mayBringBack(c), BacksPR: backsPR(c), ShutsPR: c.State == statePRClosed, TakeBack: takeBack, Skipped: s.offersGate(ws, s.b, c),
		ToGate: toGate && !inDoc, MayWait: s.mayWait(c), MayAttach: s.mayAttach(c), Copies: c.Part == nil,
		StuckPart: s.isPart && stuckPart(s.parent, c), LeaveOut: s.isPart && s.mayLeaveOut(ws, c) == nil,
		Talk: s.talkKeyed(ws, c), Review: s.reviewKeyed(ws, s.id, c, s.mac), Session: s.line.Button != "", Council: s.op.keyed(),
		Agents: s.menuRun(ws, s.b, c) != "", Done: !s.isPart && !closed(c.State) && finishes, AskPost: !s.isPart && s.mayAskPost(ws, s.id, s.b, c),
	}
	if c.PR != nil {
		out.PRHost = c.PR.words().Host
	}
	if w, _, ok := s.docOnCard(ws, c); ok {
		out.AskDoc = w.State
	} else if q, ok := s.cardQuestion(ws, c.ID); ok && s.asksNow(ws, c) && !out.Closing {
		out.Answer = answerKeyed(q)
	}
	return out
}
