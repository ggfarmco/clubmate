package rpc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/access"
	"clubmate/internal/buildinfo"
	"clubmate/internal/proc"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const (
	methodPing     = "core.ping"
	methodShutdown = "core.shutdown"
)

var (
	errUpdated    = deniedError("Clubmate was updated. Quit it and open it again.")
	errPluginLine = deniedError("a plugin calls the core on its own pipe; a socket needs a ticket of client.grant")

	clientCaps = []string{contract.CapNav}

	farMethods = map[string]string{
		methodPing:                contract.RightNone,
		contract.MethodSignIn:     contract.RightNone,
		contract.MethodClientOpen: contract.RightNone,
		"bus.subscribe":           contract.RightNone,
		"bus.unsubscribe":         contract.RightNone,
		"command.list":            contract.RightNone,
		"command.run":             contract.RightNone,
		"plugin.restart":          contract.RightAdmin,
		"ui.act":                  contract.RightNone,
		"ui.blob":                 contract.RightNone,
		"ui.blob.put":             contract.RightNone,
		"ui.close":                contract.RightNone,
		"ui.open":                 contract.RightNone,
		"ui.read":                 contract.RightNone,
		"ui.rows":                 contract.RightNone,
		"ui.screens":              contract.RightNone,
		"ui.sections":             contract.RightNone,
		"workspace.get":           contract.RightWorkSee,
		"workspace.list":          contract.RightWorkSee,
		"workspace.touch":         contract.RightWorkSee,
	}
	farTopics = []string{
		contract.TopicPluginChanged, contract.TopicWorkspaceCreated, contract.TopicWorkspaceUpdated, contract.TopicWorkspaceDeleted,
	}
)

type line struct {
	queue *outqueue
	subs  *subscriptions

	mu     sync.Mutex
	by     contract.Subject
	app    contract.ClientApp
	signed bool
}

type lineKey struct{}

func withLine(ctx context.Context, l *line) context.Context {
	return context.WithValue(ctx, lineKey{}, l)
}

func lineFrom(ctx context.Context) *line {
	l, _ := ctx.Value(lineKey{}).(*line)
	return l
}

func (l *line) who() contract.Subject {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.by
}

func (l *line) state() (contract.Subject, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.by, l.signed
}

func (l *line) isLocalApp() bool {
	by, signed := l.state()
	return signed && by.Kind == contract.KindApp && by.Local
}

func queueFrom(ctx context.Context) *outqueue {
	if l := lineFrom(ctx); l != nil {
		return l.queue
	}
	return nil
}

func (l *line) enter(by contract.Subject, app contract.ClientApp) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.by, l.app, l.signed = by, app, true
}

func (l *line) handlesNav(device string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.signed && l.by.Kind == contract.KindApp && l.by.Device == device && slices.Contains(l.app.Caps, contract.CapNav)
}

func far(by contract.Subject) bool {
	return by.Kind == contract.KindApp && !by.Local
}

func fromFar(ctx context.Context) bool {
	l := lineFrom(ctx)
	return l != nil && far(l.who())
}

func farDevice(ctx context.Context) string {
	if !fromFar(ctx) {
		return ""
	}
	return lineFrom(ctx).who().Device
}

func appLookup() func(pid int) bool {
	own, _ := proc.Executable(os.Getpid())
	bundle := proc.BundleOf(own)
	program, ok := proc.BundleProgram(bundle)
	if bundle == "" || !ok {
		return func(int) bool { return false }
	}
	return func(pid int) bool {
		path, found := proc.Executable(pid)
		return found && path == program
	}
}

func (s *Server) principal(pid int, agent bool) contract.Subject {
	by := contract.Subject{Person: contract.PersonOwner, Device: s.computer.Get().ID, Kind: contract.KindCLI, Local: true}
	switch {
	case agent:
		by.Kind, by.Local = contract.KindAgent, false
	case s.isApp(pid):
		by.Kind = contract.KindApp
	case pid > 0 && slices.Contains(s.pluginPIDs(), pid):
		by.Kind, by.Local = contract.KindPlugin, false
	}
	by.Rights = access.Rights(by.Person)
	return by
}

func (l *line) admit(method string) error {
	by, signed := l.state()
	right, open := farMethods[method]
	switch {
	case method == methodPing || method == contract.MethodSignIn:
		return nil
	case by.Kind == contract.KindPlugin:
		return errPluginLine
	case by.Kind == contract.KindApp && !signed && method != methodShutdown:
		return errUpdated
	case far(by) && (!open || access.Check(by, right, nil) != nil):
		return fmt.Errorf("%w: %s is not open to another device", ErrDenied, method)
	}
	return nil
}

