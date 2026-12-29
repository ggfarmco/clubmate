package people

import (
	"context"
	"crypto/rand"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

// Invite makes an invitation to one workspace. In has the person, the access and the hash of the code; the code itself is never stored.
// The caller has checked that the workspace is there and is not Home.
func (p *People) Invite(ctx context.Context, act Act, in contract.Invite) (contract.Invite, error) {
	return change(ctx, p, act, "invite", in, func(w *work) (contract.Invite, error) {
		if !digest(in.CodeHash) {
			return in, refuse(ReasonInvalid, "An invitation needs the hash of its code.")
		}
		access, err := cleanGrant(in.Access)
		if err != nil {
			return in, err
		}
		person := contract.Person{ID: in.For.ID}
		if person.ID == "" {
			if person, err = cleanPerson(in.For); err != nil {
				return in, err
			}
			if err := handleFree(w.people, "", person.Handle); err != nil {
				return in, err
			}
			person.State, person.Rev = "", 0
		}
		access.Person, access.Rev = person.ID, 0
		i := contract.Invite{ID: "inv_" + rand.Text(), For: person, Access: access, CodeHash: in.CodeHash, State: contract.InviteOpen, By: w.by, At: w.now, ExpiresAt: w.now.Add(inviteLife)}
		known, gives, err := offered(w.facts, i)
		if err != nil {
			return in, err
		}
		if known.State != contract.PersonActive {
			if err := handleFree(w.people, known.ID, known.Handle); err != nil {
				return in, err
			}
		}
		i.For, i.Access = known.Person, gives
		now, has := Access(w.grants[known.ID], known.ID, access.Workspace)
		if err := mayChange(w.by, w.grants[w.by], now, gives); err != nil {
			return in, err
		}
		// Somebody with access here, or with no device left, can use the invitation only for a new device.
		if has || known.State != contract.PersonActive {
			if err := mayAddDevice(w.by, known); err != nil {
				return in, err
			}
		}
		all, _, err := w.invites()
		if err != nil {
			return in, err
		}
		open := 0
		for _, other := range all {
			if other.CodeHash == i.CodeHash {
				return in, refuse(ReasonInvalid, "The code of an invitation is used once.")
			}
			if other.Access.Workspace == access.Workspace && isOpen(other, w.now) {
				open++
			}
		}
		if open >= openInvites {
			return in, refuse(ReasonLimit, "This workspace has %d open invitations. Take one back first.", openInvites)
		}
		return i, w.putInvite(i)
	})
}

// RevokeInvite takes back an invitation that is open, or whose request still waits.
func (p *People) RevokeInvite(ctx context.Context, act Act, id string) (contract.Invite, error) {
	return change(ctx, p, act, "revoke", id, func(w *work) (contract.Invite, error) {
		invites, requests, err := w.invites()
		if err != nil {
			return contract.Invite{}, err
		}
		i, ok := invites[id]
		if !ok {
			return i, refuse(contract.ReasonGone, "This invitation is not here any more.")
		}
		if err := mayInvite(w.by, w.grants[w.by], i.Access.Workspace); err != nil {
			return i, err
		}
		if i.State == contract.InviteRevoked {
			return i, nil
		}
		ended, err := w.end(i, requests[id])
		if err == nil && !ended {
			err = refuse(contract.RefusedUsed, "This invitation was used already.")
		}
		i.State = contract.InviteRevoked
		return i, err
	})
}

// Look tells the device that has the code what the invitation gives. It does not use the invitation.
// From stays empty for the owner, whose name is not kept here.
func (p *People) Look(ctx context.Context, codeHash string) (contract.InviteShown, error) {
	var out contract.InviteShown
	err := p.store.Update(ctx, func(tx *kv.Tx) error {
		i, _, err := inviteOf(tx, codeHash)
		if err != nil {
			return err
		}
		if err := inviteUsable(i, p.now()); err != nil {
			return err
		}
		f, err := load(tx)
		if err != nil {
			return err
		}
		r, access, err := offered(f, i)
		if err != nil {
			return err
		}
		out = contract.InviteShown{From: f.people[i.By].Name, For: r.Person, Workspace: access.Workspace, Access: access, ExpiresAt: i.ExpiresAt}
		return nil
	})
	if err != nil {
		return contract.InviteShown{}, err
	}
	return out, nil
}

// inviteOf finds the invitation of a code and the request that used it, if there is one.
func inviteOf(tx *kv.Tx, codeHash string) (contract.Invite, contract.JoinRequest, error) {
	invites, requests, err := readInvites(tx)
	if err != nil {
		return contract.Invite{}, contract.JoinRequest{}, err
	}
	for _, i := range invites {
		if codeHash != "" && i.CodeHash == codeHash {
			return i, requests[i.ID], nil
		}
	}
	return contract.Invite{}, contract.JoinRequest{}, refuse(contract.RefusedCode, "The code of this invitation is not right.")
}

func (w *work) putInvite(i contract.Invite) error {
	return w.tx.Put(active, invitePrefix+i.ID, i)
}

// end closes an invitation that can still let somebody in, with the request that waits on it.
func (w *work) end(i contract.Invite, r contract.JoinRequest) (bool, error) {
	waits := r.State == contract.RequestWaiting
	if i.State != contract.InviteOpen && !waits {
		return false, nil
	}
	if waits {
		r.State = contract.RequestRefused
		if err := w.tx.Put(active, requestPrefix+r.ID, r); err != nil {
			return false, err
		}
	}
	i.State = contract.InviteRevoked
	return true, w.putInvite(i)
}

func (w *work) closeInvites(which func(contract.Invite) bool) error {
	invites, requests, err := w.invites()
	if err != nil {
		return err
	}
	for _, i := range invites {
		if !which(i) {
			continue
		}
		if _, err := w.end(i, requests[i.ID]); err != nil {
			return err
		}
	}
	return nil
}
