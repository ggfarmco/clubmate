package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	streamBuffer    = 256
	pingInterval    = 15 * time.Second
	sseWriteTimeout = 30 * time.Second
	lastEventHeader = "Last-Event-ID"
	afterQuery      = "after"
	resumeMaxEvents = 100_000
	resumeMaxAge    = 12 * time.Hour
	refreshMax      = 23 * time.Second

	pluginChangedTopic = "plugin.changed"

	closeClient   = "client"
	closeRevoked  = "revoked"
	closeShutdown = "shutdown"
	closeError    = "error"
	closeSwitched = "switched"

	pathTailnet = "tailnet"
	pathRelay   = "relay"
	probeQuery  = "probe"
)

var (
	forwardedTopics  = []string{"agents.changed", "agents.usage", "awake.changed", "backlog.changed", "docs.changed", "docs.opened", "factory.board.changed", "notify.posted", "plugin.changed", "remote.identity", "voice.changed", "voice.conversation-changed", "voice.settings-changed"}
	busPattern       = strings.Join(forwardedTopics, ",")
	subscribePattern = busPattern + "," + workspaceCreatedTopic + "," + workspaceDeletedTopic

	errBadCursor = errors.New("invalid Last-Event-ID or after")
)

type resetFrame struct {
	Seq int64 `json:"seq"`
}

type hub struct {
	changed func()
	now     func() time.Time

	mu      sync.Mutex
	streams map[*stream]struct{}
	spaces  map[spaceKey]*space
	early   earlyUpdates
	closed  map[string]time.Time
	opened  time.Time
	used    time.Time
}

type stream struct {
	id      string
	device  string
	token   string
	path    string
	probe   bool
	line    bool
	opened  time.Time
	events  chan pluginsdk.Event
	lagged  chan struct{}
	lagging bool
	ui      *uiQueue
	watch   map[string][]string
	done    chan struct{}
	once    sync.Once
	reason  string
}

func newHub(changed func()) *hub {
	return &hub{changed: changed, now: time.Now, closed: map[string]time.Time{}, streams: map[*stream]struct{}{}, spaces: map[spaceKey]*space{}}
}

func (h *hub) open(d device, path string, probe bool, valid func() bool) (*stream, bool) {
	return h.admit(newStream(d, path, probe), valid)
}

func (h *hub) openLine(d device, path string, probe bool, valid func() bool) (*stream, bool) {
	st := newStream(d, path, probe)
	st.line = true
	return h.admit(st, valid)
}

func newStream(d device, path string, probe bool) *stream {
	return &stream{id: rand.Text(), device: d.ID, token: d.TokenHash, path: path, probe: probe, events: make(chan pluginsdk.Event, streamBuffer), lagged: make(chan struct{}, 1), ui: newUIQueue(), watch: map[string][]string{}, done: make(chan struct{})}
}

func (h *hub) admit(st *stream, valid func() bool) (*stream, bool) {
	h.mu.Lock()
	if !valid() {
		h.mu.Unlock()
		return nil, false
	}
	first := !h.connectedLocked(st.device)
	if !st.probe {
		for other := range h.streams {
			if other.device == st.device && other.line == st.line && other.path != st.path && !other.probe {
				other.stopWith(closeSwitched)
			}
		}
	}
	h.streams[st] = struct{}{}
	st.opened = h.now()
	if st.inHand() {
		h.opened = st.opened
	}
	h.mu.Unlock()
	if first {
		h.changed()
	}
	return st, true
}

func (st *stream) of(device, token string) bool {
	return st.device == device && st.token == token && !st.stopped()
}

func (h *hub) close(st *stream) []string {
	st.stop()
	h.mu.Lock()
	delete(h.streams, st)
	now := h.now()
	if st.inHand() {
		h.closed[st.device] = now
	}
	if st.held(now) {
		h.used = now
	}
	watched := slices.Sorted(maps.Keys(st.watch))
	clear(st.watch)
	last := !h.connectedLocked(st.device)
	h.mu.Unlock()
	if last {
		h.changed()
	}
	return watched
}

