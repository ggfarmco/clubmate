package resources

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/internal/proc"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/hostload"
	"clubmate/plugins/agents/internal/turntimes"
)

const (
	configKey = "slots.config"
	stateKey  = "slots.state"

	StateNone    = "none"
	stateWait    = "wait"
	StateGranted = "granted"
	StateDenied  = "denied"

	pauseMax    = time.Hour
	waitGrain   = 100 * time.Millisecond
	cpuStep     = 5
	requestKind = "sr"
	stepKind    = "ss"

	whyCount     = "%d of %d in use"
	whyCPU       = "CPU %.0f %% > %g %%"
	whyMemory    = "%.1f GB free < %g GB"
	whySettle    = "settle pause, %s of %s"
	WhyPause     = "%s runs"
	staleText    = "[Clubmate slots] this slot request was made before the agent restarted, so it is dropped. Run the command again."
	deniedFormat = turntimes.SlotRefusal + "%s slot in %s: %s. %sRun it again later, or end your turn and tell the user."
	byFormat     = "%d of %d in use by %s"
	simFormat    = "Booted simulators: %s; shut one down that you don't use (scripts/sim.sh down <name>). "
	pausedFormat = turntimes.SlotRefusal + "%s slot in %s: %s on this Mac, so new heavy commands wait until it ends. Run the command again: it waits on."
	nobody       = "nobody"
)

var (
	errUnknown = errors.New("no such slot holder")

	deniedPattern = regexp.MustCompile(`\[Clubmate slots\] no (\S+) slot in ([^:]+):`)
	simUpTarget   = regexp.MustCompile(`\bsim\.sh\s+up\s+([^\s;&|]+)`)
	simBootTarget = regexp.MustCompile(`\bsimctl\s+boot\s+([^\s;&|]+)`)
)

type Store interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, value any) error
}

type Sessions interface {
	Attached(session string) time.Time
	Live(session string, agent time.Time) bool
	Holds(session string, since time.Time, task string) bool
	Title(session string) (title, workspace string, known bool)
	Waited(session string, d time.Duration)
}

type Setup struct {
	Store    Store
	Sessions Sessions
	Enabled  bool
	Poll     time.Duration
	Silent   time.Duration
	Tick     time.Duration
	Limit    time.Duration
	Changed  func()
	Moved    func()
	Left     func(session, call string, from, to time.Time)
	Report   func(what string, err error)
}

type Holder struct {
	ID       string    `json:"id"`
	Request  string    `json:"request"`
	Kind     string    `json:"kind"`
	Session  string    `json:"session,omitempty"`
	Call     string    `json:"call,omitempty"`
	Task     string    `json:"task,omitempty"`
	Step     bool      `json:"step,omitempty"`
	Label    string    `json:"label,omitempty"`
	PID      int       `json:"pid,omitempty"`
	PIDStart time.Time `json:"pidStart,omitzero"`
	Command  string    `json:"command,omitempty"`
	Asked    time.Time `json:"asked,omitzero"`
	Since    time.Time `json:"since"`
}

type Waiter struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Rest     []string  `json:"rest,omitempty"`
	Session  string    `json:"session,omitempty"`
	By       string    `json:"by,omitempty"`
	Call     string    `json:"call,omitempty"`
	Step     bool      `json:"step,omitempty"`
	Label    string    `json:"label,omitempty"`
	Command  string    `json:"command,omitempty"`
	Target   string    `json:"target,omitempty"`
	Since    time.Time `json:"since"`
	LastPoll time.Time `json:"lastPoll"`
	Agent    time.Time `json:"agent,omitzero"`
	Why      string    `json:"why,omitempty"`
}

type pause struct {
	Label    string    `json:"label"`
	PID      int       `json:"pid"`
	PIDStart time.Time `json:"pidStart"`
	Since    time.Time `json:"since"`
}

type state struct {
	Holders   []Holder             `json:"holders"`
	Waiters   []Waiter             `json:"waiters"`
	Pauses    []pause              `json:"pauses,omitempty"`
	LastGrant map[string]time.Time `json:"lastGrant,omitempty"`
}

