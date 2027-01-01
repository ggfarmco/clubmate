package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
)

const (
	listenEnv    = "CLUBMATE_REMOTE_LISTEN"
	logIDLen     = 8
	maxLogValue  = 64
	slowRPC      = 2 * time.Second
	testModeEnv  = "CLUBMATE_TEST_MODE"
	defaultPort  = 47621
	rescanEvery  = 30 * time.Second
	pushTimeout  = time.Minute
	changedTopic = "remote.changed"
	computerKey  = "computer"
	enabledKey   = "enabled.v3"
	portKey      = "port"
	titleBarKey  = "titleBarColour"
)

var (
	logMu   sync.Mutex
	logSink = func(line string) { fmt.Fprintln(os.Stderr, "remote: "+line) }

	errUnknownCommand = errors.New("unknown command")
	errNoPairHost     = errors.New("pairing needs a Tailscale address")
	errBadPort        = errors.New("port must be between 1 and 65535")

	userOnly = map[string]bool{
		"remote.enable":               true,
		"remote.set-port":             true,
		"remote.pair":                 true,
		"remote.cancel-pair":          true,
		"remote.revoke":               true,
		"remote.set-push-relay":       true,
		"remote.report-upload":        true,
		"remote.set-report-inbox":     true,
		"remote.metrics-read":         true,
		"remote.set-tunnel":           true,
		"remote.tunnel-rotate":        true,
		"remote.dismiss-offer":        true,
		"remote.offer":                true,
		"remote.set-name":             true,
		"remote.set-colour":           true,
		"remote.set-title-bar-colour": true,
		"remote.push-rule":            true,
	}

	// ownerHere are the commands that open or repair access. Only the owner at this computer runs them.
	ownerHere = map[string]bool{
		cmdid.RemoteVerify:       true,
		cmdid.RemoteRecover:      true,
		cmdid.RemoteReset:        true,
		cmdid.RemoteInvite:       true,
		cmdid.RemoteReplace:      true,
		cmdid.RemoteCancelInvite: true,
	}
)

// app is the network side of the plugin for one accepted computer. Its parts do not change after openApp.
type app struct {
	ctx  context.Context
	stop context.CancelFunc
	bus  *busFeed
	host *pluginsdk.Host
	srv  *server
	// peoplePages are the workspaces whose people were shown since the start.
	peoplePages sync.Map
	ln          *listeners
	// edge takes what a proxy on this computer brings from public, an https address.
	edge      *listeners
	public    string
	publicErr string
	ident     *identity
	rep       *reports
	tun       *tunnelClient

	enableMu sync.Mutex
	seedMu   sync.Mutex

	store     kvStore
	seedEvery time.Duration
	seedFor   time.Duration

	mu       sync.Mutex
	enabled  bool
	titleBar bool
	port     int
	dns      string
	tsIPs    []netip.Addr
	tsReason string
	tsCLI    bool
	upAddrs  func() ([]netip.Addr, error)
}

type status struct {
	Enabled        bool          `json:"enabled"`
	Port           int           `json:"port"`
	Listening      []string      `json:"listening"`
	Hosts          []string      `json:"hosts"`
	Error          string        `json:"error"`
	Computer       computer      `json:"computer"`
	SystemName     string        `json:"systemName"`
	TitleBarColour bool          `json:"titleBarColour"`
	OtherMacs      []otherMac    `json:"otherMacs"`
	TitleDot       bool          `json:"titleDot"`
	Push           bool          `json:"push"`
	ReportRelay    string        `json:"reportRelay"`
	Relay          relayView     `json:"relay"`
	Tunnel         tunnelStatus  `json:"tunnel"`
	Tailnet        tailnetView   `json:"tailnet"`
	PairReady      bool          `json:"pairReady"`
	PairHint       string        `json:"pairHint"`
	Companion      companionView `json:"companion"`
	HTTPS          string        `json:"https"`
	Access         accessView    `json:"access"`
}

