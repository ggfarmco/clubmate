package sessionhost

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"clubmate/internal/paths"
	"clubmate/internal/proc"
	"clubmate/internal/wire"
	"clubmate/pkg/contract"
)

const (
	defaultScrollback = 256 << 10
	maxPendingBytes   = 4 << 20
	writeChunk        = 32 << 10
	readBufSize       = 32 << 10
	persistEvery      = time.Second
	outputGrain       = 10 * time.Second
	initialCols       = 80
	initialRows       = 24
	exitFlushTimeout  = 2 * time.Second
	repaintTimeout    = 500 * time.Millisecond
	stallTimeout      = 5 * time.Second
	defaultTerm       = "TERM=xterm-256color"
	sessionMarker     = "CLUBMATE_SESSION_ID="
	workspaceMarker   = contract.WorkspaceEnv + "="
)

var ErrEmptyCommand = errors.New("sessionhost: empty command")

type host struct {
	ptmx       *os.File
	pgid       int
	ring       *wire.Ring
	term       termState
	bell       bellScanner
	outputAt   time.Time
	bellAt     time.Time
	status     statusProbe
	queries    chan struct{}
	reports    chan struct{}
	output     chan struct{}
	drained    chan struct{}
	maxPending int
	stall      time.Duration
	mu         sync.Mutex
	clients    map[*client]struct{}
	exit       *wire.Frame
	wg         sync.WaitGroup
}

type client struct {
	conn       net.Conn
	wake       chan struct{}
	pending    []byte
	replay     *wire.Frame
	repaint    bool
	snapshot   *wire.Frame
	progressAt time.Time
	quiet      bool // the program has not drawn since this client attached to its full screen
	attachedAt uint64
	quietTimer *time.Timer
}

func Run(ctx context.Context, cfg Config) error {
	if len(cfg.Command) == 0 {
		return ErrEmptyCommand
	}
	if cfg.Scrollback <= 0 {
		cfg.Scrollback = defaultScrollback
	}
	if cfg.StallTimeout <= 0 {
		cfg.StallTimeout = stallTimeout
	}
	cmd := exec.Command(cfg.Command[0], cfg.Command[1:]...)
	cmd.Dir = cfg.Cwd
	cmd.Env = childEnv(cfg)
	if err := raiseNoFile(); err != nil {
		fmt.Fprintln(os.Stderr, "clubmate-session: raise open-file limit:", err)
	}
	ptmx, err := pty.StartWithAttrs(cmd, &pty.Winsize{Cols: initialCols, Rows: initialRows}, &syscall.SysProcAttr{Setsid: true, Setctty: true})
	if err != nil {
		return fmt.Errorf("start session: %w", err)
	}
	defer ptmx.Close()
	hostStart, err := proc.StartTime(os.Getpid())
	if err != nil {
		fmt.Fprintln(os.Stderr, "clubmate-session: host start time unavailable:", err)
	}
	meta := Meta{
		ID:          cfg.ID,
		WorkspaceID: cfg.WorkspaceID,
		Title:       cfg.Title,
		Owner:       cfg.Owner,
		Command:     slices.Clone(cfg.Command),
		Cwd:         cfg.Cwd,
		HostPID:     os.Getpid(),
		ChildPID:    cmd.Process.Pid,
		PGID:        cmd.Process.Pid,
		HostStart:   hostStart,
		StartedAt:   time.Now(),
		Proto:       Protocol,
	}
	if err := WriteMeta(cfg.MetaPath, meta); err != nil {
		return abort(cmd, err)
	}
	ln, err := listen(cfg.Socket)
	if err != nil {
		os.Remove(cfg.MetaPath)
		return abort(cmd, err)
	}
	h := &host{
		ptmx:       ptmx,
		pgid:       meta.PGID,
		ring:       wire.NewRing(cfg.Scrollback),
		maxPending: max(maxPendingBytes, 2*cfg.Scrollback),
		stall:      cfg.StallTimeout,
		clients:    map[*client]struct{}{},
		output:     make(chan struct{}, 1),
		drained:    make(chan struct{}, 1),
		queries:    make(chan struct{}, 1),
		reports:    make(chan struct{}, 1),
	}
	code := h.serve(ctx, cmd, ln, cfg.MetaPath, meta)
	meta = h.stamp(meta)
	exitedAt := time.Now()
	meta.ExitCode, meta.ExitedAt = &code, &exitedAt
	metaErr := WriteMeta(cfg.MetaPath, meta)
	h.shutdown(code)
	ln.Close()
	os.Remove(cfg.Socket)
	ptmx.Close()
	h.wg.Wait()
	return metaErr
}

