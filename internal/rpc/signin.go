package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/access"
	"clubmate/internal/buildinfo"
	"clubmate/internal/core"
	"clubmate/internal/notify"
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
	errUnclear    = deniedError("Other people have access here, and Clubmate cannot tell who runs this. Run this in a terminal window.")
	errPluginLine = deniedError("a plugin calls the core on its own pipe; a socket needs a ticket of client.grant")

	clientCaps = []string{contract.CapNav}

	farMethods = map[string]string{
		methodPing:                contract.RightNone,
		contract.MethodSignIn:     contract.RightNone,
		contract.MethodClientOpen: contract.RightNone,
		contract.MethodState:      contract.RightNone,
		"bus.subscribe":           contract.RightNone,
		"bus.unsubscribe":         contract.RightNone,
		"command.list":            contract.RightNone,
		"command.run":             contract.RightNone,
		"plugin.restart":          contract.RightAdmin,
		"ui.act":                  contract.RightNone,
		"ui.blob":                 contract.RightNone,
		"ui.blob.put":             contract.RightNone,
		"ui.close":                contract.RightNone,
		"ui.needs.get":            contract.RightMember,
		"ui.open":                 contract.RightNone,
		"ui.read":                 contract.RightNone,
		"ui.rows":                 contract.RightNone,
		"ui.screens":              contract.RightNone,
		"ui.sections":             contract.RightNone,
		"workspace.get":           contract.RightMember,
		"workspace.list":          contract.RightMember,
		"workspace.touch":         contract.RightMember,
	}
	farTopics = map[string]string{
		contract.TopicPluginChanged:    contract.RightNone,
		contract.TopicWorkspaceCreated: contract.RightMember,
		contract.TopicWorkspaceUpdated: contract.RightMember,
		contract.TopicWorkspaceDeleted: contract.RightMember,
		notify.Topic:                   contract.RightMember,
		contract.TopicUINeeds:          contract.RightMember,
		"agents.usage":                 contract.RightWorkSee,
		"awake.changed":                contract.RightOwner,
		"remote.identity":              contract.RightNone,
		"voice.changed":                contract.RightOwner,
		"voice.conversation-changed":   contract.RightOwner,
		"voice.settings-changed":       contract.RightOwner,
	}
)

type line struct {
	pid    int
	here   *core.Computer
	cancel context.CancelFunc
	ticket *grant
	queue  *outqueue
	subs   *subscriptions
	// unclear marks a process that is not known to be the owner's: cron, tmux, a program inside an editor, one that left its agent.
	unclear bool

	mu     sync.Mutex
	by     contract.Subject
	app    contract.ClientApp
	signed bool
	name   string

	stateMu sync.Mutex
	front   *bool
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
	by, _ := l.state()
	return by
}

// A line of this computer has the computer's id of now: admission can replace the id after the app connected.
func (l *line) state() (contract.Subject, bool) {
	l.mu.Lock()
	by, signed := l.by, l.signed
	l.mu.Unlock()
	if l.here != nil && !far(by) {
		by.Device = l.here.Get().ID
	}
	return by, signed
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

func (l *line) enter(by contract.Subject, app contract.ClientApp, ticket *grant) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.by, l.app, l.signed = by, app, true
	if ticket != nil {
		l.ticket = ticket
		l.name = ticket.Line
	}
}

