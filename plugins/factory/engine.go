package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/pluginsdk"
)

const (
	engineRuns    = "runs"
	engineWaits   = "waits"
	engineStopped = "stopped"

	askTimeout    = 10 * time.Second
	sleepGap      = 30 * time.Second
	macTimeout    = 3 * time.Second
	macWaitDelay  = time.Second
	anotherMac    = "another Mac"
	stopHereText  = "This board runs on %s now. Your result is not taken. Stop here and do not try again; your work stays in this worktree."
	elsewhereText = "this board runs on %s now: nothing was changed here"
)

var (
	errEngineWaits = errors.New("this board waits for the answer of its team server")
	errNoMac       = errors.New("Clubmate cannot tell which Mac this is, so the agents of this board do not start here")

	macUUID = regexp.MustCompile(`"IOPlatformUUID" = "([0-9A-Fa-f-]{8,})"`)
)

type engineElsewhere struct {
	mac string
}

func (e engineElsewhere) Error() string { return fmt.Sprintf(elsewhereText, e.mac) }

func (e engineElsewhere) toAgent() error { return fmt.Errorf(stopHereText, e.mac) }

type clockMark struct {
	wall time.Time
	mono time.Duration
}

type engines struct {
	platformID func(context.Context) (string, error)
	stateDir   string
	name       func(context.Context) string
	now        func() time.Time
	awake      func() time.Duration

	mu     sync.Mutex
	uuid   string
	failed bool
	checks map[string]*engineCheck
}

type engineCheck struct {
	asked  bool
	at     clockMark
	asking chan struct{}
	events []ExecEvent
	told   bool
}

type actKey struct{}

type action struct {
	waits bool
	mu    sync.Mutex
	said  map[string]error
}

func newEngines(now func() time.Time) *engines {
	start := time.Now()
	return &engines{
		platformID: platformUUID, stateDir: pluginsdk.StateDir(), name: computerName, now: now,
		awake: func() time.Duration { return time.Since(start) }, checks: map[string]*engineCheck{},
	}
}

func withAction(ctx context.Context) context.Context {
	return context.WithValue(ctx, actKey{}, &action{waits: true, said: map[string]error{}})
}

func noWait(ctx context.Context) context.Context {
	return context.WithValue(ctx, actKey{}, &action{said: map[string]error{}})
}

func (a *action) answer(key string) (error, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	err, ok := a.said[key]
	return err, ok
}

func (a *action) keep(key string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.said[key] = err
}

func (a *app) guard(ctx context.Context, ws, board string) error {
	board = liveBoard(board)
	if _, ok := a.store.share(ws, board); !ok {
		return nil
	}
	act, _ := ctx.Value(actKey{}).(*action)
	key := boardRef(ws, board)
	if act != nil {
		if err, ok := act.answer(key); ok {
			return err
		}
	}
	err := a.awaitEngine(ctx, ws, board, act == nil || act.waits)
	if act != nil && !errors.Is(err, errEngineWaits) {
		act.keep(key, err)
	}
	return err
}

func (a *app) awaitEngine(ctx context.Context, ws, board string, waits bool) error {
	for {
		switch state, why := a.engineState(ws, board); state {
		case engineRuns:
			return nil
		case engineStopped:
			return why
		}
		done := a.askServer(ws, board)
		if !waits || a.pl != nil && a.pl.bg.Err() != nil {
			return errEngineWaits
		}
		select {
		case <-done:
		case <-ctx.Done():
			return errors.Join(errEngineWaits, ctx.Err())
		}
	}
}

func (a *app) still(ctx context.Context, ws, board string) error {
	if act, ok := ctx.Value(actKey{}).(*action); ok && !act.waits {
		return a.guard(noWait(ctx), ws, board)
	}
	return a.guard(withAction(ctx), ws, board)
}

func (a *app) stillCard(ctx context.Context, ws, card string) error {
	board, ok := a.boardOf(ws, card)
	if !ok {
		return nil
	}
	return a.still(ctx, ws, board)
}

func (a *app) loopAction(ctx context.Context, ws, board string) (context.Context, bool) {
	ctx = noWait(ctx)
	return ctx, a.guard(ctx, ws, board) == nil
}

func (a *app) cardAction(ctx context.Context, ws, card string) (context.Context, bool) {
	board, ok := a.boardOf(ws, card)
	if !ok {
		return ctx, true
	}
	return a.loopAction(ctx, ws, board)
}

func (a *app) applyEvents(ctx context.Context, ws, board string) {
	for {
		if a.stoppedHere(ws, board) {
			a.engines.dropEvents(ws, board)
			return
		}
		act, ok := a.loopAction(ctx, ws, board)
		if !ok {
			return
		}
		if a.engines.missed(ws, board) {
			a.tellRuns(ws, board)
		}
		ev, ok := a.engines.next(ws, board)
		if !ok {
			return
		}
		a.applyEvent(act, ev)
	}
}