type Board struct {
	mu       sync.Mutex
	cfg      Config
	st       state
	res      map[string]*regexp.Regexp
	owned    map[string]bool
	stale    map[string]bool
	wake     chan struct{}
	gen      uint64
	saveMu   sync.Mutex
	saved    uint64
	host     hostload.Load
	store    Store
	sessions Sessions
	changed  func()
	moved    func()
	left     func(session, call string, from, to time.Time)
	leaving  []goneWait
	report   func(what string, err error)
	poll     time.Duration
	silent   time.Duration
	tick     time.Duration
	limit    time.Duration
	shown    float64
	minutes  string
	unread   bool
	whyMoved bool
}

type goneWait struct {
	session string
	call    string
	from    time.Time
	to      time.Time
	over    bool
	step    bool
}

type Answer struct {
	State   string `json:"state"`
	Request string `json:"request,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Place   int    `json:"place,omitempty"`
	Of      int    `json:"of,omitempty"`
	Why     string `json:"why,omitempty"`
	Text    string `json:"text,omitempty"`
}

func (b *Board) Load(ctx context.Context, setup Setup) {
	b.store, b.sessions, b.changed, b.moved, b.left, b.report = setup.Store, setup.Sessions, setup.Changed, setup.Moved, setup.Left, setup.Report
	b.host = hostload.New()
	b.poll, b.silent, b.tick, b.limit = setup.Poll, setup.Silent, setup.Tick, setup.Limit
	cfg := defaultConfig(runtime.NumCPU())
	cfg.Enabled = setup.Enabled
	var stored Config
	if found, err := b.store.StorageGet(ctx, configKey, &stored); err != nil {
		b.report("read the slot config", err)
	} else if found {
		if _, err := stored.Validate(); err == nil {
			cfg = stored
		} else {
			b.report("the stored slot config", err)
		}
	}
	res, _ := cfg.Validate()
	b.mu.Lock()
	b.cfg, b.res, b.owned, b.wake = cfg, res, map[string]bool{}, make(chan struct{})
	b.mu.Unlock()
}

func (b *Board) Restore(ctx context.Context) {
	var st state
	found, err := b.store.StorageGet(ctx, stateKey, &st)
	b.adopt(ctx, st, found, err)
}

func (b *Board) adopt(ctx context.Context, st state, found bool, err error) {
	if err != nil {
		if !found {
			b.mu.Lock()
			first := !b.unread
			b.unread = true
			b.mu.Unlock()
			if first {
				b.report("read the slot state", err)
			}
			return
		}
		b.report("decode the slot state", err)
		st = state{}
	}
	b.mu.Lock()
	b.stale = map[string]bool{}
	for _, w := range st.Waiters {
		b.stale[w.ID] = true
		b.leaveLocked(w, w.LastPoll, true)
	}
	st.Waiters = b.st.Waiters
	st.Pauses = append(st.Pauses, b.st.Pauses...)
	b.st = st
	b.unread = false
	b.settleLocked(time.Now())
	b.touchLocked()
	b.mu.Unlock()
	b.save(ctx)
}

func (b *Board) Enabled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg.Enabled
}

func (b *Board) WaitLimit() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return time.Duration(b.cfg.MaxWait)
}

func (b *Board) Config() Config {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg.Clone()
}

func (b *Board) SetConfig(ctx context.Context, cfg Config) (hooksStale, turnedOn bool, err error) {
	cfg = cfg.Clone()
	res, err := cfg.Validate()
	if err != nil {
		return false, false, err
	}
	if err := b.store.StorageSet(ctx, configKey, cfg); err != nil {
		return false, false, err
	}
	b.mu.Lock()
	before := b.cfg
	b.cfg, b.res = cfg, res
	if !cfg.Enabled {
		for _, w := range b.st.Waiters {
			b.leaveLocked(w, time.Now(), true)
		}
		b.st.Waiters = nil
	}
	b.settleLocked(time.Now())
	b.touchLocked()
	b.mu.Unlock()
	b.save(ctx)
	return before.Enabled != cfg.Enabled || before.MaxWait != cfg.MaxWait, cfg.Enabled && !before.Enabled, nil
}

func (b *Board) maxWaitLocked() time.Duration {
	return cmp.Or(b.limit, time.Duration(b.cfg.MaxWait))
}

func (b *Board) touchLocked() {
	b.gen++
	close(b.wake)
	b.wake = make(chan struct{})
}

func (b *Board) save(ctx context.Context) {
	b.tellLeft()
	b.mu.Lock()
	if b.unread {
		b.mu.Unlock()
		return
	}
	gen := b.gen
	st := state{Holders: slices.Clone(b.st.Holders), Waiters: slices.Clone(b.st.Waiters), Pauses: slices.Clone(b.st.Pauses), LastGrant: maps.Clone(b.st.LastGrant)}
	b.mu.Unlock()
	b.saveMu.Lock()
	defer b.saveMu.Unlock()
	if gen < b.saved {
		return
	}
	if err := b.store.StorageSet(context.WithoutCancel(ctx), stateKey, st); err != nil {
		b.report("store the slot state", err)
		return
	}
	b.saved = gen + 1
}

func (b *Board) tellLeft() {
	b.mu.Lock()
	leaving := b.leaving
	b.leaving = nil
	b.mu.Unlock()
	for _, w := range leaving {
		if w.call != "" && !w.step {
			b.left(w.session, w.call, w.from, w.to)
		}
		if d := w.to.Sub(w.from).Truncate(waitGrain); w.over && d > 0 {
			b.sessions.Waited(w.session, d)
		}
	}
}

func (b *Board) leaveLocked(w Waiter, to time.Time, over bool) {
	if session := cmp.Or(w.Session, w.By); session != "" {
		b.leaving = append(b.leaving, goneWait{session: session, call: w.Call, from: w.Since, to: to, over: over, step: w.Step})
	}
}

func (b *Board) match(command string) []string {
	var kinds []string
	for _, k := range b.cfg.Kinds {
		if slices.ContainsFunc(k.Patterns, func(p string) bool { re := b.res[p]; return re != nil && re.MatchString(command) }) {
			kinds = append(kinds, k.ID)
		}
	}
	return kinds
}

func SimTarget(command string) string {
	for _, re := range []*regexp.Regexp{simUpTarget, simBootTarget} {
		if m := re.FindStringSubmatch(command); m != nil {
			return strings.Trim(m[1], `'"`)
		}
	}
	return ""
}