func (h *hub) publish(ev pluginsdk.Event) {
	if !slices.Contains(forwardedTopics, ev.Topic) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.streams {
		if st.lagging || st.line {
			continue
		}
		select {
		case st.events <- ev:
		default:
			st.lagging = true
			logEvent("stream lag", "device", logID(st.device))
			select {
			case st.lagged <- struct{}{}:
			default:
			}
		}
	}
}

func (h *hub) caughtUp(st *stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st.lagging = false
}

func (h *hub) revoke(device string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.streams {
		if st.device == device {
			st.stopWith(closeRevoked)
		}
	}
}

func (h *hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.streams {
		st.stopWith(closeShutdown)
	}
}

func (h *hub) connected(device string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connectedLocked(device)
}

func (h *hub) path(device string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	path := ""
	for st := range h.streams {
		if st.device != device {
			continue
		}
		if !st.probe {
			return st.path
		}
		path = st.path
	}
	return path
}

func (h *hub) inUse(now time.Time, grace bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.streams {
		if st.inHand() {
			return true
		}
	}
	for _, at := range h.closed {
		if grace && now.Sub(at) < streamGrace {
			return true
		}
	}
	return false
}

func (st *stream) inHand() bool { return !st.probe && !st.line }

func (h *hub) hears(device string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.streams {
		if st.device == device && !st.line {
			return true
		}
	}
	return false
}

func (st *stream) held(now time.Time) bool {
	return !st.probe && now.Sub(st.opened) >= refreshMax
}

func (h *hub) lastUse(now time.Time) time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.streams {
		if st.held(now) {
			return now
		}
	}
	return h.used
}

func (h *hub) openedSince(t time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.opened.After(t)
}

func (h *hub) connectedLocked(device string) bool {
	for st := range h.streams {
		if st.device == device {
			return true
		}
	}
	return false
}

func (st *stream) stopped() bool {
	select {
	case <-st.done:
		return true
	default:
		return false
	}
}

func (st *stream) stop() {
	st.stopWith(closeError)
}

func (st *stream) stopWith(reason string) {
	st.once.Do(func() {
		st.reason = reason
		close(st.done)
	})
}

func (s *server) events(w http.ResponseWriter, r *http.Request, d device) {
	after, resume, err := resumePoint(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, codeInvalidParams, err.Error())
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	valid := func() bool { return s.devices.valid(d) }
	path, probe := streamPath(r), r.URL.Query().Get(probeQuery) == "1"
	st, ok := s.hub.open(d, path, probe, valid)
	if !ok {
		logEvent("auth", "device", logID(d.ID), "path", r.URL.Path, "err", "revoked")
		writeError(w, http.StatusUnauthorized, codeUnauthorized, "unknown or revoked device token")
		return
	}
	defer s.closeStream(r.Context(), st)
	reason := closeError
	resumeAt := "live"
	if resume {
		resumeAt = strconv.FormatInt(after, 10)
	}
	opening := []string{"device", logID(d.ID), "resume", resumeAt, "path", path}
	if probe {
		opening = append(opening, "probe", "1")
	}
	logEvent("stream open", opening...)
	defer func() {
		logEvent("stream close", "device", logID(d.ID), "lived", strconv.Itoa(int(s.hub.now().Sub(st.opened).Seconds()))+"s", "reason", reason)
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if !send(rc, w, ": connected\n\n") || !send(rc, w, streamSSEFrame(st.id)) {
		return
	}
	var seen int64
	if resume {
		head, err := s.backend.Head(r.Context())
		if err != nil {
			return
		}
		switch stale, err := s.staleResume(r.Context(), head, after); {
		case err != nil:
			return
		case stale:
			logEvent("stream reset", "device", logID(d.ID), "head", strconv.FormatInt(head, 10))
			if !send(rc, w, resetSSEFrame(head)) {
				return
			}
			seen = head
		case after <= head:
			if seen, err = s.backfill(r.Context(), rc, w, d.ID, after); err != nil {
				return
			}
		}
	}
	ping := time.NewTicker(s.ping)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			reason = closeClient
			return
		case <-st.done:
			reason = st.reason
			return
		case <-st.lagged:
			if seen, err = s.catchUp(r.Context(), rc, w, st, seen); err != nil {
				return
			}
		case ev := <-st.events:
			if ev.Seq <= seen {
				continue
			}
			if !send(rc, w, sseFrame(ev)) {
				return
			}
			seen = ev.Seq
		case <-st.ui.ready:
			for _, view := range st.ui.take() {
				if !send(rc, w, uiSSEFrame(view)) {
					return
				}
			}
		case <-ping.C:
			if !valid() {
				reason = closeRevoked
				return
			}
			if !send(rc, w, ": ping\n\n") {
				return
			}
		}
	}
}

