package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
)

const (
	accessReady   = "ready"   // The core accepted this computer.
	accessPhone   = "phone"   // A phone that was paired before must confirm this computer.
	accessWaiting = "waiting" // The short listener for that phone is open.
	accessRetry   = "retry"   // The check failed for now and runs again by itself.
	accessDenied  = "denied"  // Only a repair on this computer or a new setup helps.
	accessNoKey   = "nokey"   // Nothing here can prove this computer: an older version kept no key, or it is gone.

	retryFirst = 5 * time.Second
	retryMax   = 5 * time.Minute

	witnessDial = 10 * time.Second
)

var (
	errVerified = errors.New("this computer is verified, so it is not set up again")
	errRelayOff = errors.New("the relay path is off")
)

type accessView struct {
	State     string `json:"state"`
	Detail    string `json:"detail"`
	Link      string `json:"link,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}

type recoverResult struct {
	Link      string `json:"link"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}

// access holds the network side of the plugin. It exists only while the core accepts this
// computer: the first check, a repair and the loss of the proof all go through here.
type access struct {
	ready chan struct{}
	ctx   context.Context
	host  *pluginsdk.Host
	bus   *busFeed
	// The count of wrong attempts lives longer than one opening, so a repair does not reset it.
	pairing  *pairing
	attempts attemptBudget
	verifier func(hostBackend) machineVerifier
	revokes  *revokeList

	open atomic.Pointer[app]
	// turn lets one check, repair or reset run at a time. Nothing that draws waits for it.
	turn sync.Mutex

	mu      sync.Mutex
	view    accessView
	witness *witnessRun
	delay   time.Duration
	retry   *time.Timer
}

type witnessRun struct {
	recoverResult
	cancel context.CancelFunc
	done   chan struct{}
}

func newAccess() *access {
	p := newPairing(time.Now)
	return &access{ready: make(chan struct{}), bus: &busFeed{}, pairing: p, attempts: newAttemptBudget(p), verifier: hostBackend.verifier, revokes: &revokeList{}, view: accessView{State: accessRetry}}
}

func (g *access) init(ctx context.Context, h *pluginsdk.Host) error {
	g.ctx, g.host = ctx, h
	g.revokes.load(pluginsdk.StateDir())
	_ = g.check(ctx, machineVerifier.begin)
	g.addSettings(h)
	g.addPeople(h)
	close(g.ready)
	return nil
}

// app is the opened side, or nil while this computer is not accepted.
func (g *access) app() *app {
	a := g.open.Load()
	if a == nil || !a.srv.admitted() {
		return nil
	}
	return a
}

// check asks the core to accept this computer and opens the network side when it does.
func (g *access) check(ctx context.Context, how func(machineVerifier, context.Context) (*machineCheck, error)) error {
	g.turn.Lock()
	defer g.turn.Unlock()
	if g.app() != nil || g.waiting() != nil {
		return nil
	}
	if old := g.open.Load(); old != nil {
		g.drop(old)
	}
	devices := newDeviceStore(g.host, time.Now)
	devices.revokes = g.revokes
	b := hostBackend{host: g.host, paired: devices.index}
	m, err := how(g.verifier(b), ctx)
	var a *app
	if err == nil {
		a, err = openApp(g, m, b, devices)
	}
	if err != nil {
		g.refused(err)
		return err
	}
	g.show(accessView{State: accessReady})
	g.open.Store(a)
	a.start()
	go g.watch(a)
	return nil
}

func (g *access) refused(err error) {
	state := accessState(err)
	g.mu.Lock()
	g.view = accessView{State: state, Detail: err.Error()}
	if state == accessRetry {
		g.delay = min(max(2*g.delay, retryFirst), retryMax)
		if g.retry != nil {
			g.retry.Stop()
		}
		g.retry = time.AfterFunc(g.delay, g.again)
	}
	g.mu.Unlock()
	logEvent("computer check", "state", state, "err", err.Error())
}

func (g *access) again() {
	if g.ctx.Err() == nil && g.check(g.ctx, machineVerifier.begin) == nil {
		g.changed()
	}
}

