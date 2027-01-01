package main

import (
	"fmt"
	"strings"

	"clubmate/pkg/contract"
)

const (
	plainYou = "you"
	theOwner = "the owner"
)

type waiter string

func isHuman(addr Address) bool {
	return isUserAddress(addr) || strings.HasPrefix(string(addr), addrPerson+":")
}

// watches says that the reader only looks, as an Observer of this board.
func (a *app) watches() bool {
	return a.me != nil && !a.me.has(contract.RightBoardAct)
}

// wakes says that a word of this reader may start an agent.
func (a *app) wakes() bool {
	return a.me == nil || a.me.by.MayStartAgents()
}

// ownerReads says that the owner reads the page: some commands take nobody else.
func (a *app) ownerReads() bool { return a.me == nil }

// forOther says that the page speaks to one who is not the person whose answer is due.
func (a *app) forOther() bool {
	if a.turn != nil {
		return !a.turn.mine
	}
	return a.me != nil
}

func (a *app) waiter() waiter {
	switch {
	case !a.forOther():
		return plainYou
	case a.turn != nil:
		return waiter(a.turn.name)
	}
	return theOwner
}

func (a *app) voice(you, named string) string {
	if !a.forOther() {
		return you
	}
	text := fmt.Sprintf(named, a.whom())
	if a.whom() == theOwner && strings.HasPrefix(named, "%") && named != "%s" {
		return upperFirst(text)
	}
	return text
}

func (a *app) alert(tone string) string {
	if a.watches() || a.forOther() {
		return ""
	}
	return tone
}

func (a *app) markWords(text string) string {
	if !a.seesWork() {
		text = markWithoutFiles(text)
	}
	if !a.forOther() {
		return text
	}
	if rest, ok := strings.CutPrefix(text, markGateApplies); ok {
		return a.voice("", "%s made this gate apply: ") + rest
	}
	if rest, ok := strings.CutPrefix(text, markNoFallback); ok {
		return a.voice("", "no fallback ran, it waits for %s: ") + rest
	}
	if rest, ok := strings.CutPrefix(text, markOnlyYou); ok {
		return a.voice("", "waits only for %s: ") + rest
	}
	switch text {
	case markOnlyYouOpen:
		return a.voice("", "waits for %[1]s: only the approval of %[1]s opens a pull request")
	case markPRRetry:
		return a.voice("", "%s asked to open the pull request again")
	}
	if text == markUnread {
		return a.voice("", "waits for %s: the changed files could not be read")
	}
	if rest, ok := strings.CutSuffix(text, markVoteToYou); ok {
		return rest + a.voice("", "The card went to %s.")
	}
	if text == markReverted {
		return a.voice("", "reverted by %s")
	}
	return text
}

// cardAsk is the question of the card. A card taken by hand names who took it; a record from before HandBy keeps the old words.
func (a *app) cardAsk(ws string, c Card) string {
	if c.Ask != askByHand || c.HandBy == "" || c.HandBy == a.myAddress() {
		return c.Ask
	}
	return a.whoDid(ws, c.HandBy) + " took this card by hand and moves it when it is done."
}

func (a *app) askWords(ws string, c Card, ask string) string {
	if ask == askByHand && c.HandBy != "" {
		return a.cardAsk(ws, c)
	}
	if a.forOther() && lowerFirst(ask) == askToStart {
		return a.voice("", "%s starts the work on this card")
	}
	before, after, _ := strings.Cut(askYourStep, "%s")
	if a.forOther() && (ask == askByHand || strings.HasPrefix(lowerFirst(ask), before) && strings.HasSuffix(ask, after)) {
		return a.voice("", "%s works on this step by hand")
	}
	return ask
}

func (a *app) whom() string { return a.waiter().name() }

func (a *app) whose() string {
	if a.forOther() {
		return a.whom() + "’s"
	}
	return "your"
}

func (a *app) noAnswer() string {
	if a.forOther() {
		return a.whom() + " does not answer"
	}
	return "you do not answer"
}

func (a *app) pickWords() string {
	if a.watches() {
		return "Open a card from the queue."
	}
	return "Open a card from the queue to decide it."
}

func (w waiter) name() string { return string(w) }
