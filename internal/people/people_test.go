package people

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

type desk struct {
	*People
	t    *testing.T
	db   *kv.Store
	path string
	n    int
	at   time.Time
}

func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func newDesk(t *testing.T) *desk {
	d := &desk{t: t, path: filepath.Join(t.TempDir(), "plugins.db"), at: time.Now().UTC()}
	d.open()
	require.NoError(t, d.db.Update(t.Context(), func(tx *kv.Tx) error {
		if err := tx.Put(namespace, machine, contract.MachineBinding{Computer: "computer", Generation: "machine"}); err != nil {
			return err
		}
		return Import(tx, "computer", nil)
	}))
	return d
}

func (d *desk) open() {
	db, err := kv.Open(d.path)
	require.NoError(d.t, err)
	d.t.Cleanup(func() { db.Close() })
	d.db, d.People = db, New(db)
	d.now = func() time.Time { return d.at }
}

func (d *desk) restart() {
	require.NoError(d.t, d.db.Close())
	d.open()
}

func (d *desk) act(by string) Act { d.n++; return Act{Person: by, Operation: fmt.Sprint("op", d.n)} }

func access(ws, preset string) contract.Grant {
	for _, p := range contract.Presets() {
		if p.Name == preset {
			return contract.Grant{Workspace: ws, Preset: preset, Rights: p.Rights, Boards: contract.Boards{All: p.Board}}
		}
	}
	return contract.Grant{Workspace: ws}
}

func join(device, op string) contract.JoinRequest {
	return contract.JoinRequest{Operation: op, Device: device, DeviceName: device, PublicKey: bytes.Repeat([]byte{device[0]}, 32), TokenHash: hash("t" + device), TicketHash: hash("k" + device)}
}

// ask invites a person and lets their device use the invitation.
func (d *desk) ask(by, id, handle string, g contract.Grant, device string) (contract.WaitingRequest, error) {
	d.n++
	code := hash(fmt.Sprint("code", d.n))
	if _, err := d.Invite(d.t.Context(), d.act(by), contract.Invite{For: contract.Person{ID: id, Name: handle, Handle: handle}, Access: g, CodeHash: code}); err != nil {
		return contract.WaitingRequest{}, err
	}
	r, err := d.Join(d.t.Context(), code, join(device, fmt.Sprint("join", d.n)))
	if err != nil {
		return contract.WaitingRequest{}, err
	}
	open, err := d.Pending(d.t.Context(), contract.PersonOwner, g.Workspace)
	require.NoError(d.t, err)
	for _, w := range open.Requests {
		if w.Request.ID == r.Request.ID {
			return w, nil
		}
	}
	return contract.WaitingRequest{}, fmt.Errorf("the request is not shown")
}

func verdict(w contract.WaitingRequest) Verdict {
	return Verdict{Request: w.Request.ID, Allow: true, Seen: w.Seen, Computer: "computer", Generation: "machine"}
}

func (d *desk) enter(by, id, handle string, g contract.Grant, device string) (contract.JoinAnswer, error) {
	w, err := d.ask(by, id, handle, g, device)
	if err != nil {
		return contract.JoinAnswer{}, err
	}
	return d.Answer(d.t.Context(), d.act(by), verdict(w))
}

func (d *desk) mustEnter(id, handle string, g contract.Grant, device string) contract.JoinAnswer {
	a, err := d.enter(contract.PersonOwner, id, handle, g, device)
	require.NoError(d.t, err)
	return a
}

func reason(err error) string {
	r, _ := err.(Refusal)
	return r.Reason
}