func (l *line) handlesNav(device string) bool {
	by, signed := l.state()
	l.mu.Lock()
	defer l.mu.Unlock()
	return signed && by.Kind == contract.KindApp && by.Device == device && slices.Contains(l.app.Caps, contract.CapNav)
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

// principal tells who is on a socket, and whether that is a guess: an agent, a plugin, the app, a terminal of the owner, or unclear.
func (s *Server) principal(pid int, agent bool) (contract.Subject, bool) {
	by := contract.Subject{Person: contract.PersonOwner, Device: s.computer.Get().ID, Kind: contract.KindCLI, Local: true}
	unclear := false
	switch {
	case agent:
		by.Kind, by.Local = contract.KindAgent, false
	case pid > 0 && slices.Contains(s.pluginPIDs(), pid):
		by.Kind, by.Local = contract.KindPlugin, false
	case s.isApp(pid):
		by.Kind = contract.KindApp
	default:
		unclear = !s.inTerminal(pid)
	}
	by.Rights = access.Rights(by.Person)
	return by, unclear
}

// onlyReads reports whether the one on the line may only read now: nobody knows who it is, and the owner is not alone here.
func (s *Server) onlyReads(l *line) bool {
	return l != nil && l.unclear && s.people != nil && s.people.Others()
}

func (s *Server) admit(l *line, method string) error {
	by, signed := l.state()
	right, open := farMethods[method]
	switch {
	case method == methodPing || method == contract.MethodSignIn:
		return nil
	case by.Kind == contract.KindPlugin:
		return errPluginLine
	case by.Kind == contract.KindApp && !signed && method != methodShutdown:
		return errUpdated
	case s.onlyReads(l) && !unclearMethods[method]:
		return errUnclear
	case far(by) && (!open || access.Check(s.weigh(by, access.Place{}), right, nil, access.Place{}) != nil):
		return fmt.Errorf("%w: %s is not open to another device", ErrDenied, method)
	}
	return nil
}

func (s *Server) signIn(ctx context.Context, p contract.SignInParams) (contract.SignInResult, error) {
	l := lineFrom(ctx)
	if l == nil {
		return contract.SignInResult{}, invalidParams("client.sign-in is not available to plugins")
	}
	s.remote.Lock()
	defer s.remote.Unlock()
	by, signed := l.state()
	if signed && far(by) || ctx.Err() != nil || !connected(connFrom(ctx)) {
		return contract.SignInResult{}, ErrDenied
	}
	var ticket *grant
	if p.Ticket != "" {
		if by.Kind != contract.KindPlugin {
			return contract.SignInResult{}, errPluginLine
		}
		g, ok := s.remote.grants.take(p.Ticket)
		if !ok || g.pipe.pid != l.pid {
			return contract.SignInResult{}, deniedError("the ticket was used before or is too old")
		}
		if _, err := s.active(ctx, g); err != nil || !time.Now().Before(g.until) {
			return contract.SignInResult{}, ErrDenied
		}
		ticket = &g
		by = contract.Subject{Person: g.Person, Device: g.Device, Kind: contract.KindApp}
		by = s.weigh(by, access.Place{})
	}
	if by.Kind == contract.KindApp && p.App.Protocol < contract.ClientProtocolMin {
		return contract.SignInResult{}, errUpdated
	}
	l.enter(by, p.App, ticket)
	res := contract.SignInResult{
		Computer: s.computer.Get(),
		Core:     contract.CoreVersion{Version: buildinfo.String(), Protocol: contract.ClientProtocol, MinProtocol: contract.ClientProtocolMin},
		Subject:  by,
		Plugins:  []contract.PluginState{},
		Caps:     clientCaps,
	}
	if ticket != nil {
		res.Admission = ticket.Admission
	}
	if states := s.pluginStates.Load(); states != nil {
		res.Plugins = (*states)()
	}
	return res, nil
}

// clientState hands the state of a phone's app to the plugin that owns its line. Clients of this Mac have none.
func (s *Server) clientState(ctx context.Context, p contract.ClientStateParams) (empty, error) {
	l := lineFrom(ctx)
	if !fromFar(ctx) || s.bus == nil {
		return empty{}, nil
	}
	l.stateMu.Lock()
	defer l.stateMu.Unlock()
	if l.front != nil && *l.front == p.Front {
		return empty{}, nil
	}
	l.mu.Lock()
	state := contract.ClientState{Admission: l.ticket.Admission, Device: l.by.Device, Line: l.name, Front: p.Front}
	l.mu.Unlock()
	raw, err := json.Marshal(state)
	if err != nil {
		return empty{}, err
	}
	if _, err := s.bus.Publish(ctx, contract.TopicClientState, coreSource, raw); err != nil {
		return empty{}, err
	}
	l.front = &p.Front
	return empty{}, nil
}

func (s *Server) computerNamed(ctx context.Context, p contract.ComputerParams) (contract.Computer, error) {
	s.remote.Lock()
	defer s.remote.Unlock()
	switch {
	case s.computer == nil:
		return contract.Computer{}, errors.New("the computer has no id")
	case p.Name != "" && s.onlyRemote(ctx, "names the computer", true) != nil:
		return contract.Computer{}, fmt.Errorf("%w: only the plugin %s names the computer", ErrDenied, viewerPlugin)
	}
	return s.computer.Rename(ctx, p.Name)
}

type passedOn struct {
	By      *contract.Subject `json:"by,omitempty"`
	Own     string            `json:"own,omitempty"`
	Through string            `json:"through,omitempty"`
}

// asked is what a plugin says of a call: the person it is for, or in Own the work of its own.
type asked struct {
	By     *contract.Subject `json:"by,omitempty"`
	Own    string            `json:"own,omitempty"`
	Caller string            `json:"caller,omitempty"`
	Agent  bool              `json:"agent,omitempty"`
}

// actor tells who asks and through which plugin. A person who is not the owner stays that person, whatever session the plugin adds.
// A plugin that names no person and no work of its own gets a subject with no person, and mayRun refuses it.
func (s *Server) actor(ctx context.Context, a asked) (by contract.Subject, through string) {
	computer := s.computer.Get().ID
	by = contract.Subject{Person: contract.PersonOwner, Device: computer, Kind: contract.KindPlugin}
	caller := CallerFrom(ctx)
	switch l := lineFrom(ctx); {
	case l != nil:
		by = l.who()
	case a.By != nil:
		by, through = *a.By, caller.PluginID
	default:
		through = caller.PluginID
		if a.Own == "" {
			by.Person = ""
		}
	}
	if by.Person == contract.PersonOwner && (a.Agent || strings.HasPrefix(a.Caller, agentSessionPrefix)) {
		by = contract.Subject{Person: by.Person, Device: computer, Kind: contract.KindAgent, Session: a.Caller}
	}
	by.Rights = access.Rights(by.Person)
	return by, through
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
	registered <-chan struct{}
	next       jsonrpc2.Handler
}

func (h inOrder) Handle(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) {
	<-h.registered
	if req.Method == contract.MethodSignIn || req.Method == sdui.MethodViewFrame {
		h.next.Handle(ctx, conn, req)
		return
	}
	go h.next.Handle(ctx, conn, req)
}
