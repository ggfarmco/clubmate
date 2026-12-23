package boardserver

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"modernc.org/sqlite"

	"clubmate/pkg/boardwire"
)

const (
	maxJoin     = 16 << 10
	noncePlace  = "{{nonce}}"
	ipv6Network = 64
)

var (
	//go:embed join.html
	joinPage string

	statuses = map[string]int{
		boardwire.CodeBadRequest:    http.StatusBadRequest,
		boardwire.CodeNoAccess:      http.StatusForbidden,
		boardwire.CodeNotFound:      http.StatusNotFound,
		boardwire.CodeLinkUsed:      http.StatusGone,
		boardwire.CodeLinkExpired:   http.StatusGone,
		boardwire.CodeLinkCancelled: http.StatusGone,
		boardwire.CodeTooManyTries:  http.StatusTooManyRequests,
		boardwire.CodeStaleStorage:  http.StatusConflict,
		boardwire.CodeEngineMoved:   http.StatusConflict,
		boardwire.CodeTooOldClient:  http.StatusUpgradeRequired,
		boardwire.CodeServerFull:    http.StatusInsufficientStorage,
		boardwire.CodeServerError:   http.StatusInternalServerError,
	}
)

type entry struct {
	method string
	board  string
	cause  string
}

type handler func(w http.ResponseWriter, r *http.Request, entry *entry) error

type answer struct {
	http.ResponseWriter
	status int
}

func (a *answer) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
	a.ResponseWriter.WriteHeader(status)
}

func (a *answer) Write(b []byte) (int, error) {
	if a.status == 0 {
		a.status = http.StatusOK
	}
	return a.ResponseWriter.Write(b)
}

func (a *answer) Unwrap() http.ResponseWriter { return a.ResponseWriter }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET "+boardwire.PathHello, s.route("hello", s.hello))
	mux.Handle("GET /join", s.route("join.page", page))
	mux.Handle("GET /host", s.route("join.page", page))
	mux.Handle("POST "+boardwire.PathJoin, s.route("join", current(s.joinCall)))
	mux.Handle("POST "+boardwire.PathRPC, s.route("rpc", current(s.rpc)))
	mux.Handle("GET "+boardwire.PathEvents, s.route("events", current(s.events)))
	mux.Handle("GET "+boardwire.PathBlobs+"{board}/{sum}", s.route("blob.get", current(s.getBlob)))
	mux.Handle("PUT "+boardwire.PathBlobs+"{board}/{sum}", s.route("blob.put", current(s.putBlob)))
	return mux
}

func (s *Server) route(name string, h handler) http.Handler {
	return http.HandlerFunc(func(raw http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w, e := &answer{ResponseWriter: raw}, &entry{method: name}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		defer func() {
			if p := recover(); p != nil {
				s.cfg.Log.Printf("%s panicked\n%s", e.method, debug.Stack())
				if w.status == 0 {
					s.answerError(w, errors.New("panic"), e)
				}
			}
			s.cfg.Log.Print(e.line(w.status, time.Since(start)))
		}()
		if err := h(w, r, e); err != nil {
			s.answerError(w, err, e)
		}
		if w.status == 0 {
			reply(w, http.StatusOK, nil, nil)
		}
	})
}

func (e *entry) line(status int, took time.Duration) string {
	out := e.method + " " + strconv.Itoa(status) + " " + took.Round(time.Millisecond).String()
	if e.board != "" {
		out += " " + e.board
	}
	if e.cause != "" {
		out += " (" + e.cause + ")"
	}
	return out
}

func (s *Server) answerError(w *answer, err error, e *entry) {
	refused := new(boardwire.Error)
	switch {
	case errors.As(err, &refused):
	case full(err):
		refused, e.cause = refuse(boardwire.CodeServerFull, "The server is full or busy. Nothing was stored."), cause(err)
	default:
		refused, e.cause = refuse(boardwire.CodeServerError, "The server has a problem. Try again later."), cause(err)
	}
	if w.status == 0 {
		w.Header().Del("Content-Length")
		reply(w, statuses[refused.Code], nil, refused)
	}
}

func (s *Server) hello(w http.ResponseWriter, _ *http.Request, _ *entry) error {
	raw, err := json.Marshal(boardwire.Hello{Protocol: boardwire.Protocol, Min: boardwire.MinProtocol, Version: s.cfg.Version})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
	return nil
}

