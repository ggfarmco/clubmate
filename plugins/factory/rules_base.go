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

	markBranch   = "set the branch: %s → %s"
	whyNoBranch  = "there is no branch %s on this Mac any more"
	whyNotOpened = "Clubmate could not open %s in a folder of its own: %v"
	whyNotLanded = "the card did not land: "
	baseIsFixed  = "invalid_params: The code of this card already started from %s, so it lands there."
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

func setBase(c *Card, b Board, base string) (string, error) {
	if base == c.Base {
		return "", nil
	}
	if c.Branch != "" {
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
	return c.Branch == "" && c.Part == nil && step.ID == analystStep(b).ID && slices.ContainsFunc(b.Steps, func(s Step) bool { return s.Code })
}

func errBaseFixed(c Card, b Board) error {
	return fmt.Errorf(baseIsFixed, landsIn(c, b))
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
