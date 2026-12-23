package main

import (
	"fmt"
	"strings"
)

const plainYou = "you"

type waiter string

func isHuman(addr Address) bool {
	return isUserAddress(addr) || strings.HasPrefix(string(addr), addrPerson+":")
}

func (a *app) watches() bool { return a.guest != nil }

func (a *app) forOther() bool { return a.guest != nil && !a.guest.mine() }

func (a *app) waiter() waiter {
	if a.forOther() {
		return waiter(a.guest.owner.Name)
	}
	return plainYou
}

func (a *app) voice(you, named string) string {
	if a.forOther() {
		return fmt.Sprintf(named, a.guest.owner.Name)
	}
	return you
}

func (a *app) alert(tone string) string {
	if a.watches() {
		return ""
	}
	return tone
}

func (a *app) isOwner(addr Address) bool {
	if a.forOther() {
		return addr == Address(addrPerson+":"+a.guest.owner.ID)
	}
	return addr == userLocal
}

func (a *app) markWords(text string) string {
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
	if text == markUnread {
		return a.voice("", "waits for %s: the changed files could not be read")
	}
	if text == markReverted {
		return a.voice("", "reverted by %s")
	}
	return text
}

func (a *app) askWords(ask string) string {
	before, after, _ := strings.Cut(askYourStep, "%s")
	if a.forOther() && (ask == askByHand || strings.HasPrefix(ask, before) && strings.HasSuffix(ask, after)) {
		return a.voice("", "%s works on this step by hand")
	}
	return ask
}

func (a *app) whom() string { return a.waiter().name() }

func (a *app) whose() string { return a.voice("your", "%s’s") }

func (a *app) noAnswer() string { return a.voice("you don't answer", "%s does not answer") }

func (a *app) pickWords() string {
	if a.watches() {
		return "Open a card from the queue."
	}
	return "Open a card from the queue to decide it."
}

func (w waiter) name() string { return string(w) }