func StripMarkers(env []string) []string {
	return slices.DeleteFunc(env, isMarker)
}

func (h *host) serve(ctx context.Context, cmd *exec.Cmd, ln net.Listener, metaPath string, meta Meta) int {
	exited := make(chan struct{})
	persisted := make(chan struct{})
	h.wg.Go(func() { h.acceptLoop(ln) })
	h.wg.Go(func() { hangupOnCancel(ctx, cmd.Process.Pid, exited) })
	go h.reply(exited)
	go func() {
		defer close(persisted)
		h.persist(metaPath, meta, exited)
	}()
	h.pump()
	code := waitExit(cmd)
	close(exited)
	<-persisted
	return code
}

func (h *host) persist(path string, meta Meta, done <-chan struct{}) {
	tick := time.NewTicker(persistEvery)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		next := h.stamp(meta)
		if !activityChanged(meta, next) {
			continue
		}
		if err := WriteMeta(path, next); err != nil {
			fmt.Fprintln(os.Stderr, "clubmate-session:", err)
			continue
		}
		meta = next
	}
}

func (h *host) stamp(meta Meta) Meta {
	h.mu.Lock()
	defer h.mu.Unlock()
	meta.OutputAt = timePtr(h.outputAt)
	meta.BellAt = timePtr(h.bellAt)
	return meta
}

func activityChanged(old, next Meta) bool {
	if !timeEqual(old.BellAt, next.BellAt) {
		return true
	}
	if next.OutputAt == nil {
		return false
	}
	return old.OutputAt == nil || next.OutputAt.Sub(*old.OutputAt) >= outputGrain
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func timeEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func (h *host) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		if uc, ok := conn.(*net.UnixConn); ok && paths.VerifyPeer(uc) != nil {
			conn.Close()
			continue
		}
		h.add(conn)
	}
}

func (h *host) add(conn net.Conn) {
	c := &client{conn: conn, wake: make(chan struct{}, 1), progressAt: time.Now()}
	h.mu.Lock()
	if h.term.alt && h.exit == nil {
		c.pending = h.term.prelude()
		c.repaint, c.quiet, c.attachedAt = true, true, h.ring.Written()
	} else {
		c.pending = h.ring.Replay()
		from := h.ring.Written() - uint64(len(c.pending))
		c.replay = &wire.Frame{Type: wire.FrameReplay, Payload: wire.OffsetPayload(from)}
	}
	c.wake <- struct{}{}
	if h.exit != nil {
		h.finishLocked(c)
	} else {
		h.clients[c] = struct{}{}
	}
	h.mu.Unlock()
	h.wg.Go(func() { h.writeLoop(c) })
	h.wg.Go(func() { h.readLoop(c) })
}

func (h *host) pump() {
	buf := make([]byte, readBufSize)
	for {
		n, err := h.ptmx.Read(buf)
		if n > 0 {
			h.broadcast(buf[:n])
			h.waitDrain()
		}
		if err != nil {
			return
		}
	}
}

