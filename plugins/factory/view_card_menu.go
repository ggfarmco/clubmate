package main

import (
	"errors"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

func (s cardSheet) cardHeader() sdui.Node {
	props := sdui.HeaderProps{Number: "#" + cardNo(s.c), State: s.headState(s.ws, s.b, s.c, s.line), Epic: s.epicLink(), Large: true}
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
	return ok && r.Cut == nil && isFinal(step) && s.showsAnswer(r)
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
	epic := s.c.Epic != nil
	if onCard {
		if epic {
			entry("/timelineOpen", nameTimeline, "clock.arrow.circlepath", actionTimelineOpen, menuOpen)
		} else {
			entry("/detailsOpen", nameDetails, "list.bullet.rectangle", actionDetailsOpen, menuOpen)
		}
		if answers && r.goesBack(s.b, step) {
			entry("/backOpen", agentsapi.SendBack, "arrow.uturn.backward", actionBackOpen, menuOpen)
		}
		switch {
		case answers:
			entry("/askOpen", agentsapi.LabelAsk, "text.bubble", actionAskOpen, menuOpen)
		case !s.watches() && !s.isPart && !epic:
			entry("/threadOpen", agentsapi.LabelAsk, "text.bubble", actionThreadOpen, menuOpen)
		}
	}
	if s.menuRun(s.ws, s.b, s.c) != "" {
		entry("/agentsOpen", labelSession, "bubble.left", actionAgents, menuOpen)
	}
	if label, hint, ok := s.reviewLabel(s.ws, s.c, s.mac); ok && onCard && !s.reviewsCode() {
		put(s.reviewButton(s.id, label, hint, s.mac && s.f.Kind == formReview), label, menuOpen)
	}
	if !s.isPart && !epic {
		entry("/moveOpen", "Move", "arrow.right", actionMoveOpen, menuCard)
		entry("/editOpen", "Edit", "pencil", actionEditOpen, menuCard)
		entry("/priorityOpen", "Priority", "flag", actionPriorityOpen, menuCard)
	}
	if s.mayWait(s.c) {
		entry("/waitOpen", labelWait, "clock", actionWaitOpen, menuCard)
	}
	out = append(out, s.attachButtons(s.id, s.c)...)
	_, forYou := s.landedForYou(s.ws, s.b, s.c)
	if !s.isPart && checkRevertable(s.c, s.store.acceptStarted(s.ws, s.c)) == nil && !forYou {
		put(s.revertButton(s.ws, s.id, s.b, s.c), "Revert", menuClose)
	}
	if _, suggested := s.store.closeAsk(s.ws, s.c); !s.isPart && !suggested && !closed(s.c.State) {
		out = append(out, s.store.wontDoEntry(s.ws, s.id, s.c))
	}
	return out
}

func (s cardSheet) doneNode(b Board, c Card) sdui.Node {
	text := "Done"
	var facts []string
	if l := c.Landing; l != nil && l.Commit != "" {
		if c.PR == nil {
			text = s.intoSeen("Merged", landsIn(c, b))
		}
		facts = append(facts, whenText(l.At, s.now()), s.branchSeen(short(l.Commit)))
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
	_, closing := s.store.closeAsk(ws, c)
	_, takeBack := s.store.finalYes(ws, c)
	_, toGate := s.stuckReturn(ws, s.b, c)
	_, _, inDoc := s.docOnCard(ws, c)
	_, finishes := doneStep(s.b)
	out := cardKeyFacts{
		Mac: s.mac, Form: s.f.Kind, Placed: s.f.At != "", State: c.State, Part: s.isPart, Epic: c.Epic != nil, Closing: closing,
		BringBack: mayBringBack(c), BacksPR: backsPR(c), ShutsPR: c.State == statePRClosed, TakeBack: takeBack, Skipped: s.offersGate(ws, s.b, c),
		ToGate: toGate && !inDoc, MayWait: s.mayWait(c), MayAttach: s.mayAttach(c), Copies: c.Part == nil,
		Talk: s.talkKeyed(ws, c), Review: s.reviewKeyed(ws, s.id, c, s.mac), Session: s.line.Button != "", Council: s.op.keyed(),
		Agents: s.menuRun(ws, s.b, c) != "", Done: !s.isPart && c.Epic == nil && !closed(c.State) && finishes, AskPost: !s.isPart && s.mayAskPost(ws, s.id, s.b, c),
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
