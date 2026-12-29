package rpc

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
)

var localOpeners = []string{"agents", "editor-nvim", "editors", "docs"}

type clientOpenParams struct {
	contract.ClientOpenParams
	asked
}

func (s *Server) clientMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		contract.MethodSignIn:     method(s.signIn),
		contract.MethodAdmission:  method(s.admission),
		contract.MethodGrant:      method(s.clientGrant),
		contract.MethodDevicePin:  method(s.devicePin),
		contract.MethodDeviceDrop: method(s.deviceForget),
		contract.MethodWhere:      method(s.clientWhere),
		contract.MethodClientOpen: method(s.clientOpen),
		contract.MethodState:      method(s.clientState),
		contract.MethodComputer:   method(s.computerNamed),
	}
}

func (s *Server) clientWhere(_ context.Context, p contract.WhereParams) ([]contract.ClientScreen, error) {
	out := []contract.ClientScreen{}
	s.eachApp(func(_ *jsonrpc2.Conn, l *line) {
		by := l.who()
		if p.Device != "" && by.Device != p.Device {
			return
		}
		for _, at := range l.subs.places() {
			out = append(out, contract.ClientScreen{Device: by.Device, Workspace: at.Workspace, Route: at.Route, Params: at.Params})
		}
	})
	return out, nil
}

func (s *Server) clientOpen(ctx context.Context, p clientOpenParams) (contract.ClientOpenResult, error) {
	u, err := s.uiState()
	if err != nil {
		return contract.ClientOpenResult{}, err
	}
	def, err := s.requireScreen(ctx, u, screenTarget{WorkspaceID: p.Workspace, Route: p.Route, Params: p.Params})
	if err != nil {
		return contract.ClientOpenResult{}, err
	}
	if !s.pluginEnabled(def.Plugin) {
		return contract.ClientOpenResult{}, fmt.Errorf("%w: %s", ErrPluginDisabled, def.Plugin)
	}
	by, through := s.actor(ctx, p.asked)
	if by.Person != contract.PersonOwner {
		at := site{workspace: p.Workspace, app: def.Scope == sdui.ScopeApp, ids: inParams(p.Params)}
		if by, err = s.mayRun(ctx, by, through, at, demand{what: "screen " + p.Route, right: def.Right, on: def.On}); err != nil {
			return contract.ClientOpenResult{}, err
		}
	}
	computer := s.computer.Get().ID
	if p.Target != "" {
		if p.Target != contract.TargetLocal || !slices.Contains(localOpeners, CallerFrom(ctx).PluginID) {
			return contract.ClientOpenResult{}, fmt.Errorf("%w: only the plugins %v open a place with target %q", ErrDenied, localOpeners, contract.TargetLocal)
		}
		return s.deliverNav(ctx, computer, p.Place), nil
	}
	switch by.Kind {
	case contract.KindApp:
		return s.deliverNav(ctx, by.Device, p.Place), nil
	case contract.KindCLI:
		return s.deliverNav(ctx, computer, p.Place), nil
	case contract.KindAgent:
		return contract.ClientOpenResult{Offered: true}, s.offerRoute(ctx, u, by.Session, p.Place)
	}
	return contract.ClientOpenResult{}, fmt.Errorf("%w: a plugin alone opens no place: pass the caller on, or have the user press", ErrDenied)
}

func (s *Server) deliverNav(ctx context.Context, device string, at contract.Place) contract.ClientOpenResult {
	var best *jsonrpc2.Conn
	shown := false
	present := s.present(at.Workspace)
	s.eachApp(func(conn *jsonrpc2.Conn, l *line) {
		if !l.handlesNav(device) {
			return
		}
		if best == nil || present[conn] || !shown {
			best, shown = conn, present[conn]
		}
	})
	return contract.ClientOpenResult{Delivered: best != nil && best.Notify(ctx, contract.NotifyNav, at) == nil}
}

func (s *Server) eachApp(fn func(conn *jsonrpc2.Conn, l *line)) {
	type known struct {
		conn *jsonrpc2.Conn
		*client
	}
	var apps []known
	s.clientsMu.Lock()
	for conn, c := range s.clients {
		if c.line.who().Kind == contract.KindApp {
			apps = append(apps, known{conn, c})
		}
	}
	s.clientsMu.Unlock()
	slices.SortFunc(apps, func(a, b known) int { return cmp.Compare(a.seq, b.seq) })
	for _, a := range apps {
		fn(a.conn, a.line)
	}
}

func (s *Server) offerRoute(ctx context.Context, u *uiState, session string, at contract.Place) error {
	if session == "" {
		return errNoOfferSession
	}
	section := at.Route[:strings.LastIndexByte(at.Route, '.')]
	_, err := s.postOffer(ctx, at.Workspace, contract.OfferRequest{
		Session: session, Tool: contract.OfferFocus, Label: fmt.Sprintf(offerPlaceLabel, sectionTitle(u, section)), Detail: offerPlaceDetail,
		Args: contract.OfferArgs{Section: section, Node: at.Node, Route: at.Route, Params: at.Params},
	})
	return err
}
