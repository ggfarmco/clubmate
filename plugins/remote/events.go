package main

import (
	"crypto/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
)

const (
	pingInterval = 15 * time.Second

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
	subscribePattern = busPattern + "," + workspaceCreatedTopic + "," + workspaceDeletedTopic + "," + contract.TopicClientState
)

type hub struct {
	changed func()
	now     func() time.Time

	mu      sync.Mutex
	streams map[*stream]struct{}
	closed  map[string]time.Time
	// seen is when a line in front said something last, by device.
	seen   map[string]time.Time
	opened time.Time
	used   time.Time
}

type stream struct {
	id     string
	device string
	token  string
	path   string
	probe  bool
	front  bool
	heard  time.Time
	opened time.Time
	done   chan struct{}
	once   sync.Once
	reason string
}

func newHub(changed func()) *hub {
	return &hub{changed: changed, now: time.Now, closed: map[string]time.Time{}, seen: map[string]time.Time{}, streams: map[*stream]struct{}{}}
}

func (h *hub) openLine(d device, path string, probe bool, valid func() bool) (*stream, bool) {
	st := newStream(d, path, probe)
	return h.admit(st, valid)
}

func newStream(d device, path string, probe bool) *stream {
	return &stream{id: rand.Text(), device: d.ID, token: d.TokenHash, path: path, probe: probe, done: make(chan struct{})}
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
			if other.device == st.device && other.path != st.path && !other.probe {
				other.stopWith(closeSwitched)
			}
		}
	}
	h.streams[st] = struct{}{}
	st.opened = h.now()
	st.heard = st.opened
	if h.handLocked(st).inHand(st.opened, false) {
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

func (h *hub) close(st *stream) {
	st.stop()
	h.mu.Lock()
	delete(h.streams, st)
	now := h.now()
	if hand := h.handLocked(st); hand.inHand(now, true) {
		h.closed[st.device] = hand.stopped(now)
	}
	if h.handLocked(st).live(now) {
		h.used = now
	}
	last := !h.connectedLocked(st.device)
	h.mu.Unlock()
	if last {
		h.changed()
	}
}

func (h *hub) revoke(device string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.closed, device)
	delete(h.seen, device)
	for st := range h.streams {
		if st.device == device {
			st.front = false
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

func (h *hub) handLocked(st *stream) handLine {
	return handLine{front: st.front, probe: st.probe, heard: st.heard}
}

// tell keeps what the app of a device said last: in front on this line, or in the back.
func (h *hub) tell(device, line string, front bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now, known := h.now(), false
	for st := range h.streams {
		known = known || st.device == device && st.id == line
	}
	if !front {
		delete(h.closed, device)
	}
	if !known {
		return
	}
	for st := range h.streams {
		if st.device != device {
			continue
		}
		if h.handLocked(st).live(now) {
			h.used = now
		}
		st.front = front && st.id == line
	}
	if front {
		h.opened, h.seen[device] = now, now
	}
}

func (h *hub) heard(st *stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st.heard = h.now()
	if st.front && !st.probe {
		h.seen[st.device] = st.heard
	}
}

func (h *hub) heardSince(device string, t time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seen[device].After(t)
}

func (h *hub) anyHeardSince(t time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, at := range h.seen {
		if at.After(t) {
			return true
		}
	}
	return false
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
		if h.handLocked(st).inHand(now, grace) {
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

func (h *hub) hears(device string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	for st := range h.streams {
		if st.device == device && h.handLocked(st).live(now) {
			return true
		}
	}
	return false
}

func (h *hub) lastUse(now time.Time) time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.streams {
		if h.handLocked(st).live(now) {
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

func streamPath(r *http.Request) string {
	if strings.HasPrefix(r.RemoteAddr, relayAddrPrefix) {
		return pathRelay
	}
	return pathTailnet
}
