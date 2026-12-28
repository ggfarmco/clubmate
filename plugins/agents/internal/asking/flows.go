package asking

import (
	"errors"
	"sync"
)

var ErrStale = errors.New("this request is not on the screen any more")

type FlowID struct{ Workspace, Client string }
type Flows struct {
	busy  sync.Map
	reads reads
}

// Claim only spans the call. The owner of the request checks its durable state.
func (f *Flows) Claim(workspace, step string) (func(), bool) {
	key := ReadKey{Workspace: workspace, Step: step}
	if _, busy := f.busy.LoadOrStore(key, true); busy {
		return nil, false
	}
	return func() { f.busy.Delete(key) }, true
}
