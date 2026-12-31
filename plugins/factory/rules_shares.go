package main

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

const whyOtherMac = "Another Mac ran this board. Switch the board on, then try this card again."

// oldShare is what Clubmate kept about a board on a team server. Now it says only which Mac ran the board.
type oldShare struct {
	Identity   string `json:"identity"`
	StopReason string `json:"stopReason"`
	Forgotten  bool   `json:"forgotten"`
}

func (s oldShare) ranHere(machine, stateDir, board string) bool {
	sum := sha256.Sum256([]byte(machine + "\n" + stateDir + "\n" + board))
	return machine != "" && s.StopReason == "" && !s.Forgotten && s.Identity == hex.EncodeToString(sum[:])
}

func (b *Board) switchOff() {
	b.Live, b.Automation.On = false, false
	if b.Pending != nil {
		b.Pending.Automation.On = false
	}
}

// rest leaves nothing on the card that goes on without a person. It gives the open requests that changed.
func (c *Card) rest(b Board, requests []Request) (changed []Request) {
	if closed(c.State) {
		return nil
	}
	if k := c.atWork(); k != nil {
		if k == c.ballot {
			k.Outcome = outcomeUser
		}
		k.stop()
	}
	for _, r := range requests {
		if r.Card != c.ID || r.Verdict != nil || isHuman(r.To) && r.Fallback == nil {
			continue
		}
		r.Fallback, r.Deadline, r.WaitsForLimit, r.LimitBack, r.Paused, r.PausedLeft = nil, nil, false, nil, false, 0
		if !isHuman(r.To) {
			r.To, r.DeciderRun, r.Ran = userLocal, "", ""
			if r.Kind == requestGate {
				r.To, r.Run = humanDecider(b, *c, r.Step), ""
			}
		}
		if r.Kind == requestGate {
			r.NoFallback = noFallbackFailed
			if c.Step == r.Step && c.State == stateWorking {
				c.State = stateWaitsForApproval
			}
		}
		changed = append(changed, r)
	}
	switch {
	case c.Landing != nil && (c.Landing.Asked || c.Landing.Go) && slices.Contains([]string{stateQueued, stateWorking, stateWaitsForLimit}, c.State):
		c.State, c.Why, c.Landing.Asked = stateBlocked, whyOtherMac, false
	case c.State == stateWorking, c.State == stateCouncil:
		c.State = stateQueued
	}
	return changed
}
