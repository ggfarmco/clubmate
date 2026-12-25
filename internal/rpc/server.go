package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/bus"
	"clubmate/internal/core"
	"clubmate/internal/fswatch"
	"clubmate/internal/kv"
	"clubmate/internal/notify"
	"clubmate/internal/paths"
)

const (
	acceptBackoffMin = 5 * time.Millisecond
	acceptBackoffMax = time.Second

	notifyClientsTimeout = time.Second
	clientWriteTimeout   = 10 * time.Second
	clientSendBuffer     = 1 << 20
)

type handlerFunc func(ctx context.Context, params *json.RawMessage) (any, error)

type empty struct{}

type Server struct {
	svc               *core.Service
	bus               *bus.Bus
	kv                *kv.Store
	dirs              *paths.Dirs
	crashDirs         []string
	started           time.Time
	methods           map[string]handlerFunc
	pluginList        atomic.Pointer[func() any]
	pluginRestart     atomic.Pointer[func(id string) error]
	pluginControl     atomic.Pointer[PluginControl]
	ui                atomic.Pointer[uiState]
	presence          presence
	uiStateMu         sync.Mutex
	screenMu          sync.Mutex
	screens           map[string]shownScreen
	needsMu           sync.Mutex
	needs             map[string]map[string]sectionNeeds
	openedFor         map[string]openedFor
	openedSeq         uint64
	logger            *slog.Logger
	shutdown          atomic.Pointer[func()]
	clientsMu         sync.Mutex
	clients           map[*jsonrpc2.Conn]*client
	clientSeq         uint64
	notifyLimit       *notify.Limiter
	phoneReportsMu    sync.Mutex
	phoneReports      map[string]bool
	pluginNotifyLimit *notify.Limiter
	callers           callerWorkspaces
	testAppRoot       string
	browserGuard      func(context.Context, BrowserGuardInput) error
	browserResolve    hostResolver
	browserURLs       map[browserTabKey]string
	browserURLsMu     sync.Mutex
	writeTimeout      time.Duration
	fsOverflow        int
	reportTimeout     time.Duration
	activities        activityBoard
}

type boundedConn struct {
	net.Conn
	timeout time.Duration
}

type client struct {
	handles   map[string]struct{}
	seq       uint64
	approving bool
	app       bool
	pid       int
	since     time.Time
}

type ServerOption func(*Server)

func WithKV(store *kv.Store) ServerOption {
	return func(s *Server) { s.kv = store }
}

func WithDirs(d paths.Dirs) ServerOption {
	return func(s *Server) { s.dirs = &d }
}

func WithCrashDirs(dirs []string) ServerOption {
	return func(s *Server) { s.crashDirs = dirs }
}

func WithTestAppRoot(dir string) ServerOption {
	return func(s *Server) { s.testAppRoot = dir }
}

func WithLogger(l *slog.Logger) ServerOption {
	return func(s *Server) { s.logger = l }
}

func WithWriteTimeout(d time.Duration) ServerOption {
	return func(s *Server) { s.writeTimeout = d }
}

func NewServer(svc *core.Service, b *bus.Bus, opts ...ServerOption) *Server {
	s := &Server{svc: svc, bus: b, clients: map[*jsonrpc2.Conn]*client{}, started: time.Now(), logger: slog.New(slog.DiscardHandler), notifyLimit: notify.NewLimiter(notifyRateMax, notifyRateTotal, notifyRateWindow), pluginNotifyLimit: notify.NewLimiter(notifyRateMax, notifyRateTotal, notifyRateWindow), testAppRoot: "/tmp", writeTimeout: clientWriteTimeout, fsOverflow: fswatch.OverflowOver, reportTimeout: reportTimeout, browserResolve: systemResolver}
	s.browserGuard = s.guardBrowserURL
	s.presence.idle = s.clearScreen
	for _, opt := range opts {
		opt(s)
	}
	s.methods = s.coreMethods()
	maps.Copy(s.methods, s.busMethods())
	maps.Copy(s.methods, s.storageMethods())
	maps.Copy(s.methods, s.viewerMethods())
	maps.Copy(s.methods, s.uiStateMethods())
	maps.Copy(s.methods, s.pluginMethods())
	maps.Copy(s.methods, s.uiMethods())
	maps.Copy(s.methods, s.screenMethods())
	maps.Copy(s.methods, s.legacyMethods())
	maps.Copy(s.methods, s.actMethods())
	maps.Copy(s.methods, s.windowMethods())
	maps.Copy(s.methods, s.fsMethods())
	maps.Copy(s.methods, s.diagnosticsMethods())
	maps.Copy(s.methods, s.reportMethods())
	maps.Copy(s.methods, s.debugMethods())
	maps.Copy(s.methods, s.notifyMethods())
	maps.Copy(s.methods, s.browserMethods())
	maps.Copy(s.methods, s.boardMethods())
	maps.Copy(s.methods, s.processMethods())
	maps.Copy(s.methods, s.testModeMethods())
	maps.Copy(s.methods, s.testAppMethods())
	maps.Copy(s.methods, s.activitiesMethods())
	return s
}

func (s *Server) SetShutdown(fn func()) {
	s.shutdown.Store(&fn)
}

