package hub

import (
	"clubmate/pkg/pluginsdk"
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"
)

const dropTimeout = 10 * time.Second

type Grants struct {
	host Host
	mu   sync.Mutex
}

func NewGrants(host Host) *Grants {
	return &Grants{host: host}
}

func PlaceName(ctx context.Context, host Host, workspaceID string) string {
	w, err := host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: across: workspace name:", err)
	}
	return cmp.Or(w.Name, workspaceID)
}

func (g *Grants) List(ctx context.Context) ([]Grant, error) {
	grants := []Grant{}
	if _, err := g.host.StorageGet(ctx, grantsKey, &grants); err != nil {
		return nil, fmt.Errorf("across: read permissions: %w", err)
	}
	return grants, nil
}

func (g *Grants) Allows(ctx context.Context, from, to string) (bool, error) {
	grants, err := g.List(ctx)
	return granted(grants, from, to), err
}

func (g *Grants) Allow(ctx context.Context, grant Grant) error {
	return g.change(ctx, func(grants []Grant) []Grant {
		if granted(grants, grant.From, grant.To) {
			return grants
		}
		return append(grants, grant)
	})
}

func (g *Grants) Revoke(ctx context.Context, args RevokeArgs) error {
	found := false
	err := g.change(ctx, func(grants []Grant) []Grant {
		return slices.DeleteFunc(grants, func(grant Grant) bool {
			match := grant.From == args.From && grant.To == args.To
			found = found || match
			return match
		})
	})
	if err == nil && !found {
		err = errNoGrant
	}
	return err
}

func (g *Grants) DropWorkspace(workspaceID string) {
	ctx, cancel := context.WithTimeout(pluginsdk.Own("drop the grants of a workspace"), dropTimeout)
	defer cancel()
	err := g.change(ctx, func(grants []Grant) []Grant {
		return slices.DeleteFunc(grants, func(grant Grant) bool { return grant.From == workspaceID || grant.To == workspaceID })
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: across: drop permissions:", err)
	}
}

func (g *Grants) change(ctx context.Context, edit func([]Grant) []Grant) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	grants, err := g.List(ctx)
	if err != nil {
		return err
	}
	if err := g.host.StorageSet(ctx, grantsKey, edit(grants)); err != nil {
		return fmt.Errorf("across: store permissions: %w", err)
	}
	return nil
}
