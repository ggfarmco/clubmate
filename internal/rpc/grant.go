package rpc

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"sync"
	"time"

	"clubmate/pkg/contract"
)

const ticketLife = 10 * time.Second

type grant struct {
	contract.GrantParams
	until time.Time
}

type grants struct {
	mu   sync.Mutex
	open map[string]grant
}

func (g *grants) add(p contract.GrantParams, now time.Time) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open == nil {
		g.open = map[string]grant{}
	}
	maps.DeleteFunc(g.open, func(_ string, old grant) bool { return now.After(old.until) })
	ticket := rand.Text()
	g.open[ticket] = grant{GrantParams: p, until: now.Add(ticketLife)}
	return ticket
}

func (g *grants) take(ticket string) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	got, ok := g.open[ticket]
	delete(g.open, ticket)
	return got, ok && time.Now().Before(got.until)
}

func (s *Server) clientGrant(ctx context.Context, p contract.GrantParams) (contract.GrantResult, error) {
	if err := onlyRemote(ctx, "asks for a ticket"); err != nil {
		return contract.GrantResult{}, err
	}
	if p.Device == s.computer.Get().ID {
		return contract.GrantResult{}, invalidParams("a ticket is for another device")
	}
	known, found, err := s.people.Device(ctx, p.Device)
	if err != nil {
		return contract.GrantResult{}, err
	}
	person := cmp.Or(p.Person, known.Person, s.people.Owner())
	if found && person != known.Person || person != s.people.Owner() {
		return contract.GrantResult{}, fmt.Errorf("%w: the device does not belong to this person", ErrDenied)
	}
	p.Person = person
	return contract.GrantResult{Ticket: s.grants.add(p, time.Now())}, nil
}

func (s *Server) devicePin(ctx context.Context, p contract.DeviceKey) (contract.DeviceKey, error) {
	if err := onlyRemote(ctx, "names the key of a device"); err != nil {
		return contract.DeviceKey{}, err
	}
	key, err := s.people.Pin(ctx, p.Device, p.PublicKey)
	return contract.DeviceKey{Device: p.Device, PublicKey: key}, err
}

func (s *Server) deviceForget(ctx context.Context, p contract.DeviceParams) (empty, error) {
	if err := onlyRemote(ctx, "forgets a device"); err != nil {
		return empty{}, err
	}
	return empty{}, s.people.Remove(ctx, p.Device)
}

func onlyRemote(ctx context.Context, does string) error {
	if CallerFrom(ctx).PluginID != viewerPlugin {
		return fmt.Errorf("%w: only the plugin %s %s", ErrDenied, viewerPlugin, does)
	}
	return nil
}
