package people

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"clubmate/pkg/contract"
)

const (
	inviteLife  = 24 * time.Hour
	requestLife = 24 * time.Hour
	endedLife   = 30 * 24 * time.Hour
	openInvites = 20
	maxDevice   = 128
)

func inviteUsable(i contract.Invite, now time.Time) error {
	switch {
	case i.State == contract.InviteRevoked:
		return refuse(contract.RefusedRevoked, "This invitation was taken back.")
	case i.State != contract.InviteOpen:
		return refuse(contract.RefusedUsed, "This invitation was used already.")
	case !now.Before(i.ExpiresAt):
		return refuse(contract.RefusedExpired, "This invitation is too old.")
	}
	return nil
}

func isOpen(i contract.Invite, now time.Time) bool { return inviteUsable(i, now) == nil }

func requestOpen(r contract.JoinRequest, now time.Time) error {
	switch {
	case r.State != contract.RequestWaiting:
		return refuse(contract.ReasonAnswered, "This request was answered already.")
	case !now.Before(r.ExpiresAt):
		return refuse(contract.RefusedExpired, "This request is too old.")
	}
	return nil
}

func validRequest(r contract.JoinRequest) bool {
	return validID(r.Device) && validID(r.Operation) && oneLine(r.DeviceName, maxDevice) && oneLine(r.Model, maxDevice) && len(r.PublicKey) == ed25519.PublicKeySize && digest(r.TokenHash) && digest(r.TicketHash)
}

func sameJoin(a, b contract.JoinRequest) bool {
	return a.Operation == b.Operation && a.Device == b.Device && string(a.PublicKey) == string(b.PublicKey) && a.TokenHash == b.TokenHash && a.TicketHash == b.TicketHash
}

// offered is what an invitation gives now. A person who is known here keeps their profile, and access that they have already stays as it is.
func offered(f *facts, i contract.Invite) (record, contract.Grant, error) {
	if i.For.ID == "" {
		return record{Person: i.For}, i.Access, nil
	}
	r, ok := f.people[i.For.ID]
	if !ok {
		return record{}, contract.Grant{}, errNoPerson
	}
	if g, has := Access(f.grants[r.ID], r.ID, i.Access.Workspace); has {
		return r, g, nil
	}
	i.Access.Person = r.ID
	return r, i.Access, nil
}

// seal is the short print of what a page showed before Allow: the key of the device, the person and the access.
func seal(r contract.JoinRequest, p contract.Person, g contract.Grant) string {
	raw, _ := json.Marshal([]any{r.ID, r.PublicKey, p.ID, p.Name, p.Handle, g.Workspace, g.Rights, g.Boards})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// deviceFits says whether the device of a request may become a device of this person, and whether it is one already.
// A device that is one already keeps its pairing, so it has to come with the key and the secrets of that pairing.
func deviceFits(bound contract.DeviceBinding, found bool, r contract.JoinRequest, person string) (already bool, err error) {
	switch {
	case !found:
		return false, nil
	case person == "":
		return false, refuse(contract.RefusedDevice, "Somebody uses this device here already. Ask for an invitation that is made for that person.")
	case bound.Person != person:
		return false, refuse(contract.RefusedDevice, "This device belongs to somebody else on this computer.")
	case !sameSecrets(bound, r):
		return false, refuse(contract.RefusedDevice, "This device was connected before and lost its keys. Ask to revoke it on the computer, then open the invitation again.")
	}
	return true, nil
}

func sameSecrets(d contract.DeviceBinding, r contract.JoinRequest) bool {
	return string(d.PublicKey) == string(r.PublicKey) && d.TokenHash == r.TokenHash && d.TicketHash == r.TicketHash
}