const (
	tailnetOK    = "ok"
	tailnetOff   = "off"
	tailnetError = "error"

	severityOK    = "ok"
	severityNote  = "note"
	severityWarn  = "warn"
	severityError = "error"
)

type tailnetView struct {
	State    string `json:"state"`
	Severity string `json:"severity"`
	Detail   string `json:"detail"`
}

type otherMac struct {
	Name    string   `json:"name"`
	Colour  string   `json:"colour"`
	Devices []string `json:"devices"`
}

type deviceView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Model     string    `json:"model"`
	PairedAt  time.Time `json:"pairedAt"`
	LastSeen  time.Time `json:"lastSeen"`
	Connected bool      `json:"connected"`
	Path      string    `json:"path"`
	Push      bool      `json:"push"`
	Macs      []macInfo `json:"macs"`
	App       *phoneApp `json:"app,omitempty"`
	// Person and Role are of the device of a guest: whose it is, and what they may do here.
	Person string `json:"person,omitempty"`
	Role   string `json:"role,omitempty"`
}

type enableArgs struct {
	Enabled bool `json:"enabled"`
}

type portArgs struct {
	Port int `json:"port"`
}

type colourArgs struct {
	Colour string `json:"colour"`
}

type nameArgs struct {
	Name string `json:"name"`
}

type revokeArgs struct {
	Device string `json:"device"`
}

type relayArgs struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type pushRelayArgs struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	Auto  bool   `json:"auto"`
}

func main() {
	g := newAccess()
	pluginsdk.Main(pluginsdk.Plugin{Init: g.init, Command: g.command, BusEvent: g.busEvent, BusClosed: g.busClosed, Shutdown: g.shutdown})
}

func openApp(g *access, m *machineCheck, b hostBackend, devices *deviceStore) (_ *app, err error) {
	h := g.host
	ctx, stop := context.WithCancel(g.ctx)
	defer func() {
		if err != nil {
			stop()
		}
	}()
	a := &app{ctx: ctx, stop: stop, bus: g.bus, host: h, store: h, seedEvery: seedEvery, seedFor: seedFor}
	system := computerName(ctx)
	comp, err := loadComputer(ctx, h, h.Computer, system, computerModel(ctx))
	if err != nil {
		return nil, err
	}
	if err := devices.load(ctx); err != nil {
		return nil, err
	}
	var enabled bool
	if _, err := h.StorageGet(ctx, enabledKey, &enabled); err != nil {
		return nil, err
	}
	port := defaultPort
	if _, err := h.StorageGet(ctx, portKey, &port); err != nil {
		return nil, err
	}
	titleBar := true
	if _, err := h.StorageGet(ctx, titleBarKey, &titleBar); err != nil {
		return nil, err
	}
	a.enabled, a.port, a.titleBar = enabled, port, titleBar
	companion := newCompanionStore(h)
	if err := companion.load(ctx); err != nil {
		return nil, err
	}
	if len(devices.owners()) > 0 {
		if _, err := companion.paired(ctx); err != nil {
			return nil, err
		}
	}
	a.ident = &identity{kv: h, rename: h.Computer, publish: a.publish, system: system, comp: comp}
	relay := newRelayClient(ctx, h, &http.Client{Timeout: relayTimeout})
	relay.dir = pluginsdk.StateDir()
	relay.changed = a.changed
	relay.onSigned = a.relaySigned
	if err := relay.load(ctx); err != nil {
		logf("load push relay: %v", err)
	}
	a.rep = newReports(relay, h, &http.Client{Timeout: reportTimeout}, pluginsdk.StateDir(), time.Now)
	a.srv = &server{
		access:    func() bool { return ctx.Err() == nil },
		backend:   b,
		ask:       h.Call,
		attempts:  g.attempts,
		devices:   devices,
		companion: companion,
		pairing:   g.pairing,
		hub:       newHub(a.changed),
		identity:  a.ident,
		relay:     relay,
		requests:  newRequestLog(h, time.Now),
		dial:      dialCore,
		presence:  newPresence(os.Getenv),
		quiet:     newQuietLog(h, time.Now),
		returns:   &returnTracker{kv: h, publish: a.publishReturn},
		changed:   a.changed,
		joining:   a.joining,
		watching:  a.watching,
		ping:      pingInterval,
		now:       time.Now,
	}
	if os.Getenv(testModeEnv) != "1" {
		a.srv.startedAt = time.Now()
	}
	a.ln = newListeners(h.Own("serve the apps of this person"), a.srv.directHandler(proxyConfig{}, a.srv.handler()), os.Getenv(listenEnv), a.scanAddrs)
	entry, public, err := publicEntry(os.Getenv)
	if err != nil {
		logf("the https address is off: %v", err)
		a.publicErr = err.Error()
	}
	if public != "" {
		a.public = public
		a.edge = newListeners(h.Own("serve the apps of this person"), a.srv.directHandler(entry, a.srv.handler()), entry.Listen.String(), nil)
	}
	a.tun = newTunnelClient(ctx, relay, h, newKeyStore(comp.ID), a.srv.relayHandler(), a.changed)
	a.tun.machine = m
	a.tun.allowed = enabled
	a.tun.tickets = a.srv.ticketSet
	a.tun.sess.classify = a.srv.ticketKind
	a.srv.tun = a.tun
	return a, nil
}

