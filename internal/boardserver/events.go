package boardserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/boardwire"
)

const (
	awayAfter        = 45 * time.Second
	streamsForPerson = 16
)

var listen = method{right: confirmed, reads: true}

type hub struct {
	mu      sync.Mutex
	streams map[string][]*stream
	ended   bool
}

type stream struct {
	person string
	poke   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
}

type told struct {
	boardwire.Event
	macOn bool
}

func newHub() *hub {
	return &hub{streams: map[string][]*stream{}}
}

func (h *hub) open(ctx context.Context, person string) (*stream, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended {
		return nil, false
	}
	st := &stream{person: person, poke: make(chan struct{}, 1)}
	st.ctx, st.cancel = context.WithCancel(ctx)
	list := h.streams[person]
	if len(list) >= streamsForPerson {
		list[0].cancel()
		list = list[1:]
	}
	h.streams[person] = append(slices.Clone(list), st)
	return st, true
}

func (h *hub) leave(st *stream) {
	st.cancel()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.streams[st.person] = slices.DeleteFunc(h.streams[st.person], func(x *stream) bool { return x == st })
	if len(h.streams[st.person]) == 0 {
		delete(h.streams, st.person)
	}
}

func (h *hub) wake() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, list := range h.streams {
		for _, st := range list {
			select {
			case st.poke <- struct{}{}:
			default:
			}
		}
	}
}

func (h *hub) drop(person string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, st := range h.streams[person] {
		st.cancel()
	}
}

func (h *hub) dropAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, list := range h.streams {
		for _, st := range list {
			st.cancel()
		}
	}
}

func (h *hub) end() {
	h.mu.Lock()
	h.ended = true
	h.mu.Unlock()
	h.dropAll()
}

func (s *Server) events(w http.ResponseWriter, r *http.Request, entry *entry) error {
	entry.method = "events"
	token := bearer(r)
	who, _, err := s.counters(r.Context(), token)
	if err != nil {
		return err
	}
	st, ok := s.hub.open(r.Context(), who.person)
	if !ok {
		return refuse(boardwire.CodeServerError, "The server stops.")
	}
	defer s.hub.leave(st)
	out := http.NewResponseController(w)
	if err := out.SetReadDeadline(time.Time{}); err != nil {
		return err
	}
	head := w.Header()
	head.Set("Content-Type", "text/event-stream")
	head.Set("Cache-Control", "no-cache, no-transform")
	head.Set("X-Accel-Buffering", "no")
	send := func(text string) bool {
		if out.SetWriteDeadline(time.Now().Add(s.streamWrite)) != nil {
			return false
		}
		_, err := io.WriteString(w, text)
		return err == nil && out.Flush() == nil && out.SetWriteDeadline(time.Time{}) == nil
	}
	if !send(": open\n\n") {
		return nil
	}
	tick := time.NewTicker(s.keepAlive)
	defer tick.Stop()
	last := map[string]told{}
	for {
		_, now, err := s.counters(st.ctx, token)
		if err != nil {
			return nil
		}
		if text := news(last, now); text != "" && !send(text) {
			return nil
		}
		last = now
		select {
		case <-st.ctx.Done():
			return nil
		case <-st.poke:
		case <-tick.C:
			if !send(": on\n\n") {
				return nil
			}
		}
	}
}

func (s *Server) counters(ctx context.Context, token string) (caller, map[string]told, error) {
	var who caller
	out := map[string]told{}
	err := s.store.read(ctx, func(t *tx) error {
		now := s.cfg.Now()
		v, err := allow(t, now, token, listen, "")
		if err != nil {
			return err
		}
		who = v.who
		list, err := visible(t, who.person)
		for _, b := range list {
			e := told{Event: boardwire.Event{Board: b.id, Seq: b.seq}, macOn: present(b.seenAt, now)}
			if b.engineDevice == who.device {
				e.People = b.peopleNo
			}
			out[b.id] = e
		}
		return err
	})
	return who, out, err
}

func news(last, now map[string]told) string {
	var changed []boardwire.Event
	for name, e := range now {
		if last[name] != e {
			changed = append(changed, e.Event)
		}
	}
	for name, e := range last {
		if _, still := now[name]; !still {
			changed = append(changed, boardwire.Event{Board: name, Seq: e.Seq})
		}
	}
	text := ""
	for _, e := range changed {
		raw, err := json.Marshal(e)
		if err != nil {
			continue
		}
		text += fmt.Sprintf("data: %s\n\n", raw)
	}
	return text
}
