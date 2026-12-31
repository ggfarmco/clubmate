package automation

import (
	"bytes"
	"encoding/json"
	"errors"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

// Work is what a run of an item does and when. Who changes it answers for the runs.
type Work struct {
	Command string
	Args    json.RawMessage
	When    any
}

// Author decides who is the author of an item after a change: the person who changed its work, and else the one it had.
// The empty name is the owner, so an item from before the authors is the owner's. A person without the team key may not
// change the work, because its runs start agents.
func Author(had string, before, after Work, by pluginsdk.Subject, noun string) (string, error) {
	switch {
	case before.same(after):
		return had, nil
	case by.Kind == "":
		return "", nil
	case !by.MayStartAgents():
		return "", errors.New(contract.TeamKeyRefusal("Saving a " + noun))
	case by.Person == contract.PersonOwner:
		return "", nil
	}
	return by.Person, nil
}

func (w Work) same(other Work) bool {
	a, errA := json.Marshal(w.When)
	b, errB := json.Marshal(other.When)
	return errA == nil && errB == nil && w.Command == other.Command && SameJSON(w.Args, other.Args) && bytes.Equal(a, b)
}

// SameJSON compares two JSON values without the order of their keys. No text at all is an empty object.
func SameJSON(a, b json.RawMessage) bool {
	x, okA := canonical(a)
	y, okB := canonical(b)
	return okA && okB && bytes.Equal(x, y)
}

func canonical(raw json.RawMessage) ([]byte, bool) {
	if len(raw) == 0 {
		return []byte("{}"), true
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	out, err := json.Marshal(v)
	return out, err == nil
}