// start opens the doors after everything behind them is in place.
func (a *app) start() {
	a.srv.resumeRevokes()
	if err := a.tun.load(a.ctx); err != nil {
		logf("load tunnel: %v", err)
	}
	a.bus.ensure(a.ctx, a.host)
	a.srv.relay.setAccess(a.enabled)
	if a.enabled {
		a.activate(a.ctx)
		a.srv.relay.ensure()
	}
	go a.rescanLoop(a.ctx)
	go a.srv.requests.pruneLoop(a.ctx)
	go a.seedPushTriggers(a.ctx)
	go a.escalateLoop(a.ctx)
}

// close ends every path from outside. The switch of the owner stays as it was. The open lines
// end first, since a change of the switch can hold the lock for some seconds.
func (a *app) close() {
	a.stop()
	a.srv.hub.closeAll()
	a.enableMu.Lock()
	defer a.enableMu.Unlock()
	a.shut()
	a.tun.stop()
	a.srv.relay.setAccess(false)
}

func (a *app) shut() {
	a.srv.pairing.cancel()
	a.ln.stop()
	if a.edge != nil {
		a.edge.stop()
	}
	a.srv.hub.closeAll()
}

func (a *app) command(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if run, ok := deviceCommands[cmd.ID]; ok {
		d, err := a.srv.callingDevice(cmd)
		if err != nil {
			return nil, err
		}
		return run(a.srv, ctx, d, cmd.Args)
	}
	switch cmd.ID {
	case "remote.status":
		return a.status(), nil
	case "remote.enable":
		var args enableArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		if err := a.setEnabled(ctx, args.Enabled); err != nil {
			return nil, err
		}
		return a.status(), nil
	case "remote.push-rule":
		if !cmd.IsOwnerHere() {
			return nil, fmt.Errorf("%w: %s", errUnknownCommand, cmd.ID)
		}
		var args pushRuleArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return a.pushRule(ctx, cmd.WorkspaceID, args)
	case "remote.set-port":
		var args portArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		if err := a.setPort(ctx, args.Port); err != nil {
			return nil, err
		}
		return a.status(), nil
	case "remote.set-colour":
		var args colourArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		if _, err := a.ident.setColour(ctx, args.Colour); err != nil {
			return nil, err
		}
		return a.status(), nil
	case "remote.set-name":
		var args nameArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		if _, err := a.ident.setName(ctx, args.Name); err != nil {
			return nil, err
		}
		return a.status(), nil
	case "remote.set-title-bar-colour":
		var args enableArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		if err := a.setTitleBar(ctx, args.Enabled); err != nil {
			return nil, err
		}
		return a.status(), nil
	case "remote.pair":
		return a.pair(ctx, false)
	case "remote.offer":
		moved, err := a.srv.companion.offer(ctx)
		if err != nil {
			return nil, err
		}
		if moved {
			a.changed()
		}
		return a.status(), nil
	case "remote.dismiss-offer":
		moved, err := a.srv.companion.dismiss(ctx)
		if err != nil {
			return nil, err
		}
		if moved {
			a.changed()
		}
		return a.status(), nil
	case cmdid.RemoteBoardAccess:
		var args contract.BoardAccess
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, a.giveBoard(ctx, cmd.By, cmd.WorkspaceID, args)
	case "remote.cancel-pair":
		a.cancelPair(ctx)
		return nil, nil
	case "remote.devices":
		return a.named(ctx, cmd.By), nil
	case "remote.revoke":
		var args revokeArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, a.srv.revoke(ctx, args.Device)
	case "remote.push":
		var args pushArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		args.agent = cmd.Agent
		a.mu.Lock()
		enabled := a.enabled
		a.mu.Unlock()
		ctx, cancel := context.WithTimeout(ctx, pushTimeout)
		defer cancel()
		return a.srv.pushCommand(ctx, cmd.WorkspaceID, enabled, args)
	case "remote.set-push-relay":
		var args pushRelayArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		if err := a.setPushRelay(ctx, args); err != nil {
			return nil, err
		}
		return a.status(), nil
	case "remote.set-tunnel":
		var args tunnelArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		if err := a.tun.configure(ctx, args.On); err != nil {
			return nil, err
		}
		return a.status(), nil
	case "remote.tunnel-rotate":
		if err := a.rotate(ctx); err != nil {
			return nil, err
		}
		return a.status(), nil
	case "remote.report-upload":
		var args reportUploadArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return a.rep.upload(ctx, args.Path)
	case "remote.set-report-inbox":
		var args relayArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, a.rep.setInbox(ctx, args.URL, args.Token)
	case "remote.metrics-read":
		if !readsMetrics(cmd.Via) {
			return nil, fmt.Errorf("%w: %s", errUnknownCommand, cmd.ID)
		}
		var args metricsReadArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return a.rep.readMetrics(ctx, args)
	case "remote.reports-fetch":
		return a.rep.fetch(ctx)
	case "remote.reports-done":
		var args reportsDoneArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, a.rep.done(args.IDs)
	}
	return nil, fmt.Errorf("%w: %s", errUnknownCommand, cmd.ID)
}