func (h *host) waitDrain() {
	for {
		h.mu.Lock()
		wait, full := h.stall, false
		now := time.Now()
		for _, c := range h.fullLocked() {
			left := h.stall - now.Sub(c.progressAt)
			if left <= 0 {
				h.dropLocked(c)
				continue
			}
			wait, full = min(wait, left), true
		}
		h.mu.Unlock()
		if !full {
			return
		}
		timer := time.NewTimer(wait)
		select {
		case <-h.drained:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (h *host) fullLocked() []*client {
	var full []*client
	for c := range h.clients {
		if len(c.pending) > h.maxPending {
			full = append(full, c)
		}
	}
	return full
}

func (h *host) broadcast(p []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ring.Write(p)
	h.term.feed(p, len(h.clients) == 0)
	h.outputAt = time.Now()
	if h.bell.feed(p) {
		h.bellAt = h.outputAt
	}
	if h.term.takeSizeReport() {
		select {
		case h.reports <- struct{}{}:
		default:
		}
	}
	if h.status.feed(p) && len(h.clients) == 0 {
		select {
		case h.queries <- struct{}{}:
		default:
		}
	}
	select {
	case h.output <- struct{}{}:
	default:
	}
	for c := range h.clients {
		c.queueLocked(p)
	}
}

func (c *client) queueLocked(p []byte) {
	if len(c.pending) == 0 {
		c.progressAt = time.Now()
	}
	c.pending = append(c.pending, p...)
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (h *host) shutdown(code int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.exit = &wire.Frame{Type: wire.FrameExit, Payload: wire.ExitPayload(code)}
	for c := range h.clients {
		h.finishLocked(c)
	}
}

func (h *host) finishLocked(c *client) {
	delete(h.clients, c)
	close(c.wake)
	c.conn.SetWriteDeadline(time.Now().Add(exitFlushTimeout))
}

func (h *host) writeLoop(c *client) {
	defer c.conn.Close()
	for {
		_, open := <-c.wake
		h.mu.Lock()
		data, exit, snapshot, replay := c.pending, h.exit, c.snapshot, c.replay
		mark := wire.Frame{Type: wire.FrameMark, Payload: wire.OffsetPayload(h.ring.Written())}
		c.pending, c.replay, c.progressAt = nil, nil, time.Now()
		h.mu.Unlock()
		h.signalDrained()
		if replay != nil {
			if err := wire.WriteFrame(c.conn, *replay); err != nil {
				h.drop(c)
				return
			}
		}
		if err := h.writeData(c, data); err != nil {
			h.drop(c)
			return
		}
		if len(data) > 0 && snapshot == nil {
			if err := wire.WriteFrame(c.conn, mark); err != nil {
				h.drop(c)
				return
			}
		}
		if snapshot != nil {
			wire.WriteFrame(c.conn, *snapshot)
			return
		}
		if open {
			continue
		}
		if exit != nil {
			wire.WriteFrame(c.conn, *exit)
		}
		return
	}
}

func (h *host) readLoop(c *client) {
	defer h.drop(c)
	repaint := c.repaint
	for {
		f, err := wire.ReadFrame(c.conn)
		if err != nil {
			return
		}
		switch f.Type {
		case wire.FrameData:
			h.ptmx.Write(f.Payload)
		case wire.FrameResize:
			if repaint {
				h.replayQueries(c)
			}
			h.resize(f.Payload, repaint)
			repaint = false
			h.awaitRepaint(c)
		case wire.FrameSnapshot:
			h.snapshot(c)
		}
	}
}

func (h *host) snapshot(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; !ok {
		return
	}
	delete(h.clients, c)
	c.pending = nil
	payload := []byte{0}
	if h.term.alt {
		payload[0] = 1
	} else {
		ring := h.ring.Bytes()
		payload = append(payload, ring[max(0, len(ring)-(wire.MaxPayload-1)):]...)
	}
	c.snapshot = &wire.Frame{Type: wire.FrameSnapshot, Payload: payload}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (h *host) resize(payload []byte, repaint bool) {
	cols, rows, err := wire.ParseResize(payload)
	if err != nil || cols == 0 || rows == 0 {
		return
	}
	if repaint && rows > 1 && h.sizeIs(cols, rows) {
		h.repaint(cols, rows)
		return
	}
	h.setSize(cols, rows)
}

func (h *host) repaint(cols, rows uint16) {
	select {
	case <-h.output:
	default:
	}
	if !h.setSize(cols, rows-1) {
		return
	}
	select {
	case <-h.output:
	case <-time.After(repaintTimeout):
	}
	if h.sizeIs(cols, rows-1) {
		h.setSize(cols, rows)
	}
}

func (h *host) sizeIs(cols, rows uint16) bool {
	ws, err := h.winsize()
	return err == nil && ws.Col == cols && ws.Row == rows
}

func (h *host) setSize(cols, rows uint16) bool {
	err := h.ioctl(func(fd int) error {
		return unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows})
	})
	if err != nil {
		return false
	}
	unix.Kill(-h.foregroundPGID(), unix.SIGWINCH)
	h.mu.Lock()
	events := h.term.resizeEvents()
	h.mu.Unlock()
	if events {
		h.reportSize(cols, rows)
	}
	return true
}

func (h *host) reply(done <-chan struct{}) {
	for {
		select {
		case <-h.queries:
			if _, err := h.ptmx.Write(statusOK); err != nil {
				return
			}
		case <-h.reports:
			if ws, err := h.winsize(); err == nil {
				h.reportSize(ws.Col, ws.Row)
			}
		case <-done:
			return
		}
	}
}

func (h *host) reportSize(cols, rows uint16) {
	fmt.Fprintf(h.ptmx, "\x1b[48;%d;%d;0;0t", rows, cols)
}

func (h *host) replayQueries(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; !ok {
		return
	}
	if q := h.term.takeQueries(); len(q) > 0 {
		c.queueLocked(q)
	}
}

// awaitRepaint gives a full-screen program repaintTimeout after the last resize to draw itself for a new client.
func (h *host) awaitRepaint(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; !ok || !c.quiet {
		return
	}
	if c.quietTimer == nil {
		c.quietTimer = time.AfterFunc(repaintTimeout, func() { h.replayPicture(c) })
		return
	}
	c.quietTimer.Reset(repaintTimeout)
}

// replayPicture shows a new client the stored screen of a program that drew nothing for it, such as an nvim at "Press ENTER". It
// does so after each resize while the program stays silent: the picture is right only at the size that the program drew it for, and
// a window can come back with another size first.
func (h *host) replayPicture(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; !ok || !c.quiet {
		return
	}
	if h.ring.Written() != c.attachedAt {
		c.quiet = false
		return
	}
	if p := picture(h.ring.Replay()); len(p) > 0 {
		c.queueLocked(append(slices.Clone(cleanScreen), p...))
	}
}

func (h *host) foregroundPGID() int {
	var pgid int
	err := h.ioctl(func(fd int) (err error) {
		pgid, err = unix.IoctlGetInt(fd, unix.TIOCGPGRP)
		return err
	})
	if err != nil || pgid <= 1 {
		return h.pgid
	}
	return pgid
}

func (h *host) winsize() (*unix.Winsize, error) {
	var ws *unix.Winsize
	err := h.ioctl(func(fd int) (err error) {
		ws, err = unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
		return err
	})
	return ws, err
}

func (h *host) ioctl(fn func(fd int) error) error {
	rc, err := h.ptmx.SyscallConn()
	if err != nil {
		return err
	}
	var opErr error
	if err := rc.Control(func(fd uintptr) { opErr = fn(int(fd)) }); err != nil {
		return err
	}
	return opErr
}

func (h *host) drop(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dropLocked(c)
}

func (h *host) dropLocked(c *client) {
	if _, ok := h.clients[c]; !ok {
		return
	}
	delete(h.clients, c)
	close(c.wake)
	if c.quietTimer != nil {
		c.quietTimer.Stop()
	}
	c.conn.Close()
	h.signalDrained()
}

func (h *host) progressed(c *client) {
	h.mu.Lock()
	c.progressAt = time.Now()
	h.mu.Unlock()
	h.signalDrained()
}

func (h *host) signalDrained() {
	select {
	case h.drained <- struct{}{}:
	default:
	}
}

func (h *host) writeData(c *client, data []byte) error {
	for chunk := range slices.Chunk(data, writeChunk) {
		if err := wire.WriteFrame(c.conn, wire.Frame{Type: wire.FrameData, Payload: chunk}); err != nil {
			return err
		}
		h.progressed(c)
	}
	return nil
}

func childEnv(cfg Config) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return slices.Contains(cfg.UnsetEnv, key)
	})
	env = StripMarkers(append(env, cfg.Env...))
	env = append(env, sessionMarker+cfg.ID, workspaceMarker+cfg.WorkspaceID)
	if !slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "TERM=") }) {
		env = append(env, defaultTerm)
	}
	return appendPath(env, cfg.PathAppend)
}

