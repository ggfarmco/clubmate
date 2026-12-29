package rpc

import (
	"bytes"
	"context"
	"crypto/rand"
	"maps"
	"time"

	"clubmate/internal/kv"
	"clubmate/internal/people"
	"clubmate/pkg/contract"
)

const ticketLife = 10 * time.Second

type grant struct {
	contract.GrantParams
	until time.Time
	pipe  *remotePipe
	key   []byte
}

type grants struct{ open map[string]grant }

func (g *grants) add(v grant) string {
	now := time.Now()
	if g.open == nil {
		g.open = map[string]grant{}
	}
	maps.DeleteFunc(g.open, func(_ string, old grant) bool { return !now.Before(old.until) })
	ticket := rand.Text()
	v.until = now.Add(ticketLife)
	g.open[ticket] = v
	return ticket
}

func (g *grants) take(ticket string) (grant, bool) {
	v, ok := g.open[ticket]
	delete(g.open, ticket)
	return v, ok && time.Now().Before(v.until)
}

// active gives the grant with the person of its device, or refuses it when that person has no access any more.
// A plugin does not decide who the person is. Called under remoteAccess at issue, consumption and approval.
func (s *Server) active(ctx context.Context, g grant) (grant, error) {
	r := s.remote.ready
	if g.pipe != s.remote.pipe || !g.pipe.live() || r.State != contract.AdmissionReady || g.Admission == nil || g.Admission.MachineGeneration != r.Generation || r.Computer != s.computer.Get().ID || g.Device == r.Computer {
		return grant{}, ErrDenied
	}

	err := s.kv.Update(ctx, func(tx *kv.Tx) error {
		d, err := people.Active(tx, r.Computer, g.Device, g.Admission)
		if err != nil || g.Person != "" && d.Person != g.Person || g.key != nil && !bytes.Equal(g.key, d.PublicKey) {
			return ErrDenied
		}
		g.Person = d.Person
		return nil
	})
	if err != nil {
		return grant{}, err
	}
	if !g.pipe.live() || ctx.Err() != nil {
		return grant{}, ErrDenied
	}
	return g, nil
}

// Only remote knows the key verified on this transport. Compare it to
// the current pin before issuing a ticket and again at consumption.
type grantRequest struct {
	contract.GrantParams
	PublicKey []byte `json:"publicKey"`
}

func (s *Server) clientGrant(ctx context.Context, p grantRequest) (contract.GrantResult, error) {
	s.remote.Lock()
	defer s.remote.Unlock()
	if err := s.onlyRemote(ctx, "asks for a ticket", true); err != nil {
		return contract.GrantResult{}, err
	}
	if len(p.PublicKey) == 0 {
		return contract.GrantResult{}, ErrDenied
	}
	g, err := s.active(ctx, grant{GrantParams: p.GrantParams, pipe: s.remote.pipe, key: p.PublicKey})
	if err != nil {
		return contract.GrantResult{}, err
	}

	return contract.GrantResult{Ticket: s.remote.grants.add(g)}, nil
}

func (s *Server) devicePin(ctx context.Context, p contract.DevicePinParams) (contract.DevicePinResult, error) {
	s.remote.Lock()
	defer s.remote.Unlock()
	if err := s.onlyRemote(ctx, "names the key of a device", true); err != nil {
		return contract.DevicePinResult{}, err
	}
	if p.Computer != s.remote.ready.Computer || p.Admission == nil || p.Admission.MachineGeneration != s.remote.ready.Generation {
		return contract.DevicePinResult{}, ErrDenied
	}
	return s.people.Pin(ctx, p)
}

// The old method lacks an operation id for the change. Use AdmissionRevoke.
func (s *Server) deviceForget(context.Context, contract.DeviceParams) (empty, error) {
	return empty{}, ErrDenied
}