func readsMetrics(via string) bool {
	return via == "" || via == "core" || via == "metrics"
}

func (a *app) busEvent(ctx context.Context, ev pluginsdk.Event) {
	a.mu.Lock()
	enabled := a.enabled
	a.mu.Unlock()
	if ev.Topic == workspaceCreatedTopic || ev.Topic == workspaceDeletedTopic {
		a.workspaceEvent(ctx, ev)
		return
	}
	if ev.Topic == contract.TopicPeopleChanged {
		a.peopleMoved()
		go a.srv.peopleChanged(a.ctx)
		return
	}
	if ev.Topic == contract.TopicClientState {
		var st contract.ClientState
		if json.Unmarshal(ev.Payload, &st) == nil {
			a.srv.hub.tell(st)
		}
		return
	}
	if c, ok := resolvedChange(ev); ok {
		go a.srv.quiet.resolved(a.ctx, c)
	}
	if enabled && ev.Topic == agentsChangedTopic && a.srv.relay.configured() {
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, pushTimeout)
			defer cancel()
			a.srv.push(ctx, ev)
		}()
	}
}

func (a *app) cancelPair(ctx context.Context) {
	a.srv.pairing.cancel()
	_ = a.srv.syncTickets(ctx)
}

// rotate makes a new machine key. An open change of a device names the old key, so it ends first.
// TryLock lets other devices go on meanwhile: a waiting Lock would stop them all behind one silent call.
func (a *app) rotate(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, rotateWait)
	defer cancel()
	wait, stop := context.WithTimeout(ctx, rotateWait/2)
	defer stop()
	for !a.srv.changes.TryLock() {
		if !pluginsdk.Sleep(wait, rotatePoll) {
			return errChanging
		}
	}
	defer a.srv.changes.Unlock()
	if a.srv.changing() {
		return errChanging
	}
	return a.tun.rotate(ctx)
}

