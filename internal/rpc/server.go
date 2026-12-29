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
	"clubmate/internal/people"
	"clubmate/pkg/contract"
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
	needsMu           sync.Mutex
	needs             map[needsKey]sectionNeeds
	presence          presence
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
	isApp             func(pid int) bool
	inTerminal        func(pid int) bool
	pluginPIDs        func() []int
	pluginStates      atomic.Pointer[func() []contract.PluginState]
	computer          *core.Computer
	people            *people.People
	journal           *journal
	grants            func(person string) []contract.Grant
	rechecks          rechecks
	remote            remoteAccess
	uploads           uploads
}

type client struct {
	line      *line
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

func WithLogger(l *slog.Logger) ServerOption {
	return func(s *Server) { s.logger = l }
}

func WithComputer(c *core.Computer) ServerOption {
	return func(s *Server) { s.computer = c }
}

func WithAppLookup(isApp func(pid int) bool) ServerOption {
	return func(s *Server) { s.isApp = isApp }
}

func WithTerminalLookup(inTerminal func(pid int) bool) ServerOption {
	return func(s *Server) { s.inTerminal = inTerminal }
}

func WithPluginPIDs(pids func() []int) ServerOption {
	return func(s *Server) { s.pluginPIDs = pids }
}

func NewServer(svc *core.Service, b *bus.Bus, opts ...ServerOption) *Server {
	s := &Server{svc: svc, bus: b, clients: map[*jsonrpc2.Conn]*client{}, started: time.Now(), logger: slog.New(slog.DiscardHandler), notifyLimit: notify.NewLimiter(notifyRateMax, notifyRateTotal, notifyRateWindow), pluginNotifyLimit: notify.NewLimiter(notifyRateMax, notifyRateTotal, notifyRateWindow), testAppRoot: "/tmp", writeTimeout: clientWriteTimeout, fsOverflow: fswatch.OverflowOver, reportTimeout: reportTimeout, browserResolve: systemResolver, isApp: appLookup(), inTerminal: svc.InTerminal, pluginPIDs: func() []int { return nil }}
	s.browserGuard = s.guardBrowserURL
	for _, opt := range opts {
		opt(s)
	}
	if s.kv != nil {
		s.people = people.New(s.kv)
		s.grants = s.people.Grants
		s.endLostAccess(context.Background())
		journal, err := openJournal(s.kv, s.logger)
		if err != nil {
			s.logger.Error("requests are not recorded", "err", err)
		}
		s.journal = journal
	}
	s.methods = s.coreMethods()
	maps.Copy(s.methods, s.clientMethods())
	maps.Copy(s.methods, s.peopleMethods())
	maps.Copy(s.methods, s.inviteMethods())
	maps.Copy(s.methods, s.busMethods())
	maps.Copy(s.methods, s.storageMethods())
	maps.Copy(s.methods, s.pluginMethods())
	maps.Copy(s.methods, s.uiMethods())
	maps.Copy(s.methods, s.needsMethods())
	maps.Copy(s.methods, s.screenMethods())
	maps.Copy(s.methods, s.rowMethods())
	maps.Copy(s.methods, s.blobMethods())
	maps.Copy(s.methods, s.actMethods())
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
			pid := PeerPID(nc)
			peer := s.svc.ClassifyPeer(pid)
			if peer.Kind != core.PeerOutside && (peer.Kind != core.PeerAgent || len(peer.Roots) == 0) {
				nc.Close()
				return
			}
			if pid > 0 {
				connCtx = withPeerPID(connCtx, pid)
			}
			if peer.Kind == core.PeerAgent {
				connCtx = withSessionConn(connCtx, peer.Roots)
			}
			queue := newOutqueue(nc, s.writeTimeout)
			l := &line{queue: queue, here: s.computer}
			l.by, l.unclear = s.principal(pid, fromSessionConn(connCtx))
			_, done := s.open(connCtx, jsonrpc2.NewPlainObjectStream(queue), Caller{}, l)
			<-done
			<-queue.done
		})
	}
}

func (s *Server) ServeConn(ctx context.Context, stream jsonrpc2.ObjectStream, caller Caller) *jsonrpc2.Conn {
	var l *line
	if !caller.IsPlugin() {
		l = &line{here: s.computer}
		l.by, l.unclear = s.principal(0, fromSessionConn(ctx))
	}
	conn, _ := s.open(ctx, stream, caller, l)
	return conn
}

func (s *Server) open(ctx context.Context, stream jsonrpc2.ObjectStream, caller Caller, l *line) (*jsonrpc2.Conn, <-chan struct{}) {
	subs := newSubscriptions()
	ctx = withSubscriptions(WithCaller(ctx, caller), subs)
	if l != nil {
		ctx, l.cancel = context.WithCancel(ctx)
		l.pid = peerPIDFrom(ctx)
		l.subs = subs
		ctx = withLine(ctx, l)
	}
	if u := s.ui.Load(); u != nil && caller.IsPlugin() {
		u.live.Restarted(caller.PluginID)
	}
	registered := make(chan struct{})
	conn := jsonrpc2.NewConn(ctx, stream, inOrder{next: s.handler(), registered: registered})
	s.attachRemote(ctx, conn, caller)
	if l != nil {
		s.trackClient(conn, l)
	}
	close(registered)
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-conn.DisconnectNotify()
		if l != nil {
			l.cancel()
		}
		s.untrackClient(conn)
		s.dropNeeds(conn)
		subs.closeAll()
		if caller.IsPlugin() {
			s.svc.DropProcesses(caller.rootOwner())
		}
	}()
	return conn, done
}

func (s *Server) trackClient(conn *jsonrpc2.Conn, l *line) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	if _, ok := s.clients[conn]; ok {
		return
	}
	s.clientSeq++
	s.clients[conn] = &client{line: l, handles: map[string]struct{}{}, seq: s.clientSeq}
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
	s.clientsMu.Lock()
	if c, ok := s.clients[conn]; ok {
		if handle == handleUIConfirm {
			for _, other := range s.clients {
				delete(other.handles, handle)
			}
		}
		c.handles[handle] = struct{}{}
	}
	s.clientsMu.Unlock()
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
		ctx = withConn(ctx, conn)
		fn, ok := s.methods[req.Method]
		if !ok {
			return nil, &jsonrpc2.Error{Code: codeMethodNotFound, Message: "method not found: " + req.Method}
		}
		if l := lineFrom(ctx); l != nil {
			if ctx.Err() != nil {
				return nil, toRPCError(ErrDenied)
			}
			if fromFar(ctx) && s.checkLine(ctx) != nil {
				return nil, toRPCError(ErrDenied)
			}
			if err := s.admit(l, req.Method); err != nil {
				return nil, toRPCError(err)
			}
		}
		if fromSessionConn(ctx) {
			if !sessionMethods[req.Method] {
				return nil, toRPCError(fmt.Errorf("%w: only the user may call %s; this connection comes from an agent session, use the matching Clubmate tool", ErrDenied, req.Method))
			}
			ctx = withAgentCall(ctx)
		}
		result, err := fn(ctx, req.Params)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	}).SuppressErrClosed()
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