func (a *app) tellRuns(ws, board string) {
	runs := map[string]bool{}
	for _, c := range a.store.cardsOn(ws, board) {
		if cl, ok := a.store.claim(ws, c.ID); ok && cl.Started {
			runs[cl.Run] = true
		}
		if k := c.atWork(); k != nil {
			for _, s := range k.Seats {
				if s.State == seatWorking && s.Started {
					runs[s.Run] = true
				}
			}
		}
		for _, r := range a.store.requestsOf(ws, c.ID) {
			if r.Verdict == nil && r.Run != "" {
				runs[r.Run] = true
			}
			if r.Discuss != nil && !r.Discuss.Over {
				runs[r.Discuss.Run] = true
			}
		}
	}
	a.tell(runs)
}

func (a *app) tellAsking(ws string) {
	runs := map[string]bool{}
	for _, c := range a.store.cardsAll(ws) {
		for _, r := range a.store.requestsOf(ws, c.ID) {
			if r.Kind == requestQuestion && r.Verdict == nil && r.Run != "" {
				runs[r.Run] = true
			}
		}
	}
	a.tell(runs)
}

func (a *app) tell(runs map[string]bool) {
	if len(runs) == 0 || a.pl == nil || a.pl.bg.Err() != nil {
		return
	}
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		for _, run := range slices.Sorted(maps.Keys(runs)) {
			a.exec.Tell(a.pl.bg, run)
		}
	}()
}

func (a *app) askAgain(ws string) {
	if !a.engines.unknown() {
		return
	}
	for _, board := range a.store.sharedBoards(ws) {
		a.askServer(ws, board)
	}
}

func (a *app) guardStore() {
	a.store.guard = a.guard
	a.tl.guard = a.guard
	a.store.watch(a.touchFeeds)
	a.tl.watch = append(a.tl.watch, func(ws, card string) { a.touchFeeds(ws, card, "") })
}

func (a *app) stoppedHere(ws, board string) bool {
	state, _ := a.engineState(ws, board)
	return state == engineStopped
}

func (a *app) engineState(ws, board string) (string, error) {
	board = liveBoard(board)
	sh, ok := a.store.share(ws, board)
	if !ok {
		return engineRuns, nil
	}
	e := a.engines
	e.mu.Lock()
	defer e.mu.Unlock()
	switch {
	case sh.StopReason == stopMoved:
		return engineStopped, engineElsewhere{mac: anotherMac}
	case sh.StopReason != "" || sh.Forgotten:
		return engineStopped, engineElsewhere{mac: sh.elsewhere()}
	case e.failed:
		return engineStopped, errNoMac
	case e.uuid == "":
		return engineWaits, errEngineWaits
	case e.identityOf(board) != sh.Identity:
		return engineStopped, engineElsewhere{mac: sh.elsewhere()}
	}
	if c := e.checks[boardRef(ws, board)]; c == nil || !c.asked || c.asking != nil || e.slept(c.at) {
		return engineWaits, errEngineWaits
	}
	return engineRuns, nil
}

func (s boardShare) elsewhere() string {
	if s.Mac == "" {
		return anotherMac
	}
	return s.Mac
}

func (a *app) askServer(ws, board string) <-chan struct{} {
	e := a.engines
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.check(ws, board)
	if c.asking != nil {
		return c.asking
	}
	done := make(chan struct{})
	bg := context.Background()
	if a.pl != nil {
		if bg = a.pl.bg; bg.Err() != nil {
			return done
		}
		a.pl.wg.Add(1)
	}
	c.asking = done
	go func() {
		if a.pl != nil {
			defer a.pl.wg.Done()
		}
		ctx, cancel := context.WithTimeout(bg, askTimeout)
		defer cancel()
		if err := a.askEngine(ctx, ws, board); err != nil && bg.Err() == nil {
			fmt.Fprintf(os.Stderr, "factory: ask the team server about board %s: %v\n", board, err)
		}
		e.answered(ws, board)
		a.poke(ws)
	}()
	return done
}

func (a *app) askEngine(ctx context.Context, ws, board string) error {
	identity, err := a.engines.identity(ctx, board)
	if err != nil {
		return err
	}
	sh, ok := a.store.share(ws, board)
	if !ok || sh.Identity != identity || sh.StopReason != "" || sh.Forgotten || sh.Engine == 0 {
		return nil
	}
	client, err := a.teams.client(ctx, sh.Server, board)
	if err != nil {
		return err
	}
	var hello boardwire.ConnectReply
	if err := client.call(ctx, boardwire.MethodConnect, board, boardwire.EngineArgs{Engine: sh.Engine}, &hello); err != nil {
		return a.engineRefused(ctx, ws, board, err)
	}
	if now, ok := a.store.share(ws, board); ok && now.behind(hello.Revision) {
		a.stopEngine(ctx, ws, board, stopOld)
	}
	return nil
}