// pair makes a link that gives one device the rights of the owner. With replaces it also takes a device that is paired already.
func (a *app) pair(ctx context.Context, replaces bool) (pairResult, error) {
	a.enableMu.Lock()
	defer a.enableMu.Unlock()
	if err := a.setEnabledLocked(ctx, true); err != nil {
		return pairResult{}, err
	}
	key, err := a.tun.key(ctx)
	if err != nil {
		return pairResult{}, err
	}
	route, err := a.tun.pairInfo(ctx)
	if err != nil {
		return pairResult{}, err
	}
	st := a.status()
	hosts := linkHosts(st)
	if route == nil && len(hosts) == 0 {
		return pairResult{}, fmt.Errorf("%w: %s", errNoPairHost, cmp.Or(st.Error, errNoTailnet))
	}
	code, ticket, expires := a.srv.pairing.issue(replaces)
	var relay *linkRelay
	if route != nil {
		relay = &linkRelay{URL: route.URL, KID: route.KID, Ticket: ticket}
		if err := a.srv.syncTickets(ctx); err != nil && len(hosts) == 0 {
			a.srv.pairing.cancel()
			return pairResult{}, fmt.Errorf("the relay did not take the pairing ticket: %w", err)
		}
	}
	return pairResult{Link: pairLink(linkPair, code, hosts, st.Port, a.ident.get(), expires, tunnel.EncodeKey(key.Public()), relay), Code: code, ExpiresAt: expires.UTC().Format(time.RFC3339), Relay: relay != nil}, nil
}

func linkHosts(st status) []string {
	if st.HTTPS == "" {
		return st.Hosts
	}
	return append(st.Hosts, st.HTTPS)
}

func (a *app) setPushRelay(ctx context.Context, args pushRelayArgs) error {
	relay := a.srv.relay
	if args.Auto {
		if args.URL != "" || args.Token != "" {
			return errSignupAutoArgs
		}
		if err := relay.setAuto(ctx); err != nil {
			return err
		}
		relay.ensure()
	} else if err := relay.configure(ctx, args.URL, args.Token); err != nil {
		return err
	}
	a.tun.restart()
	return nil
}

func (a *app) relaySigned(ctx context.Context) {
	a.tun.defaultOn(ctx)
	a.tun.restart()
}

func (a *app) setEnabled(ctx context.Context, enabled bool) error {
	a.enableMu.Lock()
	defer a.enableMu.Unlock()
	return a.setEnabledLocked(ctx, enabled)
}

func (a *app) setEnabledLocked(ctx context.Context, enabled bool) error {
	if !a.srv.admitted() {
		return errAdmission
	}
	a.mu.Lock()
	was := a.enabled
	a.mu.Unlock()
	if was == enabled {
		if enabled && a.ln.refresh() {
			a.changed()
		}
		return nil
	}
	if err := a.host.StorageSet(ctx, enabledKey, enabled); err != nil {
		return err
	}
	if enabled {
		a.activate(ctx)
	} else {
		a.shut()
	}
	a.mu.Lock()
	a.enabled = enabled
	a.mu.Unlock()
	if a.tun != nil {
		a.tun.allow(enabled)
	}
	a.srv.relay.setAccess(enabled)
	if enabled {
		a.srv.relay.resume(ctx)
		a.srv.relay.ensure()
	}
	a.changed()
	return nil
}