func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	stopListener := context.AfterFunc(ctx, func() { l.Close() })
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	defer stopListener()
	var backoff time.Duration
	for {
		nc, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if !retryableAccept(err) {
				return fmt.Errorf("accept: %w", err)
			}
			backoff = nextBackoff(backoff)
			if !sleep(ctx, backoff) {
				return nil
			}
			continue
		}
		backoff = 0
		if uc, ok := nc.(*net.UnixConn); ok {
			if err := uc.SetWriteBuffer(clientSendBuffer); err != nil {
				s.logger.Warn("client send buffer stays small", "err", err)
			}
		}
		wg.Go(func() {
			connCtx := ctx
			if pid := peerPID(nc); pid > 0 {
				connCtx = withPeerPID(connCtx, pid)
				if roots, ok := s.svc.FromAgentProcess(pid); ok {
					connCtx = withSessionConn(connCtx, roots)
				}
			}
			_, done := s.open(connCtx, jsonrpc2.NewPlainObjectStream(boundedConn{Conn: nc, timeout: s.writeTimeout}), Caller{})
			<-done
		})
	}
}

func (s *Server) ServeConn(ctx context.Context, stream jsonrpc2.ObjectStream, caller Caller) *jsonrpc2.Conn {
	conn, _ := s.open(ctx, stream, caller)
	return conn
}

func (s *Server) open(ctx context.Context, stream jsonrpc2.ObjectStream, caller Caller) (*jsonrpc2.Conn, <-chan struct{}) {
	subs := newSubscriptions()
	ctx = withSubscriptions(WithCaller(ctx, caller), subs)
	conn := jsonrpc2.NewConn(ctx, stream, jsonrpc2.AsyncHandler(s.handler()))
	if !caller.IsPlugin() {
		s.trackClient(conn)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-conn.DisconnectNotify()
		s.untrackClient(conn)
		subs.closeAll()
		s.dropScreens(conn)
		if caller.IsPlugin() {
			s.svc.DropProcesses(caller.rootOwner())
		}
	}()
	return conn, done
}

func (s *Server) trackClient(conn *jsonrpc2.Conn) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	if _, ok := s.clients[conn]; ok {
		return
	}
	s.clientSeq++
	s.clients[conn] = &client{handles: map[string]struct{}{}, seq: s.clientSeq}
}

func (s *Server) untrackClient(conn *jsonrpc2.Conn) {
	s.clientsMu.Lock()
	c := s.clients[conn]
	delete(s.clients, conn)
	s.clientsMu.Unlock()
	if c != nil && c.app {
		s.logger.Info("app disconnected", "pid", c.pid, "connectedFor", time.Since(c.since).Round(time.Second).String())
	}
}

func (s *Server) markApp(conn *jsonrpc2.Conn, pid int) {
	s.clientsMu.Lock()
	c, ok := s.clients[conn]
	first := ok && !c.app
	if first {
		c.app, c.pid, c.since = true, pid, time.Now()
	}
	s.clientsMu.Unlock()
	if first {
		s.logger.Info("app connected", "pid", pid)
	}
}

func (s *Server) registerClient(conn *jsonrpc2.Conn, handle string) {
	select {
	case <-conn.DisconnectNotify():
		return
	default:
	}
	s.clientsMu.Lock()
	c, ok := s.clients[conn]
	if !ok {
		s.clientSeq++
		c = &client{handles: map[string]struct{}{}, seq: s.clientSeq}
		s.clients[conn] = c
	}
	c.handles[handle] = struct{}{}
	s.clientsMu.Unlock()
	select {
	case <-conn.DisconnectNotify():
		s.untrackClient(conn)
	default:
	}
}

func (s *Server) notifyClients(method string, params any, except *jsonrpc2.Conn, handle string) int {
	s.clientsMu.Lock()
	var conns []*jsonrpc2.Conn
	for conn, c := range s.clients {
		if _, ok := c.handles[handle]; ok || handle == "" {
			conns = append(conns, conn)
		}
	}
	s.clientsMu.Unlock()
	var wg sync.WaitGroup
	var sent atomic.Int32
	for _, conn := range conns {
		if conn == except {
			continue
		}
		wg.Go(func() {
			if conn.Notify(context.Background(), method, params) == nil {
				sent.Add(1)
			}
		})
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		wg.Wait()
	}()
	select {
	case <-done:
	case <-time.After(notifyClientsTimeout):
	}
	return int(sent.Load())
}

func (s *Server) handler() jsonrpc2.Handler {
	return jsonrpc2.HandlerWithError(func(ctx context.Context, conn *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		fn, ok := s.methods[req.Method]
		if !ok {
			return nil, &jsonrpc2.Error{Code: codeMethodNotFound, Message: "method not found: " + req.Method}
		}
		if fromSessionConn(ctx) {
			if !sessionMethods[req.Method] {
				return nil, toRPCError(fmt.Errorf("%w: only the user may call %s; this connection comes from an agent session, use the matching Clubmate tool", ErrDenied, req.Method))
			}
			ctx = withAgentCall(ctx)
		}
		result, err := fn(withConn(ctx, conn), req.Params)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	}).SuppressErrClosed()
}

func (c boundedConn) Write(p []byte) (int, error) {
	if err := c.SetWriteDeadline(time.Now().Add(c.timeout)); err != nil {
		return 0, err
	}
	n, err := c.Conn.Write(p)
	if err != nil {
		c.Conn.Close()
	}
	return n, err
}

func retryableAccept(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE)
}

func nextBackoff(d time.Duration) time.Duration {
	if d == 0 {
		return acceptBackoffMin
	}
	return min(d*2, acceptBackoffMax)
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func method[P, R any](fn func(ctx context.Context, p P) (R, error)) handlerFunc {
	return func(ctx context.Context, raw *json.RawMessage) (any, error) {
		var p P
		if raw != nil {
			if err := json.Unmarshal(*raw, &p); err != nil {
				return nil, &jsonrpc2.Error{Code: codeInvalidParams, Message: fmt.Sprintf("decode params: %v", err)}
			}
		}
		result, err := fn(ctx, p)
		if err != nil {
			return nil, err
		}
		return result, nil
	}
}
