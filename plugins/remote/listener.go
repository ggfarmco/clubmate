package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	errNoTailnet = "no Tailscale address"
	errWildcard  = listenEnv + " must name a loopback address"
	tunnelPrefix = "utun"
)

var tailnetPrefixes = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fd7a:115c:a1e0::/48"),
}

type noTailnetError struct{ reason string }

func (e noTailnetError) Error() string { return e.reason }

type listeners struct {
	ctx      context.Context
	handler  http.Handler
	override string
	scan     func() ([]netip.Addr, error)

	mu      sync.Mutex
	srv     *http.Server
	hangUp  context.CancelCauseFunc
	port    int
	active  map[string]net.Listener
	err     string
	offline bool
	wg      sync.WaitGroup
}

type listenState struct {
	listening []string
	hosts     []string
	port      int
	err       string
	offline   bool
}

func newListeners(ctx context.Context, handler http.Handler, override string, scan func() ([]netip.Addr, error)) *listeners {
	return &listeners{ctx: ctx, handler: handler, override: override, scan: scan, active: map[string]net.Listener{}}
}

func (l *listeners) start(port int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.srv == nil {
		ctx, cancel := context.WithCancelCause(l.ctx)
		l.srv, l.hangUp = newHTTPServer(l.handler), cancel
		l.srv.BaseContext = func(net.Listener) context.Context { return ctx }
		l.port = port
	}
	return l.refreshLocked()
}

func (l *listeners) restart(port int) bool {
	l.stop()
	return l.start(port)
}

func (l *listeners) refresh() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refreshLocked()
}

func (l *listeners) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.srv == nil {
		return
	}
	l.hangUp(errors.New(closeShutdown))
	_ = l.srv.Close()
	l.wg.Wait()
	l.srv = nil
	l.active = map[string]net.Listener{}
	l.err = ""
	l.offline = false
}

func (l *listeners) state() listenState {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := listenState{port: l.port, err: l.err, offline: l.offline}
	keys := make([]string, 0, len(l.active))
	for key := range l.active {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, compareHosts)
	for _, key := range keys {
		addr := l.active[key].Addr().String()
		st.listening = append(st.listening, addr)
		host, port, _ := net.SplitHostPort(key)
		st.hosts = append(st.hosts, host)
		if l.override != "" {
			_, actual, _ := net.SplitHostPort(addr)
			port = actual
		}
		st.port = atoiOr(port, st.port)
	}
	return st
}

func (l *listeners) refreshLocked() bool {
	if l.srv == nil {
		return false
	}
	wanted, err := l.wanted()
	l.err = ""
	l.offline = errors.As(err, new(noTailnetError))
	if err != nil {
		l.err = err.Error()
	}
	changed := false
	for key, ln := range l.active {
		if !slices.Contains(wanted, key) {
			_ = ln.Close()
			delete(l.active, key)
			changed = true
		}
	}
	var failures []string
	for _, key := range wanted {
		if _, ok := l.active[key]; ok {
			continue
		}
		ln, err := net.Listen("tcp", key)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		l.active[key] = ln
		changed = true
		srv := l.srv
		l.wg.Go(func() { _ = srv.Serve(ln) })
	}
	if len(failures) > 0 {
		l.err = strings.Join(failures, "; ")
	}
	return changed
}

func (l *listeners) wanted() ([]string, error) {
	if l.override != "" {
		host, port, err := net.SplitHostPort(l.override)
		if err != nil {
			return nil, err
		}
		if host == "localhost" {
			return []string{net.JoinHostPort("127.0.0.1", port)}, nil
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || ip.Zone() != "" || !ip.IsLoopback() {
			return nil, errors.New(errWildcard)
		}
		return []string{l.override}, nil
	}
	ips, err := l.scan()
	if err != nil {
		return nil, err
	}
	ips = filterTailnet(ips)
	if len(ips) == 0 {
		return nil, noTailnetError{errNoTailnet}
	}
	out := make([]string, 0, len(ips))
	for _, ip := range ips {
		out = append(out, netip.AddrPortFrom(ip, uint16(l.port)).String())
	}
	return out, nil
}

func tailnetAddrs(addrs []net.Addr) []netip.Addr {
	ips := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		default:
			continue
		}
		if addr, ok := netip.AddrFromSlice(ip); ok {
			ips = append(ips, addr)
		}
	}
	return filterTailnet(ips)
}

func isTailnet(addr netip.Addr) bool {
	return addr.Zone() == "" && slices.ContainsFunc(tailnetPrefixes, func(p netip.Prefix) bool { return p.Contains(addr) })
}

func filterTailnet(ips []netip.Addr) []netip.Addr {
	var out []netip.Addr
	for _, addr := range ips {
		addr = addr.Unmap()
		if !isTailnet(addr) || slices.Contains(out, addr) {
			continue
		}
		out = append(out, addr)
	}
	slices.SortFunc(out, func(a, b netip.Addr) int {
		if a.Is4() != b.Is4() {
			if a.Is4() {
				return -1
			}
			return 1
		}
		return a.Compare(b)
	})
	return out
}

func utunAddrs() ([]netip.Addr, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var addrs []net.Addr
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || !tailscaleInterface(iface.Name) {
			continue
		}
		got, err := iface.Addrs()
		if err != nil {
			continue
		}
		addrs = append(addrs, got...)
	}
	return tailnetAddrs(addrs), nil
}

func compareHosts(a, b string) int {
	av4, bv4 := !strings.HasPrefix(a, "["), !strings.HasPrefix(b, "[")
	if av4 != bv4 {
		if av4 {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

func atoiOr(s string, fallback int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return fallback
	}
	return n
}