// accessState tells a failure that can pass by itself, such as a locked Keychain, from an answer.
func accessState(err error) string {
	if errors.Is(err, errWitnessRequired) {
		return accessPhone
	}
	if errors.Is(err, errNoKey) {
		return accessNoKey
	}
	_, answered := errors.AsType[*jsonrpc2.Error](err)
	if answered || errors.Is(err, errAdmission) {
		return accessDenied
	}
	return accessRetry
}

// watch closes everything when the proof of this computer is lost, and then checks it again.
func (g *access) watch(a *app) {
	<-a.tun.ctx.Done()
	if g.ctx.Err() != nil {
		return
	}
	if g.drop(a) {
		a.tun.lost()
		g.show(accessView{State: accessRetry, Detail: errAdmission.Error()})
		g.changed()
		g.again()
	}
}

func (g *access) drop(a *app) bool {
	mine := g.open.CompareAndSwap(a, nil)
	if mine {
		a.close()
	}
	return mine
}

func (g *access) show(v accessView) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.view = v
	if v.State == accessReady {
		g.delay = 0
	}
}

func (g *access) shown() accessView {
	g.mu.Lock()
	defer g.mu.Unlock()
	if w := g.witness; w != nil {
		return accessView{State: accessWaiting, Detail: errWitnessRequired.Error(), Link: w.Link, ExpiresAt: w.ExpiresAt}
	}
	return g.view
}

func (g *access) waiting() *witnessRun {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.witness
}

func (g *access) changed() {
	if _, err := g.host.Publish(g.ctx, changedTopic, struct{}{}); err != nil {
		logf("publish %s: %v", changedTopic, err)
	}
	if err := g.host.Invalidate(g.ctx, "", routeSettings, nil); err != nil {
		logf("draw the settings: %v", err)
	}
}

func (g *access) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	if userOnly[cmd.ID] && (cmd.Agent || cmd.Caller != "") {
		return nil, fmt.Errorf("%w: %s", errUnknownCommand, cmd.ID)
	}
	select {
	case <-g.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if ownerHere[cmd.ID] {
		if !cmd.IsOwnerHere() {
			return nil, fmt.Errorf("%w: %s", errUnknownCommand, cmd.ID)
		}
		return g.run(ctx, cmd.ID)
	}
	if a := g.app(); a != nil {
		return a.command(ctx, cmd)
	}
	if cmd.ID == "remote.status" {
		return g.status(), nil
	}
	return nil, errAdmission
}

// run does what the owner asks on this computer itself. Three of these work while access is closed.
func (g *access) run(ctx context.Context, id string) (any, error) {
	switch id {
	case cmdid.RemoteVerify:
		err := g.check(ctx, machineVerifier.begin)
		g.changed()
		return g.status(), err
	case cmdid.RemoteRecover:
		return g.recover(ctx)
	case cmdid.RemoteReset:
		return g.reset(ctx)
	case cmdid.RemoteCancelInvite:
		if w := g.waiting(); w != nil {
			w.cancel()
			<-w.done
		}
		if a := g.app(); a != nil {
			a.cancelPair(ctx)
		}
		return nil, nil
	}
	a := g.app()
	if a == nil {
		return nil, errAdmission
	}
	return a.pair(ctx, id == cmdid.RemoteReplace)
}

func (g *access) status() status {
	if a := g.app(); a != nil {
		return a.status()
	}
	v := g.shown()
	return status{Error: errAdmission.Error(), Access: v, Listening: []string{}, Hosts: []string{}, OtherMacs: []otherMac{}}
}

// reset makes a new computer out of this one. Old pairings stay behind, and nothing is revoked on the original.
func (g *access) reset(ctx context.Context) (status, error) {
	if g.app() != nil {
		return status{}, errVerified
	}
	if w := g.waiting(); w != nil {
		w.cancel()
		<-w.done
	}
	err := g.check(ctx, machineVerifier.reset)
	g.changed()
	return g.status(), err
}