func (a *app) setPort(ctx context.Context, port int) error {
	if port < 1 || port > math.MaxUint16 {
		return errBadPort
	}
	a.enableMu.Lock()
	defer a.enableMu.Unlock()
	a.mu.Lock()
	was, enabled := a.port, a.enabled
	a.mu.Unlock()
	if !a.srv.admitted() {
		return errAdmission
	}
	if was == port {
		return nil
	}
	if err := a.host.StorageSet(ctx, portKey, port); err != nil {
		return err
	}
	a.mu.Lock()
	a.port = port
	a.mu.Unlock()
	if enabled {
		a.srv.pairing.cancel()
		_ = a.srv.syncTickets(ctx)
		a.srv.hub.closeAll()
		a.ln.restart(port)
	}
	a.changed()
	return nil
}

func (a *app) setTitleBar(ctx context.Context, enabled bool) error {
	if err := a.host.StorageSet(ctx, titleBarKey, enabled); err != nil {
		return err
	}
	a.mu.Lock()
	a.titleBar = enabled
	a.mu.Unlock()
	a.changed()
	return nil
}

func (a *app) activate(ctx context.Context) {
	a.mu.Lock()
	port := a.port
	a.mu.Unlock()
	a.bus.ensure(ctx, a.host)
	a.refreshTailscale(ctx)
	a.ln.start(port)
	if err := a.ln.state().err; err != "" {
		logf("not listening on every address: %s", err)
	}
	if a.edge != nil {
		a.edge.start(port)
	}
}

func (a *app) rescanLoop(ctx context.Context) {
	tick := time.NewTicker(rescanEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.mu.Lock()
		enabled := a.enabled
		a.mu.Unlock()
		a.bus.ensure(ctx, a.host)
		a.srv.resumeRevokes()
		if !enabled {
			continue
		}
		before := a.dnsName()
		a.refreshTailscale(ctx)
		if a.ln.refresh() || before != a.dnsName() {
			a.changed()
		}
	}
}

func (a *app) refreshTailscale(ctx context.Context) {
	if a.ln.override != "" {
		return
	}
	a.setTailscale(lookupTailscale(ctx))
}

func (a *app) setTailscale(self tailscaleSelf) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tsCLI = self.installed
	if !self.failed {
		a.dns, a.tsIPs, a.tsReason = self.dns, self.ips, self.reason
	}
}

func (a *app) scanAddrs() ([]netip.Addr, error) {
	a.mu.Lock()
	ips, reason, cli, up := slices.Clone(a.tsIPs), a.tsReason, a.tsCLI, a.upAddrs
	a.mu.Unlock()
	if up == nil {
		up = utunAddrs
	}
	return pickTailnet(tailscaleSelf{ips: ips, reason: reason, installed: cli}, up)
}

func (a *app) status() status {
	paired := a.srv.devices.owners()
	others := otherMacs(paired)
	a.mu.Lock()
	st := status{
		Enabled:        a.enabled,
		Port:           a.port,
		Listening:      []string{},
		Hosts:          []string{},
		Computer:       a.ident.get(),
		SystemName:     a.ident.system,
		TitleBarColour: a.titleBar,
		OtherMacs:      others,
		TitleDot:       a.titleBar && len(others) > 0,
		Push:           a.srv.relay.configured(),
		ReportRelay:    a.srv.relay.reportHost(),
	}
	dns := a.dns
	a.mu.Unlock()
	st.Relay = a.srv.relay.view(st.Enabled)
	if a.tun != nil {
		st.Tunnel = a.tun.status()
	}
	offline := false
	if st.Enabled {
		ls := a.ln.state()
		st.Port, st.Error, offline = ls.port, ls.err, ls.offline
		if len(ls.listening) > 0 {
			st.Listening = ls.listening
			if dns != "" {
				st.Hosts = append(st.Hosts, dns)
			}
			st.Hosts = append(st.Hosts, ls.hosts...)
		}
	}
	entryErr := a.publicErr
	if st.Enabled && a.edge != nil {
		if es := a.edge.state(); len(es.listening) > 0 {
			st.HTTPS = a.public
		} else {
			entryErr = es.err
		}
	}
	st.Access = accessView{State: accessReady}
	st.PairReady = len(st.Hosts) > 0 || st.HTTPS != "" || st.Tunnel.State == tunnelConnected
	if st.Enabled && !st.PairReady {
		st.PairHint = pairHint(st)
	}
	st.Tailnet = tailnetState(st, offline)
	if entryErr != "" {
		st.Error = entryErr // The owner set this entry by hand, so it goes before a missing tailnet.
	}
	st.Companion = companionState(a.srv.companion.get(), len(paired), st)
	return st
}