func TestAccessSurvivesRestartAndEndsWhereItWasTaken(t *testing.T) {
	d, ctx, owner := newDesk(t), t.Context(), contract.PersonOwner
	first := d.mustEnter("", "vasya", access("a", contract.PresetDeveloper), "phone")
	id := first.Person.ID
	second := d.mustEnter(id, "", access("b", contract.PresetObserver), "phone")
	require.Equal(t, first.Device, second.Device, "a known device gets access and keeps its token")
	waits, err := d.ask(owner, id, "", access("b", ""), "tablet")
	require.NoError(t, err)
	_, err = d.Set(ctx, d.act(owner), contract.Person{ID: id, Name: "Renamed", Handle: "vasya", Rev: first.Person.Rev})
	require.NoError(t, err, "a page sends no state")
	before := d.Grants(id)
	d.restart()
	require.ElementsMatch(t, before, d.Grants(id))

	taken := Act{Person: owner, Operation: "take-b"}
	out, err := d.Withdraw(ctx, taken, id, "b")
	require.NoError(t, err)
	require.Equal(t, contract.AccessTaken{Workspaces: []string{"b"}}, out)
	_, err = d.Answer(ctx, d.act(owner), verdict(waits))
	require.Equal(t, contract.ReasonAnswered, reason(err), "a request that waited there is closed")
	require.Equal(t, []contract.Grant{first.Access}, d.Grants(id))

	back, err := d.Grant(ctx, d.act(owner), contract.Grant{Person: id, Workspace: "b"}, nil)
	require.NoError(t, err)
	require.Greater(t, back.Rev, second.Access.Rev)
	d.restart()
	again, err := d.Withdraw(ctx, taken, id, "b")
	require.NoError(t, err)
	require.Equal(t, out, again)
	require.Len(t, d.Grants(id), 2, "a repeat of the old removal does not take the new access")

	out, err = d.Withdraw(ctx, d.act(owner), id, "")
	require.NoError(t, err)
	require.True(t, out.Removed)
	require.Equal(t, []string{"phone"}, out.Devices)
	d.restart()
	require.Empty(t, d.Grants(id))
	require.False(t, d.Others())
	list, err := d.List(ctx, "a")
	require.NoError(t, err)
	require.Len(t, list.People, 1)
	require.True(t, list.People[0].Gone)
}

func TestAnAdminCannotTakeMoreThanTheyHave(t *testing.T) {
	d, ctx := newDesk(t), t.Context()
	boss := access("a", contract.PresetParticipant)
	boss.Rights = []string{contract.RightAdmin}
	boss.Boards.Of = map[string][]string{"secret": {}}
	admin := d.mustEnter("", "admin", boss, "admin").Person.ID
	other := d.mustEnter("", "other", boss, "other")
	plain := d.mustEnter("", "plain", access("a", contract.PresetObserver), "plain")
	wide := d.mustEnter("", "wide", access("a", contract.PresetObserver), "wide").Person.ID
	d.mustEnter(wide, "", access("b", contract.PresetDeveloper), "wide")

	grant := func(who contract.JoinAnswer, edit func(*contract.Grant)) error {
		g := who.Access
		edit(&g)
		_, err := d.Grant(ctx, d.act(admin), g, nil)
		return err
	}
	watch := []string{contract.RightBoardWatch}
	for name, err := range map[string]error{
		"another admin":    grant(other, func(g *contract.Grant) { g.Rights = nil }),
		"making an admin":  grant(plain, func(g *contract.Grant) { g.Rights = []string{contract.RightAdmin} }),
		"a right not held": grant(plain, func(g *contract.Grant) { g.Rights = []string{contract.RightWorkSee} }),
		"a board kept from the admin": grant(plain, func(g *contract.Grant) {
			g.Boards = contract.Boards{Of: map[string][]string{"secret": append(watch, contract.RightBoardAct)}}
		}),
		"another workspace": grant(plain, func(g *contract.Grant) { g.Workspace, g.Rev = "b", 0 }),
		"themself": func() error {
			_, err := d.Withdraw(ctx, d.act(admin), admin, "a")
			return err
		}(),
		"a person everywhere": func() error {
			_, err := d.Withdraw(ctx, d.act(admin), wide, "")
			return err
		}(),
		"a device that opens another workspace": func() error {
			_, err := d.enter(admin, wide, "", access("a", ""), "x-device")
			return err
		}(),
		"a new device of a person of this workspace alone": func() error {
			_, err := d.enter(admin, plain.Person.ID, "", access("a", ""), "x-device")
			return err
		}(),
		"somebody who is no admin": func() error {
			_, err := d.Withdraw(ctx, d.act(plain.Person.ID), wide, "a")
			return err
		}(),
	} {
		require.Equal(t, ReasonForbidden, reason(err), "%s: %v", name, err)
	}
	require.NoError(t, grant(plain, func(g *contract.Grant) {
		g.Boards = contract.Boards{All: append(watch, contract.RightBoardAct), Of: map[string][]string{"secret": watch}}
	}))
	require.Equal(t, contract.ReasonStale, reason(grant(plain, func(g *contract.Grant) { g.Boards.All = watch })), "the page was old")

	seen, err := d.Pending(ctx, admin, "a")
	require.NoError(t, err)
	for _, p := range seen.People {
		require.Empty(t, p.Elsewhere, "an admin learns of no workspace that is closed to them")
	}

	before := d.Grants(plain.Person.ID)
	words := plain.Person
	words.Handle = "wide"
	next := before[0]
	next.Rights = []string{contract.RightWorkSee}
	_, err = d.Grant(ctx, d.act(contract.PersonOwner), next, &words)
	require.Error(t, err)
	require.Equal(t, before, d.Grants(plain.Person.ID), "words that are refused give no right")
}