func (b *Board) booted(target string) bool {
	return target != "" && slices.ContainsFunc(b.host.BootedSims(), func(s hostload.SimDevice) bool { return s.Name == target || s.UDID == target })
}

func (b *Board) needsSimsLocked(w Waiter) bool {
	sim := func(kind string) bool {
		k, ok := b.cfg.Kind(kind)
		return ok && k.Count == CountSimulators
	}
	if slices.ContainsFunc(b.st.Waiters, func(x Waiter) bool { return sim(x.Kind) }) || slices.ContainsFunc(b.st.Holders, func(h Holder) bool { return sim(h.Kind) }) {
		return true
	}
	return w.Command != "" && slices.ContainsFunc(b.match(w.Command), sim)
}

func (b *Board) refreshSims(w Waiter) {
	m, ok := b.host.(*hostload.Machine)
	if !ok {
		return
	}
	b.mu.Lock()
	need := b.cfg.Enabled && b.needsSimsLocked(w)
	idle := b.cfg.Enabled && slices.ContainsFunc(b.cfg.Kinds, func(k Kind) bool { return k.Count == CountSimulators })
	b.mu.Unlock()
	switch {
	case need:
		m.RefreshSims(time.Now(), hostload.SimsCacheFor)
	case idle:
		m.RefreshSims(time.Now(), hostload.SimsIdleFor)
	}
}

func (b *Board) inUseLocked(k Kind) int {
	n := 0
	for _, h := range b.st.Holders {
		if h.Kind == k.ID {
			n++
		}
	}
	if k.Count == CountSimulators {
		n = max(n, len(hostload.AgentSims(b.host.BootedSims())))
	}
	return n
}

func (b *Board) waiterIndex(request string) int {
	return slices.IndexFunc(b.st.Waiters, func(w Waiter) bool { return w.ID == request })
}

func (b *Board) placeLocked(request string) (int, int) {
	i := b.waiterIndex(request)
	if i < 0 {
		return 0, 0
	}
	kind := b.st.Waiters[i].Kind
	place, of := 0, 0
	for j, w := range b.st.Waiters {
		if w.Kind == kind {
			of++
			if j <= i {
				place++
			}
		}
	}
	return place, of
}

func (b *Board) advanceLocked(i int, now time.Time) {
	w := b.st.Waiters[i]
	b.leaveLocked(w, now, len(w.Rest) == 0)
	b.st.Waiters = slices.Delete(b.st.Waiters, i, i+1)
	if len(w.Rest) == 0 {
		return
	}
	w.Kind, w.Rest, w.Why = w.Rest[0], w.Rest[1:], ""
	b.st.Waiters = append(b.st.Waiters, w)
}

