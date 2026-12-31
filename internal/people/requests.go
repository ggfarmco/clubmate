package people

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"slices"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

// Pending gives the people, the open invitations and the waiting requests of a workspace to one who may change them.
func (p *People) Pending(ctx context.Context, by, workspace string) (contract.InviteList, error) {
	open, waiting := []contract.Invite{}, []contract.WaitingRequest{}
	var with []contract.PersonAccess
	var known []contract.Person
	err := p.store.Update(ctx, func(tx *kv.Tx) error {
		f, err := load(tx)
		if err != nil {
			return err
		}
		if err := mayInvite(by, f.grants[by], workspace); err != nil {
			return err
		}
		with, known = f.accessTo(by, workspace)
		invites, requests, err := readInvites(tx)
		if err != nil {
			return err
		}
		for _, i := range invites {
			if i.Access.Workspace != workspace {
				continue
			}
			known, access, err := offered(f, i)
			if err != nil {
				return err
			}
			r := requests[i.ID]
			switch {
			case isOpen(i, p.now()):
				i.For, i.Access, i.CodeHash = known.Person, access, ""
				open = append(open, i)
			case requestOpen(r, p.now()) == nil:
				waiting = append(waiting, contract.WaitingRequest{Request: r, Person: known.Person, Access: access, Seen: seal(r, known.Person, access)})
			}
		}
		return nil
	})
	if err != nil {
		return contract.InviteList{}, err
	}
	slices.SortFunc(open, func(a, b contract.Invite) int { return a.At.Compare(b.At) })
	slices.SortFunc(waiting, func(a, b contract.WaitingRequest) int { return a.Request.At.Compare(b.Request.At) })
	return contract.InviteList{Invites: open, Requests: waiting, People: with, Known: known}, nil
}

// Join uses an invitation for one device. The caller has proved that the device holds the key.
// The same device with the same operation gets its request again; any other finds the invitation used.
func (p *People) Join(ctx context.Context, codeHash string, in contract.JoinRequest) (contract.JoinState, error) {
	if !validRequest(in) {
		return contract.JoinState{}, refuse(ReasonInvalid, "The request of this device is not complete.")
	}
	var out contract.JoinState
	err := p.store.Update(ctx, func(tx *kv.Tx) error {
		i, before, err := inviteOf(tx, codeHash)
		if err != nil {
			return err
		}
		out.Workspace = i.Access.Workspace
		if before.ID != "" && sameJoin(before, in) {
			out.Request = before
			return nil
		}
		now := p.now()
		if err := inviteUsable(i, now); err != nil {
			return err
		}
		if _, err := deviceFree(tx, in, i.For.ID); err != nil {
			return err
		}
		in.ID, in.Invite, in.State, in.At, in.ExpiresAt = "req_"+rand.Text(), i.ID, contract.RequestWaiting, now, now.Add(requestLife)
		i.State = contract.InviteUsed
		if err := tx.Put(active, invitePrefix+i.ID, i); err != nil {
			return err
		}
		out.Request = in
		return tx.Put(active, requestPrefix+in.ID, in)
	})
	if err != nil {
		return contract.JoinState{}, err
	}
	return out, nil
}

// deviceFree checks the device of a request against the bindings: its owner, and that no other device has its hashes.
func deviceFree(tx *kv.Tx, r contract.JoinRequest, person string) (already bool, err error) {
	computer, err := Imported(tx)
	if err != nil {
		return false, err
	}
	if r.Device == computer {
		return false, refuse(contract.RefusedDevice, "This computer cannot join itself.")
	}
	bound, found, err := Binding(tx, r.Device)
	if err != nil {
		return false, err
	}
	if already, err = deviceFits(bound, found, r, person); already || err != nil {
		return already, err
	}
	taken := func(device string, hashes ...string) error {
		if device != r.Device && (slices.Contains(hashes, r.TokenHash) || slices.Contains(hashes, r.TicketHash)) {
			return refuse(contract.RefusedDevice, "Another device has the same secret.")
		}
		return nil
	}
	if err := each(tx, devicePrefix, func(_ string, d contract.DeviceBinding) error { return taken(d.Device, d.TokenHash, d.TicketHash) }); err != nil {
		return false, err
	}
	return false, each(tx, requestPrefix, func(_ string, o contract.JoinRequest) error {
		if o.State != contract.RequestWaiting {
			return nil
		}
		return taken(o.Device, o.TokenHash, o.TicketHash)
	})
}