func appendPath(env, extra []string) []string {
	if len(extra) == 0 {
		return env
	}
	i := slices.IndexFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "PATH=") })
	var parts []string
	if i >= 0 {
		if v := strings.TrimPrefix(env[i], "PATH="); v != "" {
			parts = strings.Split(v, ":")
		}
	}
	for _, e := range extra {
		if !slices.Contains(parts, e) {
			parts = append(parts, e)
		}
	}
	joined := "PATH=" + strings.Join(parts, ":")
	if i < 0 {
		return append(env, joined)
	}
	env[i] = joined
	return env
}

func isMarker(kv string) bool {
	return strings.HasPrefix(kv, sessionMarker) || strings.HasPrefix(kv, workspaceMarker)
}

func listen(sock string) (net.Listener, error) {
	tmp := sock + ".tmp"
	os.Remove(tmp)
	ln, err := net.Listen("unix", tmp)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", tmp, err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		ln.Close()
		return nil, fmt.Errorf("chmod socket: %w", err)
	}
	if err := os.Rename(tmp, sock); err != nil {
		ln.Close()
		return nil, fmt.Errorf("publish socket: %w", err)
	}
	return ln, nil
}

func abort(cmd *exec.Cmd, err error) error {
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	cmd.Wait()
	return err
}

func hangupOnCancel(ctx context.Context, pgid int, exited <-chan struct{}) {
	select {
	case <-ctx.Done():
		syscall.Kill(-pgid, syscall.SIGHUP)
	case <-exited:
	}
}

func waitExit(cmd *exec.Cmd) int {
	cmd.Wait()
	if cmd.ProcessState == nil {
		return -1
	}
	return cmd.ProcessState.ExitCode()
}