func (s *server) catchUp(ctx context.Context, rc *http.ResponseController, w io.Writer, st *stream, seen int64) (int64, error) {
	for {
		select {
		case ev := <-st.events:
			if ev.Seq <= seen {
				continue
			}
			if !send(rc, w, sseFrame(ev)) {
				return seen, errStreamClosed
			}
			seen = ev.Seq
		default:
			s.hub.caughtUp(st)
			return s.backfill(ctx, rc, w, st.device, seen)
		}
	}
}

func (s *server) backfill(ctx context.Context, rc *http.ResponseController, w io.Writer, device string, after int64) (int64, error) {
	for {
		page, err := s.backend.Events(ctx, after)
		if err != nil {
			return after, err
		}
		for _, ev := range page {
			after = ev.Seq
			if !slices.Contains(forwardedTopics, ev.Topic) {
				continue
			}
			if !send(rc, w, sseFrame(s.replayed(ctx, device, ev))) {
				return after, errStreamClosed
			}
		}
		if len(page) < busPageSize {
			return after, nil
		}
	}
}

func (s *server) staleResume(ctx context.Context, head, after int64) (bool, error) {
	if after > head {
		return false, nil
	}
	if head-after > resumeMaxEvents {
		return true, nil
	}
	page, err := s.backend.Events(ctx, after)
	if err != nil || len(page) == 0 || page[0].Time.IsZero() {
		return false, err
	}
	return s.now().Sub(page[0].Time) > resumeMaxAge, nil
}

func resetSSEFrame(head int64) string {
	data, _ := json.Marshal(resetFrame{Seq: head})
	return "event: reset\ndata: " + string(data) + "\n\n"
}

func send[F string | []byte](rc *http.ResponseController, w io.Writer, frame F) bool {
	_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	var err error
	switch f := any(frame).(type) {
	case string:
		_, err = io.WriteString(w, f)
	case []byte:
		_, err = w.Write(f)
	}
	return err == nil && rc.Flush() == nil
}

func streamPath(r *http.Request) string {
	if strings.HasPrefix(r.RemoteAddr, relayAddrPrefix) {
		return pathRelay
	}
	return pathTailnet
}

func resumePoint(r *http.Request) (int64, bool, error) {
	raw := r.Header.Get(lastEventHeader)
	if raw == "" {
		raw = r.URL.Query().Get(afterQuery)
	}
	if raw == "" {
		return 0, false, nil
	}
	after, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || after < 0 {
		return 0, false, errBadCursor
	}
	return after, true, nil
}

func sseFrame(ev pluginsdk.Event) []byte {
	b := make([]byte, 0, len(ev.Payload)+len(ev.Topic)+len(ev.Workspace)+96)
	b = append(b, "id: "...)
	b = strconv.AppendInt(b, ev.Seq, 10)
	b = append(b, "\nevent: bus\ndata: {\"seq\":"...)
	b = strconv.AppendInt(b, ev.Seq, 10)
	b = append(b, `,"topic":`...)
	b, _ = jsontext.AppendQuote(b, ev.Topic)
	b = append(b, `,"workspace":`...)
	b, _ = jsontext.AppendQuote(b, ev.Workspace)
	b = append(b, `,"payload":`...)
	b, ok := appendCompact(b, ev.Payload)
	if !ok {
		b = append(b[:0], "id: "...)
		b = strconv.AppendInt(b, ev.Seq, 10)
		return append(b, "\nevent: bus\ndata: \n\n"...)
	}
	return append(b, "}\n\n"...)
}
