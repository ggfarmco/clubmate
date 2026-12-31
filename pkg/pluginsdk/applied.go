package pluginsdk

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"slices"
	"time"
)

const (
	AppliedStarted = "started"
	AppliedDone    = "done"

	AppliedLife = 9 * 24 * time.Hour

	seenBytes = 8
)

type Applied struct {
	ID    string    `json:"id"`
	State string    `json:"state"`
	At    time.Time `json:"at"`
}

func AppliedState(list []Applied, id string) string {
	i := slices.IndexFunc(list, func(a Applied) bool { return a.ID == id })
	if id == "" || i < 0 {
		return ""
	}
	return list[i].State
}

func StartApplied(list []Applied, id string, now time.Time) []Applied {
	if id == "" || AppliedState(list, id) != "" {
		return list
	}
	return PruneApplied(append(slices.Clone(list), Applied{ID: id, State: AppliedStarted, At: now}), now)
}

func FinishApplied(list []Applied, id string) []Applied {
	out := slices.Clone(list)
	for i := range out {
		if out[i].ID == id {
			out[i].State = AppliedDone
		}
	}
	return out
}

// PruneApplied drops an id only by its age: a client can repeat a change for days, and a value that came back to what it was does not give the repeat away.
func PruneApplied(list []Applied, now time.Time) []Applied {
	return slices.DeleteFunc(slices.Clone(list), func(a Applied) bool { return now.Sub(a.At) > AppliedLife })
}

func Seen(fields ...any) (string, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	body := jsontext.Value(raw)
	if err := body.Canonicalize(); err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:seenBytes]), nil
}