// Status tells the device with this key how its request stands, and which pairing it has after an Allow.
// Another key learns no more than of a request that is not there.
func (p *People) Status(ctx context.Context, id string, key []byte) (contract.JoinState, error) {
	var out contract.JoinState
	err := p.store.Update(ctx, func(tx *kv.Tx) error {
		r, i, err := requestOf(tx, id)
		if err != nil {
			return err
		}
		if !bytes.Equal(r.PublicKey, key) {
			return errNoRequest
		}
		out = contract.JoinState{Request: r, Workspace: i.Access.Workspace}
		switch r.State {
		case contract.RequestWaiting:
			return requestOpen(r, p.now())
		case contract.RequestAllowed:
			d, found, err := Binding(tx, r.Device)
			if errors.Is(err, ErrBinding) || err == nil && (!found || !sameSecrets(d, r)) {
				return refuse(contract.RefusedRevoked, "The access of this device was taken back.")
			}
			out.Device = &d
			return err
		}
		return nil
	})
	if err != nil {
		return contract.JoinState{}, err
	}
	return out, nil
}

// RequestWorkspace names the workspace that a request wants to open.
func (p *People) RequestWorkspace(ctx context.Context, id string) (string, error) {
	var out string
	err := p.store.Update(ctx, func(tx *kv.Tx) error {
		_, i, err := requestOf(tx, id)
		out = i.Access.Workspace
		return err
	})
	return out, err
}

func requestOf(tx *kv.Tx, id string) (r contract.JoinRequest, i contract.Invite, err error) {
	if !validID(id) {
		return r, i, errNoRequest
	}
	if found, err := tx.Read(active, requestPrefix+id, &r); err != nil {
		return r, i, err
	} else if !found {
		return r, i, errNoRequest
	}
	found, err := tx.Read(active, invitePrefix+r.Invite, &i)
	if err == nil && !found {
		err = errRecord
	}
	return r, i, err
}

// Verdict answers a request to join. Computer and Generation name the proved computer, as in the binding of an own device.
type Verdict struct {
	Request    string
	Allow      bool
	Seen       string
	Computer   string
	Generation string
}

// Answer lets a device in or refuses it. The person, the access, the binding and the answer are one transaction.
func (p *People) Answer(ctx context.Context, act Act, v Verdict) (contract.JoinAnswer, error) {
	return change(ctx, p, act, "answer", v, func(w *work) (contract.JoinAnswer, error) {
		var out contract.JoinAnswer
		r, i, err := requestOf(w.tx, v.Request)
		if err != nil {
			return out, err
		}
		if err := mayInvite(w.by, w.grants[w.by], i.Access.Workspace); err != nil {
			return out, err
		}
		if r.State != contract.RequestWaiting {
			return out, requestOpen(r, w.now)
		}
		if v.Allow {
			out, err = w.admit(v, r, i)
		} else {
			r.State = contract.RequestRefused
			out.Request = r
		}
		if err != nil {
			return out, err
		}
		return out, w.tx.Put(active, requestPrefix+r.ID, out.Request)
	})
}

func (w *work) admit(v Verdict, r contract.JoinRequest, i contract.Invite) (contract.JoinAnswer, error) {
	var out contract.JoinAnswer
	if err := machineMatches(w.tx, v.Computer, v.Generation); err != nil {
		return out, err
	}
	if err := requestOpen(r, w.now); err != nil {
		return out, err
	}
	who, access, err := offered(w.facts, i)
	if err != nil {
		return out, err
	}
	if seal(r, who.Person, access) != v.Seen {
		return out, errStale
	}
	already, err := deviceFree(w.tx, r, who.ID)
	if err != nil {
		return out, err
	}
	theirs := w.grants[who.ID]
	now, has := Access(theirs, who.ID, access.Workspace)
	if err := mayChange(w.by, w.grants[w.by], now, access); err != nil {
		return out, err
	}
	if !already {
		if err := mayAddDevice(w.by, who); err != nil {
			return out, err
		}
	}
	if who.State != contract.PersonActive {
		if err := handleFree(w.people, who.ID, who.Handle); err != nil {
			return out, err
		}
		if who.ID == "" {
			who.ID = "prs_" + rand.Text()
		}
		who.State = contract.PersonActive
		if who, err = w.putPerson(who); err != nil {
			return out, err
		}
	}
	if !has {
		access.Person, access.Rev = who.ID, 0
		if access, err = w.give(who, access); err != nil {
			return out, err
		}
	}
	d := contract.DeviceBinding{Device: r.Device, Person: who.ID, Generation: rand.Text(), PublicKey: r.PublicKey, TokenHash: r.TokenHash, TicketHash: r.TicketHash, Operation: r.Operation, Invitation: i.ID}
	if already {
		if d, _, err = Binding(w.tx, r.Device); err != nil {
			return out, err
		}
	} else if err := w.tx.Put(active, devicePrefix+d.Device, d); err != nil {
		return out, err
	}
	r.State = contract.RequestAllowed
	return contract.JoinAnswer{Request: r, Person: w.people[who.ID].Person, Access: access, Device: &d}, nil
}