func grantable(k Kind, inUse int, load hostload.Load, sinceLast time.Duration) (bool, string) {
	switch {
	case inUse >= k.Max:
		return false, fmt.Sprintf(whyCount, inUse, k.Max)
	case inUse == 0:
		return true, ""
	}
	if cpu := load.CPU(); k.CPU > 0 && cpu > k.CPU {
		return false, fmt.Sprintf(whyCPU, cpu, k.CPU)
	}
	if free := load.MemFreeGB(); k.MemFreeGB > 0 && free < k.MemFreeGB {
		return false, fmt.Sprintf(whyMemory, free, k.MemFreeGB)
	}
	if settle := time.Duration(k.Settle); sinceLast < settle {
		return false, fmt.Sprintf(whySettle, texts.Span(int(sinceLast.Round(time.Second)/time.Second)), texts.Span(int(settle/time.Second)))
	}
	return true, ""
}

func (b *Board) grantLocked(now time.Time) bool {
	if b.unread {
		return false
	}
	changed := false
	for i := 0; i < len(b.st.Waiters); {
		w := b.st.Waiters[i]
		if k, ok := b.cfg.Kind(w.Kind); !ok || k.Count == CountSimulators && b.booted(w.Target) {
			b.advanceLocked(i, now)
			changed = true
			continue
		}
		i++
	}
	for _, k := range b.cfg.Kinds {
		for {
			ok, why := grantable(k, b.inUseLocked(k), b.host, now.Sub(b.st.LastGrant[k.ID]))
			if p := b.pausedLocked(); p != nil {
				ok, why = false, fmt.Sprintf(WhyPause, p.Label)
			}
			i := slices.IndexFunc(b.st.Waiters, func(w Waiter) bool { return w.Kind == k.ID && b.live(w) })
			if !ok || i < 0 {
				for j := range b.st.Waiters {
					if b.st.Waiters[j].Kind == k.ID && b.st.Waiters[j].Why != why {
						b.st.Waiters[j].Why = why
						b.whyMoved = true
					}
				}
				break
			}
			w := b.st.Waiters[i]
			h := Holder{ID: w.ID + ":" + k.ID, Request: w.ID, Kind: k.ID, Session: w.Session, Call: w.Call, Step: w.Step, Label: w.Label, Command: w.Command, Asked: w.Since, Since: now}
			b.st.Holders = append(b.st.Holders, h)
			if w.Step {
				b.owned[h.ID] = true
			}
			if b.st.LastGrant == nil {
				b.st.LastGrant = map[string]time.Time{}
			}
			b.st.LastGrant[k.ID] = now
			b.advanceLocked(i, now)
			changed = true
		}
	}
	return changed
}

func (b *Board) pausedLocked() *pause {
	if len(b.st.Pauses) == 0 {
		return nil
	}
	return &b.st.Pauses[0]
}

func (b *Board) dropRequestLocked(request string, at time.Time) {
	if i := b.waiterIndex(request); i >= 0 {
		b.leaveLocked(b.st.Waiters[i], at, true)
	}
	b.st.Waiters = slices.DeleteFunc(b.st.Waiters, func(w Waiter) bool { return w.ID == request })
	b.st.Holders = slices.DeleteFunc(b.st.Holders, func(h Holder) bool {
		if h.Request == request {
			delete(b.owned, h.ID)
			return true
		}
		return false
	})
}

func (b *Board) settleLocked(now time.Time) bool {
	changed := false
	for _, w := range slices.Clone(b.st.Waiters) {
		if now.Sub(w.LastPoll) > b.silent {
			b.dropRequestLocked(w.ID, w.LastPoll)
			changed = true
		}
	}
	held := len(b.st.Holders)
	b.st.Holders = slices.DeleteFunc(b.st.Holders, func(h Holder) bool {
		if b.gone(h) {
			delete(b.owned, h.ID)
			return true
		}
		return false
	})
	paused := len(b.st.Pauses)
	b.st.Pauses = slices.DeleteFunc(b.st.Pauses, func(p pause) bool {
		start, err := proc.StartTime(p.PID)
		return err != nil || !start.Equal(p.PIDStart) || now.Sub(p.Since) >= pauseMax
	})
	changed = changed || held != len(b.st.Holders) || paused != len(b.st.Pauses)
	if b.cfg.Enabled && b.grantLocked(now) {
		changed = true
	}
	return changed
}