func pairHint(st status) string {
	reason := cmp.Or(st.Error, errNoTailnet)
	switch st.Tunnel.State {
	case tunnelConnecting:
		return "No Tailscale address (" + reason + "); the relay path is still connecting."
	case tunnelError:
		return "No Tailscale address (" + reason + ") and the relay path is down: " + st.Tunnel.Detail
	}
	return "No Tailscale address (" + reason + "). Turn on the relay path to pair without Tailscale."
}

func tailnetState(st status, offline bool) tailnetView {
	if !st.Enabled {
		return tailnetView{State: tailnetOff, Severity: severityNote, Detail: "Off"}
	}
	if len(st.Listening) > 0 {
		if st.Error != "" {
			return tailnetView{State: tailnetError, Severity: severityWarn, Detail: st.Error}
		}
		return tailnetView{State: tailnetOK, Severity: severityOK, Detail: "Listening on " + listenAddress(st)}
	}
	if !offline && st.Error != "" {
		severity := severityError
		if st.Tunnel.State == tunnelConnected {
			severity = severityWarn
		}
		return tailnetView{State: tailnetError, Severity: severity, Detail: st.Error}
	}
	reason := sentence(cmp.Or(st.Error, errNoTailnet))
	switch st.Tunnel.State {
	case tunnelConnected:
		return tailnetView{State: tailnetOff, Severity: severityNote, Detail: reason + ". Phones connect through the relay."}
	case tunnelConnecting:
		return tailnetView{State: tailnetOff, Severity: severityWarn, Detail: reason + ". The relay path is still connecting."}
	}
	return tailnetView{State: tailnetOff, Severity: severityError, Detail: reason + "."}
}

func listenAddress(st status) string {
	if len(st.Hosts) == 0 {
		return st.Listening[0]
	}
	return net.JoinHostPort(st.Hosts[0], strconv.Itoa(st.Port))
}

func sentence(s string) string {
	return strings.ToUpper(s[:1]) + s[1:]
}

func (a *app) devices() []deviceView {
	list := a.srv.devices.list()
	out := make([]deviceView, 0, len(list))
	for _, d := range list {
		out = append(out, a.viewOf(d))
	}
	return out
}

// named is devices with whose each one is. A core that does not answer leaves the names out: the list has to open, so that a device can be revoked.
func (a *app) named(ctx context.Context, by contract.Subject) []deviceView {
	out, list := a.devices(), a.srv.devices.list()
	guests := map[string]string{}
	for _, d := range list {
		if d.guest() {
			guests[d.ID] = d.Person
		}
	}
	if len(guests) == 0 {
		return out
	}
	names, access := a.guests(ctx, by)
	for i := range out {
		if id := guests[out[i].ID]; id != "" {
			out[i].Person, out[i].Role = cmp.Or(names[id], "A guest"), guestRole(access[id])
		}
	}
	return out
}