func (s *Server) signIn(ctx context.Context, p contract.SignInParams) (contract.SignInResult, error) {
	l := lineFrom(ctx)
	if l == nil {
		return contract.SignInResult{}, invalidParams("client.sign-in is not available to plugins")
	}
	by := l.who()
	if p.Ticket != "" {
		if by.Kind != contract.KindPlugin {
			return contract.SignInResult{}, errPluginLine
		}
		g, ok := s.grants.take(p.Ticket)
		if !ok {
			return contract.SignInResult{}, deniedError("the ticket was used before or is too old")
		}
		by = contract.Subject{Person: g.Person, Device: g.Device, Kind: contract.KindApp, Rights: access.Rights(g.Person)}
	}
	if by.Kind == contract.KindApp && p.App.Protocol < contract.ClientProtocolMin {
		return contract.SignInResult{}, errUpdated
	}
	l.enter(by, p.App)
	res := contract.SignInResult{
		Computer: s.computer.Get(),
		Core:     contract.CoreVersion{Version: buildinfo.String(), Protocol: contract.ClientProtocol, MinProtocol: contract.ClientProtocolMin},
		Subject:  by,
		Plugins:  []contract.PluginState{},
		Caps:     clientCaps,
	}
	if states := s.pluginStates.Load(); states != nil {
		res.Plugins = (*states)()
	}
	return res, nil
}

func (s *Server) computerNamed(ctx context.Context, p contract.ComputerParams) (contract.Computer, error) {
	switch {
	case s.computer == nil:
		return contract.Computer{}, errors.New("the computer has no id")
	case p.Name != "" && CallerFrom(ctx).PluginID != viewerPlugin:
		return contract.Computer{}, fmt.Errorf("%w: only the plugin %s names the computer", ErrDenied, viewerPlugin)
	}
	return s.computer.Rename(ctx, p.Name)
}

type passedOn struct {
	By      *contract.Subject `json:"by,omitempty"`
	Through string            `json:"through,omitempty"`
}

func (s *Server) passOn(ctx context.Context, a asked) passedOn {
	by, through := s.actor(ctx, a)
	return passedOn{By: &by, Through: through}
}

type asked struct {
	By     *contract.Subject `json:"by,omitempty"`
	Viewer string            `json:"viewer,omitempty"`
	Caller string            `json:"caller,omitempty"`
	Agent  bool              `json:"agent,omitempty"`
}

func (s *Server) actor(ctx context.Context, a asked) (by contract.Subject, through string) {
	computer := s.computer.Get().ID
	by = contract.Subject{Person: contract.PersonOwner, Device: computer, Kind: contract.KindPlugin}
	caller := CallerFrom(ctx)
	switch l := lineFrom(ctx); {
	case l != nil:
		by = l.who()
	case caller.PluginID == viewerPlugin && a.Viewer != "":
		by.Device, by.Kind = a.Viewer, contract.KindApp
	case a.By != nil:
		by, through = *a.By, caller.PluginID
	default:
		through = caller.PluginID
	}
	if a.Agent || strings.HasPrefix(a.Caller, agentSessionPrefix) {
		by = contract.Subject{Person: by.Person, Device: computer, Kind: contract.KindAgent, Session: a.Caller}
	}
	by.Rights = access.Rights(by.Person)
	return by, through
}

func (s *Server) mayRun(ctx context.Context, by contract.Subject, through, what, right string, needs []string) error {
	if through != "" {
		return nil
	}
	if right == "" && fromFar(ctx) {
		return fmt.Errorf("%w: %s is not open to another device", ErrDenied, what)
	}
	err := access.Check(by, right, needs)
	switch {
	case errors.Is(err, access.ErrLocal):
		return needsError{computer: s.computer.Get().Name, what: what}
	case err != nil:
		return fmt.Errorf("%w: %s needs the right %s", ErrDenied, what, right)
	}
	return nil
}

type needsError struct {
	computer string
	what     string
}

func (e needsError) Error() string {
	return fmt.Sprintf("%s works only on %s itself", e.what, e.computer)
}

func (needsError) Is(target error) bool {
	return target == ErrDenied
}

type inOrder struct {
	next jsonrpc2.Handler
}

func (h inOrder) Handle(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) {
	if req.Method == contract.MethodSignIn || req.Method == sdui.MethodViewFrame {
		h.next.Handle(ctx, conn, req)
		return
	}
	go h.next.Handle(ctx, conn, req)
}
