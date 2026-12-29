package rpc

import "context"

type Caller struct {
	PluginID string
	PID      int
}

type callerKey struct{}

type agentCallKey struct{}

type originKey struct{}

type sessionConnKey struct{}

var sessionMethods = map[string]bool{
	"core.ping":            true,
	"client.sign-in":       true,
	"command.run":          true,
	"command.list":         true,
	"command.capabilities": true,
	"plugin.list":          true,
	"workspace.list":       true,
	"workspace.get":        true,
	"workspace.home":       true,
	"workspace.show":       true,
	"bus.subscribe":        true,
	"bus.unsubscribe":      true,
	"bus.head":             true,
	"notify.post":          true,
	"ui.sections":          true,
	"ui.screens":           true,
	"ui.presence":          true,
	"process.roots":        true,
	"activities.list":      true,
	"editor.state":         true,
}

// unclearMethods are the session methods that only read, and those that reach nothing but an app in test mode.
// command.run checks the command itself. The app stops the core of an older version with "clubmate core stop", a process of its own;
// to refuse that would protect nothing, since each program of the user can end the core.
var unclearMethods = map[string]bool{
	methodShutdown:         true,
	"command.run":          true,
	"command.list":         true,
	"command.capabilities": true,
	"plugin.list":          true,
	"workspace.list":       true,
	"workspace.get":        true,
	"bus.subscribe":        true,
	"bus.unsubscribe":      true,
	"bus.head":             true,
	"ui.sections":          true,
	"ui.screens":           true,
	"ui.presence":          true,
	"process.roots":        true,
	"activities.list":      true,
	"editor.state":         true,
	handleUISnapshot:       true,
	handleUIPresent:        true,
	handleUIKey:            true,
	handleUIPointer:        true,
	handleUILatency:        true,
}

type origin struct {
	caller   string
	terminal string
}

func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

func CallerFrom(ctx context.Context) Caller {
	c, _ := ctx.Value(callerKey{}).(Caller)
	return c
}

func (c Caller) IsPlugin() bool {
	return c.PluginID != ""
}

func (c Caller) String() string {
	if c.IsPlugin() {
		return "plugin:" + c.PluginID
	}
	return "cli"
}

func withAgentCall(ctx context.Context) context.Context {
	return context.WithValue(ctx, agentCallKey{}, true)
}

func isAgentCall(ctx context.Context) bool {
	agent, _ := ctx.Value(agentCallKey{}).(bool)
	return agent
}

func withOrigin(ctx context.Context, caller, terminal string) context.Context {
	return context.WithValue(ctx, originKey{}, origin{caller: caller, terminal: terminal})
}

func originFrom(ctx context.Context) origin {
	o, _ := ctx.Value(originKey{}).(origin)
	return o
}

type sessionConn struct {
	roots []string
}

type peerPIDKey struct{}

func withPeerPID(ctx context.Context, pid int) context.Context {
	return context.WithValue(ctx, peerPIDKey{}, pid)
}

func peerPIDFrom(ctx context.Context) int {
	pid, _ := ctx.Value(peerPIDKey{}).(int)
	return pid
}

func withSessionConn(ctx context.Context, roots []string) context.Context {
	return context.WithValue(ctx, sessionConnKey{}, sessionConn{roots: roots})
}

func fromSessionConn(ctx context.Context) bool {
	_, ok := ctx.Value(sessionConnKey{}).(sessionConn)
	return ok
}

func sessionConnRoots(ctx context.Context) []string {
	c, _ := ctx.Value(sessionConnKey{}).(sessionConn)
	return c.roots
}