func (a *app) engineRefused(ctx context.Context, ws, board string, err error) error {
	refusal, ok := errors.AsType[*boardwire.Error](err)
	switch {
	case !ok:
	case refusal.Code == boardwire.CodeEngineMoved:
		a.stopEngine(ctx, ws, board, stopMoved)
	case refusal.Code == boardwire.CodeStaleStorage && refusal.Revision != nil:
		if sh, ok := a.store.share(ws, board); ok && sh.behind(*refusal.Revision) {
			a.stopEngine(ctx, ws, board, stopOld)
		}
	}
	return err
}

func (e *engines) check(ws, board string) *engineCheck {
	key := boardRef(ws, board)
	if e.checks[key] == nil {
		e.checks[key] = &engineCheck{}
	}
	return e.checks[key]
}

func (e *engines) answered(ws, board string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.check(ws, board)
	c.asked, c.at = true, e.mark()
	if c.asking != nil {
		close(c.asking)
		c.asking = nil
	}
}

func (e *engines) heard(ws, board string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c := e.check(ws, board); c.asked && c.asking == nil {
		c.at = e.mark()
	}
}

func (e *engines) hold(ev ExecEvent, board string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.check(ev.Workspace, board)
	c.events = append(c.events, ev)
}

func (e *engines) next(ws, board string) (ExecEvent, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.check(ws, board)
	if len(c.events) == 0 {
		return ExecEvent{}, false
	}
	ev := c.events[0]
	c.events = c.events[1:]
	return ev, true
}

func (e *engines) dropEvents(ws, board string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.check(ws, board)
	c.events, c.told = nil, false
}

func (e *engines) missed(ws, board string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.check(ws, board)
	was := c.told
	c.told = true
	return !was
}

func (e *engines) mark() clockMark {
	return clockMark{wall: e.now().Round(0), mono: e.awake()}
}

func (e *engines) slept(since clockMark) bool {
	now := e.mark()
	return now.wall.Sub(since.wall)-(now.mono-since.mono) > sleepGap
}

func (e *engines) identity(ctx context.Context, board string) (string, error) {
	e.mu.Lock()
	known := e.uuid != ""
	e.mu.Unlock()
	if !known {
		uuid, err := e.platformID(ctx)
		e.mu.Lock()
		e.uuid, e.failed = uuid, err != nil || uuid == ""
		e.mu.Unlock()
		if err != nil {
			return "", fmt.Errorf("%w: %w", errNoMac, err)
		}
		if uuid == "" {
			return "", errNoMac
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.identityOf(board), nil
}

func (e *engines) identityOf(board string) string {
	sum := sha256.Sum256([]byte(e.uuid + "\n" + e.stateDir + "\n" + board))
	return hex.EncodeToString(sum[:])
}

func (e *engines) unknown() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.failed
}

func (e *engines) macName(ctx context.Context) string {
	return boardwire.CleanName(e.name(ctx))
}

func boardRef(ws, board string) string { return ws + "/" + board }

func platformUUID(ctx context.Context) (string, error) {
	if runtime.GOOS == "linux" {
		raw, err := os.ReadFile("/etc/machine-id")
		if err != nil {
			return "", err
		}
		id := strings.TrimSpace(string(raw))
		if _, err := hex.DecodeString(id); err != nil || len(id) != 32 || strings.Trim(id, "0") == "" {
			return "", errNoMac
		}
		return id, nil
	}
	out, err := macTool(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice")
	if err != nil {
		return "", err
	}
	m := macUUID.FindStringSubmatch(out)
	if m == nil {
		return "", errors.New("ioreg gave no IOPlatformUUID")
	}
	return m[1], nil
}

func computerName(ctx context.Context) string {
	if out, err := macTool(ctx, "/usr/sbin/scutil", "--get", "ComputerName"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	name, _ := os.Hostname()
	return name
}

func macTool(ctx context.Context, name string, args ...string) (string, error) {
	if runtime.GOOS == "linux" {
		return "", errNoMac
	}
	ctx, cancel := context.WithTimeout(ctx, macTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = macWaitDelay
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	out, err := cmd.Output()
	return string(out), err
}

type runsHereArgs struct {
	Card string `json:"card"`
}

type runsHereReply struct {
	Here  bool   `json:"here"`
	Mac   string `json:"mac,omitempty"`
	Known bool   `json:"known"`
}

func runsHereCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args runsHereArgs) (any, error) {
	_, known := a.store.card(cmd.WorkspaceID, args.Card)
	err := a.stillCard(ctx, cmd.WorkspaceID, args.Card)
	if gone, ok := errors.AsType[engineElsewhere](err); ok {
		return runsHereReply{Mac: gone.mac, Known: known}, nil
	}
	if errors.Is(err, errNoMac) {
		return runsHereReply{Known: known}, nil
	}
	if err != nil {
		return nil, err
	}
	return runsHereReply{Here: true, Known: known}, nil
}