// recover gives the owner one QR code. On a verified computer it carries the public key, for a phone
// that lost it. Otherwise it leads a phone that was paired before to a place that only confirms this computer:
// a Tailscale address, the relay, or both.
func (g *access) recover(ctx context.Context) (recoverResult, error) {
	if a := g.app(); a != nil {
		key, err := a.tun.key(ctx)
		if err != nil {
			return recoverResult{}, err
		}
		return recoverResult{Link: "clubmate://recover?id=" + queryEscape(a.ident.get().ID) + "&k=" + tunnel.EncodeKey(key.Public())}, nil
	}
	g.turn.Lock()
	defer g.turn.Unlock()
	if w := g.waiting(); w != nil {
		return w.recoverResult, nil
	}
	ways := &witnessWays{opened: make(chan struct{})}
	code := newCode()
	link := "clubmate://witness?c=" + code
	ips, offline := pickTailnet(lookupTailscale(ctx), utunAddrs)
	if offline == nil {
		ways.ln, offline = net.Listen("tcp", netip.AddrPortFrom(ips[0], 0).String())
	}
	if offline == nil {
		at := netip.MustParseAddrPort(ways.ln.Addr().String())
		link += "&h=" + queryEscape(at.Addr().String()) + "&p=" + strconv.Itoa(int(at.Port()))
	}
	run, cancel := context.WithCancel(g.ctx)
	relay, err := relayBefore(ctx, run, g.host)
	if err != nil && offline != nil {
		cancel()
		return recoverResult{}, fmt.Errorf("no phone can reach this computer: %w, and %w", offline, err)
	}
	ways.relay = relay
	w := &witnessRun{cancel: cancel, done: make(chan struct{})}
	w.Link = link
	w.ExpiresAt = time.Now().Add(tunnel.InvitationLifetime).UTC().Format(time.RFC3339)
	opened, failed := ways.opened, make(chan error, 1)
	go func() {
		s := &server{attempts: g.attempts, now: time.Now}
		failed <- s.serveWitness(run, g.verifier(hostBackend{host: g.host}), code, ways)
	}()
	select {
	case <-opened:
	case err := <-failed:
		cancel()
		if ways.ln != nil {
			_ = ways.ln.Close()
		}
		if err == nil {
			err = errAdmission
		}
		if offline != nil {
			err = fmt.Errorf("no phone can reach this computer: %w, and %w", offline, err)
		}
		return recoverResult{}, err
	}
	g.mu.Lock()
	g.witness = w
	g.mu.Unlock()
	go g.finishWitness(w, failed)
	g.changed()
	return w.recoverResult, nil
}

func (g *access) finishWitness(w *witnessRun, ended <-chan error) {
	err := <-ended
	w.cancel()
	logEvent("computer check", "state", "witness ended", "err", fmt.Sprint(err))
	g.mu.Lock()
	g.witness = nil
	g.mu.Unlock()
	close(w.done)
	if g.ctx.Err() == nil {
		_ = g.check(g.ctx, machineVerifier.begin)
		g.changed()
	}
}

// relayBefore is the relay of this computer as it was set before the core accepts it. It makes no sign-up.
func relayBefore(ctx, run context.Context, kv kvStore) (*relayClient, error) {
	var on bool
	if _, err := kv.StorageGet(ctx, tunnelOnKey, &on); err != nil {
		return nil, err
	}
	if !on {
		return nil, errRelayOff
	}
	relay := newRelayClient(run, kv, &http.Client{Timeout: relayTimeout})
	if err := relay.load(ctx); err != nil {
		return nil, err
	}
	if !relay.configured() {
		return nil, errRelayOff
	}
	return relay, nil
}

// witnessWays is one listener on one Tailscale address, a stream to the relay, or both. They end with the context.
type witnessWays struct {
	ln     net.Listener
	relay  *relayClient
	opened chan struct{}
}

