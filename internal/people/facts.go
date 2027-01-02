package people

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

const (
	personPrefix  = "person."
	grantPrefix   = "grant."
	invitePrefix  = "invite."
	requestPrefix = "request."
	actPrefix     = "act."
	revKey        = "rev"

	actLife = 9 * 24 * time.Hour

	// stayRows are the rows that outlive "Set up as a new computer". Without a binding they let nobody in.
	stayRows = `(plugin='` + active + `' AND (key GLOB '` + personPrefix + `*' OR key GLOB '` + grantPrefix + `*' OR key='` + revKey + `'))`
)

var (
	errNoPerson = refuse(contract.ReasonGone, "This person is not known here.")
	errStale    = refuse(contract.ReasonStale, "This was changed in the meantime. Look at it again.")

	errNoRequest = refuse(contract.ReasonGone, "This request is not here any more.")

	errRecord = errors.New("a record of the people here cannot be read")
)

// record is a person with the workspaces where they had access and lost it.
type record struct {
	contract.Person
	Left []string `json:"left,omitempty"`
}

// facts are the people and their access. A stored one is never changed: a change makes the next one.
type facts struct {
	people map[string]record
	grants map[string][]contract.Grant
}

func load(tx *kv.Tx) (*facts, error) {
	f := &facts{people: map[string]record{}, grants: map[string][]contract.Grant{}}
	err := each(tx, personPrefix, func(key string, r record) error {
		if key != r.ID || r.ID == contract.PersonOwner {
			return errRecord
		}
		f.people[r.ID] = r
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = each(tx, grantPrefix, func(key string, g contract.Grant) error {
		if key != g.Person+"."+g.Workspace || f.people[g.Person].State != contract.PersonActive {
			return errRecord
		}
		f.grants[g.Person] = append(f.grants[g.Person], g)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return f, nil
}

func each[T any](tx *kv.Tx, prefix string, visit func(key string, v T) error) error {
	return tx.Each(active, prefix+"*", func(k string, raw json.RawMessage) error {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return fmt.Errorf("%w: %w", errRecord, err)
		}
		return visit(strings.TrimPrefix(k, prefix), v)
	})
}

func (p *People) reload(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.facts.Load() != nil {
		return nil
	}
	var f *facts
	err := p.store.Update(ctx, func(tx *kv.Tx) (err error) {
		f, err = load(tx)
		return err
	})
	if err != nil {
		return fmt.Errorf("read the people of this computer: %w", err)
	}
	p.facts.Store(f)
	return nil
}

// Act is who changes something, and the name of the change.
type Act struct {
	Person    string
	Operation string
}

type actReceipt struct {
	Does    string          `json:"does"`
	Request json.RawMessage `json:"request"`
	Result  json.RawMessage `json:"result"`
	At      time.Time       `json:"at"`
}

// work is one transaction. Its facts follow each write.
type work struct {
	*facts
	tx  *kv.Tx
	by  string
	now time.Time
}

// change is the only way to write people and access. The facts in memory are replaced after the commit, so a failed write leaves them.
// A repeat of the act gives the result of the first time and changes nothing.
func change[T any](ctx context.Context, p *People, act Act, does string, request any, apply func(*work) (T, error)) (T, error) {
	var out, none T
	if act.Person == "" || !validID(act.Operation) {
		return none, refuse(ReasonInvalid, "A change needs a person and an operation id.")
	}
	asked, err := json.Marshal(request)
	if err != nil {
		return none, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var next *facts
	err = p.store.Update(ctx, func(tx *kv.Tx) error {
		w := &work{tx: tx, by: act.Person, now: p.now()}
		var err error
		if w.facts, err = load(tx); err != nil {
			return err
		}
		next = w.facts
		key := actPrefix + act.Person + "." + act.Operation
		var old actReceipt
		if found, err := tx.Read(active, key, &old); err != nil {
			return err
		} else if found {
			if old.Does != does || string(old.Request) != string(asked) {
				return refuse(contract.ReasonRepeat, "This operation id was used for another change.")
			}
			return json.Unmarshal(old.Result, &out)
		}
		if out, err = apply(w); err != nil {
			return err
		}
		result, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if err := tidy(tx, w.now); err != nil {
			return err
		}
		return tx.Put(active, key, actReceipt{Does: does, Request: asked, Result: result, At: w.now})
	})
	if err != nil {
		return none, err
	}
	p.facts.Store(next)
	return out, nil
}

func tidy(tx *kv.Tx, now time.Time) error {
	var old []string
	err := errors.Join(
		each(tx, actPrefix, func(key string, r actReceipt) error {
			if now.Sub(r.At) > actLife {
				old = append(old, actPrefix+key)
			}
			return nil
		}),
		each(tx, invitePrefix, func(key string, i contract.Invite) error {
			if now.Sub(i.ExpiresAt) > endedLife {
				old = append(old, invitePrefix+key)
			}
			return nil
		}),
		each(tx, requestPrefix, func(key string, r contract.JoinRequest) error {
			if now.Sub(r.ExpiresAt) > endedLife {
				old = append(old, requestPrefix+key)
			}
			return nil
		}))
	if err != nil {
		return err
	}
	for _, key := range old {
		if err := drop(tx, key); err != nil {
			return err
		}
	}
	return nil
}

func drop(tx *kv.Tx, key string) error {
	_, err := tx.Exec("DELETE FROM kv WHERE plugin=? AND key=?", active, key)
	return err
}

// rev only grows, also after a person was removed, so access that comes back never has the number of the old one.
func (w *work) rev() (int64, error) {
	var n int64
	if _, err := w.tx.Read(active, revKey, &n); err != nil {
		return 0, err
	}
	n++
	return n, w.tx.Put(active, revKey, n)
}

func (w *work) putPerson(r record) (record, error) {
	var err error
	if r.Rev, err = w.rev(); err != nil {
		return r, err
	}
	w.people[r.ID] = r
	return r, w.tx.Put(active, personPrefix+r.ID, r)
}

// putGrant writes an access. A new one joins with its Rev, so a person who left and came back has another number.
func (w *work) putGrant(g contract.Grant, joins bool) (contract.Grant, error) {
	var err error
	if g.Rev, err = w.rev(); err != nil {
		return g, err
	}
	if joins {
		g.Joined = g.Rev
	}
	w.grants[g.Person] = append(w.without(g.Person, g.Workspace), g)
	return g, w.tx.Put(active, grantPrefix+g.Person+"."+g.Workspace, g)
}

func (w *work) without(person, workspace string) []contract.Grant {
	return slices.DeleteFunc(slices.Clone(w.grants[person]), func(g contract.Grant) bool { return g.Workspace == workspace })
}

func (w *work) dropGrant(g contract.Grant) error {
	w.grants[g.Person] = w.without(g.Person, g.Workspace)
	return drop(w.tx, grantPrefix+g.Person+"."+g.Workspace)
}

func (w *work) invites() (map[string]contract.Invite, map[string]contract.JoinRequest, error) {
	return readInvites(w.tx)
}

// readInvites gives the invitations by id and the requests by the id of their invitation.
func readInvites(tx *kv.Tx) (map[string]contract.Invite, map[string]contract.JoinRequest, error) {
	invites, requests := map[string]contract.Invite{}, map[string]contract.JoinRequest{}
	err := errors.Join(
		each(tx, invitePrefix, func(_ string, i contract.Invite) error { invites[i.ID] = i; return nil }),
		each(tx, requestPrefix, func(_ string, r contract.JoinRequest) error { requests[r.Invite] = r; return nil }))
	return invites, requests, err
}

func (f *facts) others() bool {
	return slices.ContainsFunc(slices.Collect(maps.Values(f.grants)), func(g []contract.Grant) bool { return len(g) > 0 })
}
