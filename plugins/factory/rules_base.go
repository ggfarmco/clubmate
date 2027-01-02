package main

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

const (
	stuckNoBranch  = "noBranch"
	stuckNotOpened = "notOpened"

	markBranch       = "set the branch: %s → %s"
	whyNoBranch      = "there is no branch %s on this Mac any more"
	whyNotOpened     = "Clubmate could not open %s in a folder of its own: %v"
	whyPartsGone     = "Clubmate no longer builds a card in parts. Try again: one developer builds what is left, in the same branch"
	whyNotLanded     = "the card did not land: "
	baseOfEpic       = "invalid_params: this card is in an epic, and the epic says where its cards land: %s"
	baseOfEpicPlain  = "invalid_params: this card is in an epic, and the epic says where its cards land"
	baseIsFixedPlain = "invalid_params: The code of this card already started from another branch, so it lands there."
	baseIsFixed      = "invalid_params: The code of this card already started from %s, so it lands there."
)

type Stuck struct {
	Kind   string `json:"kind"`
	Branch string `json:"branch"`
	Why    string `json:"why"`
}

func startBase(c Card, b Board) string {
	if c.BaseFixed {
		return c.Base
	}
	return cmp.Or(c.Base, b.Base)
}

func landsIn(c Card, b Board) string {
	return cmp.Or(startBase(c, b), defaultBase)
}

func ownTarget(c Card, b Board) bool {
	return landsIn(c, b) != baseOf(b)
}

func baseOf(b Board) string {
	return cmp.Or(b.Base, defaultBase)
}

func takeBranch(c *Card, b Board, name string) {
	c.Branch, c.Base, c.BaseFixed = name, startBase(*c, b), true
}

// baseSettled says that the branch where the card lands can not change any more: its code started from it, or its epic says it.
func (c Card) baseSettled() bool { return c.InEpic != nil || c.Branch != "" }

func setBase(c *Card, b Board, base string) (string, error) {
	if base == c.Base {
		return "", nil
	}
	switch {
	case !c.baseSettled():
	case c.InEpic != nil:
		return "", elsewhere{text: fmt.Sprintf(baseOfEpic, landsIn(*c, b)), plain: baseOfEpicPlain}
	default:
		return "", errBaseFixed(*c, b)
	}
	from := landsIn(*c, b)
	c.Base = base
	to := landsIn(*c, b)
	if from == to {
		return "", nil
	}
	unstick(c, b)
	return fmt.Sprintf(markBranch, from, to), nil
}

func mayNameBase(c Card, b Board, step Step) bool {
	return !c.baseSettled() && step.ID == analystStep(b).ID && slices.ContainsFunc(b.Steps, func(s Step) bool { return s.Code })
}

func errBaseFixed(c Card, b Board) error {
	return elsewhere{text: fmt.Sprintf(baseIsFixed, landsIn(c, b)), plain: baseIsFixedPlain}
}

func unstick(c *Card, b Board) bool {
	s, ok := stuckOf(*c)
	if !ok || c.Branch != "" || s.Branch == startBase(*c, b) {
		return false
	}
	c.State, c.Why = stateQueued, ""
	return true
}

func stuckOf(c Card) (Stuck, bool) {
	if c.Stuck == nil || c.State != stateBlocked || c.Stuck.Why != c.Why {
		return Stuck{}, false
	}
	return *c.Stuck, true
}

func opensNot(err error) bool {
	_, ok := errors.AsType[notOpened](err)
	return ok
}

func stuckKind(err error) string {
	if errors.Is(err, errBaseGone) {
		return stuckNoBranch
	}
	return stuckNotOpened
}

func (c *Card) stick(kind, branch, why string) {
	c.Stuck = &Stuck{Kind: kind, Branch: branch, Why: why}
}