func (t *witnessWays) serve(ctx context.Context, d witnessDoors) error {
	failed := make(chan error, 1)
	if t.relay != nil {
		defer t.stream(ctx, d, failed).stop()
	}
	if t.ln == nil {
		return t.wait(ctx, failed)
	}
	srv := newHTTPServer(d.direct)
	srv.BaseContext = func(net.Listener) context.Context { return ctx }
	defer context.AfterFunc(ctx, func() { _ = srv.Close() })()
	close(t.opened)
	err := srv.Serve(t.ln)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// wait holds a stream that is the only way. The first connection decides whether there is a code to show; a later break heals by itself.
func (t *witnessWays) wait(ctx context.Context, first <-chan error) error {
	late := time.NewTimer(witnessDial)
	defer late.Stop()
	select {
	case err := <-first:
		if err != nil {
			return err
		}
	case <-late.C:
		return errRelayUnreachable
	case <-ctx.Done():
		return ctx.Err()
	}
	close(t.opened)
	<-ctx.Done()
	return nil
}

// stream tells first how the first connection ended. It sends no list of tickets: the relay keeps the one it has,
// so each phone that was paired can still come in.
func (t *witnessWays) stream(ctx context.Context, d witnessDoors, first chan<- error) *tunnelClient {
	var tc *tunnelClient
	tell := func() {
		st := tc.status()
		var err error
		if !st.Connected {
			if st.Error == "" {
				return
			}
			err = errors.New(st.Detail)
		}
		select {
		case first <- err:
		default:
		}
	}
	tc = newTunnelClient(ctx, t.relay, nil, nil, d.relay, tell)
	tc.fixed, tc.on, tc.allowed = d.key, true, true
	tc.restart()
	return tc
}

// pickTailnet keeps the addresses of this computer that Tailscale names and that are up now.
func pickTailnet(self tailscaleSelf, up func() ([]netip.Addr, error)) ([]netip.Addr, error) {
	if len(self.ips) == 0 && !self.installed {
		ips, err := up()
		if err == nil && len(ips) == 0 {
			err = noTailnetError{errNoTailnet}
		}
		return ips, err
	}
	if self.reason != "" {
		return nil, noTailnetError{self.reason}
	}
	if len(self.ips) == 0 {
		return nil, noTailnetError{errNoTailnet}
	}
	present, err := up()
	if err != nil {
		return nil, err
	}
	ips := slices.DeleteFunc(slices.Clone(self.ips), func(ip netip.Addr) bool { return !slices.Contains(present, ip) })
	if len(ips) == 0 {
		return nil, noTailnetError{errTailscaleNotUp}
	}
	return ips, nil
}

func (g *access) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	g.bus.took(ev.Seq)
	if a := g.app(); a != nil {
		a.busEvent(ctx, ev)
	}
}

func (g *access) busClosed(ctx context.Context, h *pluginsdk.Host, sub string, cause error) {
	if g.bus.lost(sub) {
		logf("bus subscription closed: %v", cause)
		g.bus.ensure(ctx, h)
	}
}

func (g *access) shutdown(context.Context, *pluginsdk.Host) {
	if w := g.waiting(); w != nil {
		w.cancel()
	}
	if a := g.open.Load(); a != nil {
		a.close()
	}
}

// busFeed is the one subscription of the plugin. It stays when the network side closes and opens again.
type busFeed struct {
	mu      sync.Mutex
	asking  bool
	sub     string
	lastSeq int64
}

func (f *busFeed) took(seq int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSeq = max(f.lastSeq, seq)
}

func (f *busFeed) lost(sub string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	mine := sub == f.sub
	if mine {
		f.sub = ""
	}
	return mine
}

func (f *busFeed) ensure(ctx context.Context, h *pluginsdk.Host) {
	f.mu.Lock()
	if f.sub != "" || f.asking {
		f.mu.Unlock()
		return
	}
	f.asking = true
	after := resumeAfter(f.lastSeq)
	f.mu.Unlock()
	sub, err := h.Subscribe(ctx, subscribePattern, after)
	if err != nil {
		logf("subscribe to bus: %v", err)
	}
	f.mu.Lock()
	f.asking, f.sub = false, sub
	f.mu.Unlock()
}