func running(pid int, started time.Time) bool {
	start, err := proc.StartTime(pid)
	return err == nil && start.Equal(started)
}

func (b *Board) gone(h Holder) bool {
	if h.Step {
		if h.PID == 0 {
			return !b.owned[h.ID]
		}
		return !running(h.PID, h.PIDStart)
	}
	if h.PID != 0 && !running(h.PID, h.PIDStart) {
		return true
	}
	return !b.sessions.Holds(h.Session, h.Since, h.Task)
}

func (b *Board) live(w Waiter) bool {
	return w.Step || b.sessions.Live(w.Session, w.Agent)
}

func (b *Board) Run(quit <-chan struct{}, track func()) {
	t := time.NewTicker(b.tick)
	defer t.Stop()
	for {
		select {
		case <-quit:
			return
		case now := <-t.C:
			if m, ok := b.host.(*hostload.Machine); ok {
				m.Sample(now)
			}
			b.refreshSims(Waiter{})
			track()
			b.mu.Lock()
			unread := b.unread
			b.mu.Unlock()
			if unread {
				b.Restore(pluginsdk.Own("keep the slots"))
			}
			b.mu.Lock()
			cpuMoved := b.cfg.Enabled && math.Abs(b.host.CPU()-b.shown) >= cpuStep
			changed := b.settleLocked(now)
			if changed {
				b.touchLocked()
			}
			minuteMoved := b.minuteMovedLocked(now)
			whyMoved := b.whyMoved || minuteMoved
			b.whyMoved = false
			b.mu.Unlock()
			if changed {
				b.save(pluginsdk.Own("keep the slots"))
				b.changed()
			} else if whyMoved {
				b.changed()
			} else if cpuMoved {
				b.moved()
			}
		}
	}
}

func (b *Board) CallEnded(session, call, task string) {
	b.mu.Lock()
	changed := false
	for i := 0; i < len(b.st.Holders); {
		h := &b.st.Holders[i]
		if h.Session != session || h.Call != call || h.Task != "" {
			i++
			continue
		}
		changed = true
		if task != "" {
			h.Task = task
			i++
			continue
		}
		b.st.Holders = slices.Delete(b.st.Holders, i, i+1)
	}
	if changed {
		b.grantLocked(time.Now())
		b.touchLocked()
	}
	b.mu.Unlock()
	if changed {
		b.save(pluginsdk.Own("keep the slots"))
		b.changed()
	}
}

func (b *Board) Holders() []Holder {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.st.Holders)
}

func (b *Board) SetPIDs(byRequest map[string]Holder) {
	b.mu.Lock()
	for i := range b.st.Holders {
		h := &b.st.Holders[i]
		if f, ok := byRequest[h.Request]; ok && h.PID == 0 && !h.Step {
			h.PID, h.PIDStart = f.PID, f.PIDStart
		}
	}
	b.gen++
	b.mu.Unlock()
	b.save(pluginsdk.Own("keep the slots"))
	b.changed()
}

func (b *Board) Release(ctx context.Context, holder string) error {
	b.mu.Lock()
	i := slices.IndexFunc(b.st.Holders, func(h Holder) bool { return h.ID == holder })
	if i < 0 {
		b.mu.Unlock()
		return errUnknown
	}
	delete(b.owned, holder)
	b.st.Holders = slices.Delete(b.st.Holders, i, i+1)
	b.grantLocked(time.Now())
	b.touchLocked()
	b.mu.Unlock()
	b.save(ctx)
	b.changed()
	return nil
}

func (b *Board) Pause(ctx context.Context, label string, pid int, started time.Time) {
	b.mu.Lock()
	b.st.Pauses = append(b.st.Pauses, pause{Label: label, PID: pid, PIDStart: started, Since: time.Now()})
	b.grantLocked(time.Now())
	b.touchLocked()
	b.mu.Unlock()
	b.save(ctx)
	b.changed()
}

func (b *Board) PausedFor(waited, limit time.Duration) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if p := b.pausedLocked(); p != nil && waited >= min(b.maxWaitLocked(), limit) {
		return p.Label, true
	}
	return "", false
}