func (s *Server) joinCall(w http.ResponseWriter, r *http.Request, _ *entry) error {
	var args boardwire.JoinArgs
	if err := readJSON(r, maxJoin, &args); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	out, err := s.join(ctx, s.address(r), bearer(r), args)
	if err != nil {
		return err
	}
	reply(w, http.StatusOK, out, nil)
	return nil
}

func (s *Server) rpc(w http.ResponseWriter, r *http.Request, entry *entry) error {
	defer func() { _, _ = io.Copy(io.Discard, io.LimitReader(r.Body, boardwire.MaxPublish)) }()
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	limit := int64(boardwire.MaxRequest)
	token := bearer(r)
	err := s.store.read(ctx, func(t *tx) error {
		who, err := findCaller(t, token)
		if err != nil {
			return err
		}
		publishes, err := t.has(`SELECT 1 FROM boards WHERE engine_device = ?`, who.device)
		if publishes {
			limit = boardwire.MaxPublish
		}
		return err
	})
	if err != nil {
		return err
	}
	var c boardwire.Call
	size := counter{Reader: r.Body}
	r.Body = io.NopCloser(&size)
	if err := readJSON(r, limit, &c); err != nil {
		return err
	}
	if size.n > boardwire.MaxRequest && c.Method != boardwire.MethodPublish {
		return tooLarge()
	}
	out, err := s.call(ctx, token, c, entry)
	if err != nil {
		return err
	}
	reply(w, http.StatusOK, out, nil)
	return nil
}

func page(w http.ResponseWriter, _ *http.Request, _ *entry) error {
	nonce := rand.Text()
	head := w.Header()
	head.Set("Content-Type", "text/html; charset=utf-8")
	head.Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	head.Set("Referrer-Policy", "no-referrer")
	head.Set("X-Frame-Options", "DENY")
	_, _ = io.WriteString(w, strings.ReplaceAll(joinPage, noncePlace, nonce))
	return nil
}

func current(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, e *entry) error {
		protocol, _ := strconv.Atoi(r.Header.Get(boardwire.ProtocolHeader))
		if protocol < boardwire.MinProtocol {
			return refuse(boardwire.CodeTooOldClient, "This Clubmate is too old for the server. Update Clubmate.")
		}
		return h(w, r, e)
	}
}

func (s *Server) address(r *http.Request) string {
	from := r.RemoteAddr
	if ap, err := netip.ParseAddrPort(from); err == nil {
		from = ap.Addr().String()
	}
	if hops := r.Header.Values("X-Forwarded-For"); s.cfg.BehindProxy && len(hops) > 0 {
		last := hops[len(hops)-1]
		from = strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:])
	}
	addr, err := netip.ParseAddr(from)
	if err != nil {
		return "unknown"
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	network, err := addr.Prefix(ipv6Network)
	if err != nil {
		return "unknown"
	}
	return network.String()
}

type counter struct {
	io.Reader
	n int64
}

func (c *counter) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.n += int64(n)
	return n, err
}

func readJSON(r *http.Request, limit int64, into any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	switch {
	case err != nil:
		return badRequest("The request did not arrive as a whole.")
	case int64(len(raw)) > limit:
		return tooLarge()
	case json.Unmarshal(raw, into) != nil:
		return badRequest("The request is not valid JSON.")
	}
	return nil
}

func reply(w http.ResponseWriter, status int, result any, refused *boardwire.Error) {
	raw, err := encodeReply(result, refused)
	if err != nil {
		status = http.StatusInternalServerError
		raw, _ = encodeReply(nil, refuse(boardwire.CodeServerError, "The server has a problem. Try again later."))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func bearer(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(token)
}

func tooLarge() error {
	return badRequest("The request is too large.")
}

func cause(err error) string {
	var (
		lite *sqlite.Error
		file *fs.PathError
		no   syscall.Errno
	)
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "cut off"
	case errors.As(err, &lite):
		return "sqlite " + strconv.Itoa(lite.Code())
	case errors.As(err, &file) && errors.As(file.Err, &no):
		return file.Op + ": " + no.Error()
	case errors.As(err, &no):
		return no.Error()
	}
	return "internal"
}