// guests reads the people of each workspace: their names, and their access.
func (a *app) guests(ctx context.Context, by contract.Subject) (map[string]string, map[string][]contract.Grant) {
	ctx, cancel := context.WithTimeout(ctx, guestsWait)
	defer cancel()
	names, access := map[string]string{}, map[string][]contract.Grant{}
	spaces, err := a.srv.backend.Workspaces(ctx)
	for _, ws := range spaces {
		var list contract.InviteList
		if list, err = askOnce[contract.InviteList](ctx, a.srv.ask, contract.MethodInviteList, contract.InviteListParams{By: &by, Workspace: ws.ID}); err != nil {
			break
		}
		for _, p := range list.People {
			names[p.ID] = p.Name
			access[p.ID] = append(access[p.ID], p.Access)
		}
	}
	if err != nil {
		logEvent("devices", "step", "people", "err", err.Error())
		clear(access)
	}
	return names, access
}

func (a *app) viewOf(d device) deviceView {
	return deviceView{ID: d.ID, Name: d.Name, Model: d.Model, PairedAt: wireTime(d.PairedAt), LastSeen: wireTime(d.LastSeen), Connected: a.srv.hub.connected(d.ID), Path: a.srv.hub.path(d.ID), Push: d.PushToken != "", Macs: lists.NonNil(d.Macs), App: d.App}
}

func (a *app) dnsName() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.dns
}

func (a *app) changed() {
	a.publish(changedTopic, struct{}{})
	if err := a.host.Invalidate(a.ctx, "", routeSettings, nil); err != nil {
		logf("draw the settings: %v", err)
	}
	a.peopleMoved()
}

// peopleMoved draws each open page of people again: it shows who has access and whose device is connected.
func (a *app) peopleMoved() {
	a.peoplePages.Range(func(workspace, _ any) bool {
		a.joining(workspace.(string))
		return true
	})
}

func (a *app) joining(workspace string) {
	if err := a.host.Invalidate(a.ctx, workspace, routePeople, nil); err != nil {
		logf("draw the people: %v", err)
	}
}

func (a *app) watching(w contract.RemoteWatching) {
	a.publish(contract.TopicRemoteWatching, w)
}

func (a *app) publish(topic string, payload any) {
	if _, err := a.host.Publish(a.ctx, topic, payload); err != nil {
		logf("publish %s: %v", topic, err)
	}
}

func otherMacs(devices []device) []otherMac {
	slices.SortStableFunc(devices, func(a, b device) int { return b.LastSeen.Compare(a.LastSeen) })
	out := []otherMac{}
	for _, d := range devices {
		for _, m := range d.Macs {
			i := slices.IndexFunc(out, func(o otherMac) bool { return o.Name == m.Name })
			if i < 0 {
				out = append(out, otherMac{Name: m.Name, Colour: m.Colour})
				i = len(out) - 1
			}
			if !slices.Contains(out[i].Devices, d.Name) {
				out[i].Devices = append(out[i].Devices, d.Name)
			}
		}
	}
	slices.SortFunc(out, func(a, b otherMac) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func resumeAfter(lastSeq int64) int64 {
	if lastSeq <= 0 {
		return math.MaxInt64
	}
	return lastSeq
}

func wireTime(t time.Time) time.Time {
	return t.UTC().Truncate(time.Second)
}

func logf(format string, args ...any) {
	logLine(fmt.Sprintf(format, args...))
}

func logEvent(event string, kv ...string) {
	var b strings.Builder
	b.WriteString(event)
	for i := 0; i+1 < len(kv); i += 2 {
		b.WriteString(" " + kv[i] + "=" + logValue(kv[i+1]))
	}
	logLine(b.String())
}

func logLine(line string) {
	logMu.Lock()
	sink := logSink
	logMu.Unlock()
	sink(line)
}

func logValue(v string) string {
	if v == "" {
		return "-"
	}
	v = strings.Map(func(r rune) rune {
		if r <= ' ' || r == '=' || r == 0x7f || !unicode.IsPrint(r) {
			return '_'
		}
		return r
	}, v)
	if runes := []rune(v); len(runes) > maxLogValue {
		return string(runes[:maxLogValue])
	}
	return v
}

func logID(id string) string {
	if runes := []rune(id); len(runes) > logIDLen {
		return string(runes[:logIDLen])
	}
	return id
}
