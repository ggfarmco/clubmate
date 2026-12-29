package rpc

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
	pubsdui "clubmate/pkg/sdui"
)

type recheckKey struct{ plugin, workspace string }

// rechecks runs one pass at a time for a plugin and a workspace. A call during a pass asks for one more.
type rechecks struct {
	begun atomic.Int64

	mu    sync.Mutex
	again map[recheckKey]bool
}

func (r *rechecks) run(key recheckKey, pass func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.begun.Add(1)
	if r.again == nil {
		r.again = map[recheckKey]bool{}
	}
	if _, running := r.again[key]; running {
		r.again[key] = true
		return
	}
	r.again[key] = false
	go func() {
		for more := true; more; more = r.next(key) {
			pass()
		}
	}()
}

func (r *rechecks) next(key recheckKey) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.again[key] {
		r.again[key] = false
		return true
	}
	delete(r.again, key)
	return false
}

// accessRecheck answers before the pass: it asks the Factory for boards, and the Factory may hold a lock while it calls this.
func (s *Server) accessRecheck(ctx context.Context, p contract.RecheckParams) (empty, error) {
	if err := onlyPlugins(ctx, "asks to look again at its open screens"); err != nil {
		return empty{}, err
	}
	if err := requireID(workspacePrefix, p.Workspace); err != nil {
		return empty{}, err
	}
	u, err := s.uiState()
	if err != nil {
		return empty{}, err
	}
	key := recheckKey{plugin: CallerFrom(ctx).PluginID, workspace: p.Workspace}
	s.rechecks.run(key, func() { s.recheck(u, key) })
	return empty{}, nil
}

func (s *Server) recheck(u *uiState, key recheckKey) {
	s.eachApp(func(_ *jsonrpc2.Conn, l *line) {
		if l.who().Person == contract.PersonOwner {
			return
		}
		for sid, shown := range l.subs.screens() {
			if shown.sub.Plugin() == key.plugin && shown.at.Workspace == key.workspace {
				_, _ = s.stillShown(context.Background(), u, l, sid, shown)
			}
		}
	})
}

// shown gives an open screen to a call about it, and closes the one that the person may see no more.
func (s *Server) shown(ctx context.Context, u *uiState, sid string) (liveScreen, sdui.ScreenRoute, error) {
	shown, err := subscriptionsFrom(ctx).live(sid)
	if err != nil {
		return shown, sdui.ScreenRoute{}, err
	}
	def, err := s.stillShown(ctx, u, lineFrom(ctx), sid, shown)
	return shown, def, err
}

// stillShown weighs a guest again on an open screen: its object can have moved to another board. A screen that the person
// may not see, or sees with other rights, is closed with a reset, and the client opens it again or hears the refusal.
func (s *Server) stillShown(ctx context.Context, u *uiState, l *line, sid string, shown liveScreen) (sdui.ScreenRoute, error) {
	by := l.who()
	if by.Person == contract.PersonOwner {
		def, _ := u.routes.Def(shown.at.Route)
		return def, nil
	}
	def, now, err := s.liveRoute(ctx, u, by, pubsdui.ScreenAt{Workspace: shown.at.Workspace, Route: shown.at.Route, Params: shown.at.Params})
	if err == nil && reflect.DeepEqual(now.Rights, shown.by.Rights) && reflect.DeepEqual(now.Boards, shown.by.Boards) {
		return def, nil
	}
	if l.subs.cancel(kindScreen, sid) == nil {
		shown.sub.Reset()
	}
	if err == nil {
		err = sdui.ErrNotOpen
	}
	return def, err
}
