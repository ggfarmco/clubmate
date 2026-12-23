package transcript

import (
	"encoding/json"
	"sync"
	"time"
)

type Keeper struct {
	facts sync.Mutex
	words sync.Mutex

	mu    sync.Mutex
	late  *TurnFacts
	asked time.Time
}

func (k *Keeper) HoldFacts() (release func()) {
	k.facts.Lock()
	return k.facts.Unlock
}

func (k *Keeper) HoldWords() (release func()) {
	k.words.Lock()
	return k.words.Unlock
}

func (k *Keeper) Late() *TurnFacts {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.late
}

func (k *Keeper) SetLate(f TurnFacts) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if sameFacts(k.late, &f) {
		return false
	}
	k.late = &f
	return true
}

func (k *Keeper) TurnJudged() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.late != nil {
		k.late = &TurnFacts{Landings: k.late.Landings}
	}
}

func (k *Keeper) Due(now time.Time, every time.Duration) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if now.Sub(k.asked) < every {
		return false
	}
	k.asked = now
	return true
}

func sameFacts(x, y *TurnFacts) bool {
	a, _ := json.Marshal(x)
	b, _ := json.Marshal(y)
	return string(a) == string(b)
}
