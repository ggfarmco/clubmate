package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
)

const (
	maxBodyBytes      = 16 << 20
	maxDeviceField    = 128
	maxMacs           = 64
	maxAppFeatures    = 64
	requestTimeout    = 2 * time.Minute
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	idleTimeout       = 2 * time.Minute
	maxHeaderBytes    = 64 << 10
	jsonContentType   = "application/json; charset=utf-8"
	jsonrpcInvalid    = -32602
	oldPairPath       = "/v1/pair"
)

const (
	codeUnauthorized  = "unauthorized"
	codePairingFailed = "pairing_failed"
	codeNotAllowed    = "not_allowed"
	codeInvalidParams = "invalid_params"
	codeFailed        = "failed"
	codeRefused       = "refused"
	codeTooLarge      = "too_large"
)

type server struct {
	access   func() bool
	attempts attemptBudget
	backend  backend
	// ask calls a method of the core.
	ask       func(ctx context.Context, method string, params, result any) error
	devices   *deviceStore
	companion *companionStore
	pairing   *pairing
	hub       *hub
	identity  *identity
	relay     *relayClient
	tun       *tunnelClient
	requests  *requestLog
	dial      func(ctx context.Context) (net.Conn, error)
	ups       relayUps
	changed   func()
	// joining draws the page of the people of a workspace again.
	joining   func(workspace string)
	watching  func(contract.RemoteWatching)
	ping      time.Duration
	now       func() time.Time
	presence  presence
	quiet     *quietLog
	returns   *returnTracker
	startedAt time.Time

	relayAlert relayAlert
	pushBudget time.Duration
	lineWait   time.Duration

	// changes keeps a change of a device apart from a new machine key. Only the outermost call of a change takes it,
	// once, and before pairMu; the order goes on with keyMu and mu of the tunnel.
	changes sync.RWMutex
	pairMu  sync.Mutex
	// unsettled holds the devices with a change whose outcome is not known yet. pairMu guards it.
	unsettled map[string]*busyDevice
}

type computer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Colour string `json:"colour"`
	Model  string `json:"model,omitempty"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorBody struct {
	Error apiError `json:"error"`
}

type rpcRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type macsRequest struct {
	Macs []macInfo `json:"macs"`
}

type colourRequest struct {
	Colour string `json:"colour"`
}

type nameRequest struct {
	Name string `json:"name"`
}

type identityResult struct {
	Computer computer `json:"computer"`
}

type deviceCtxKey struct{}

// handler answers what came out of a protected channel, and the few old paths that only ask for an update.
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+tunnel.PairPath, s.pair)
	mux.HandleFunc("POST "+tunnel.ProbePath, s.probe)
	mux.HandleFunc("POST "+tunnel.InviteLookPath, s.lookInvite)
	mux.HandleFunc("POST "+tunnel.InviteJoinPath, s.joinInvite)
	mux.HandleFunc("POST "+tunnel.RequestStatusPath, s.joinStatus)
	mux.HandleFunc("GET "+tunnel.StreamPath, s.line)
	mux.HandleFunc("POST "+tunnel.StreamUpPath, s.lineUp)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, codeNotAllowed, errAdmission.Error())
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") || r.URL.Path == "/v1" {
			status := http.StatusUpgradeRequired
			switch r.URL.Path {
			case oldPairPath:
				status = http.StatusForbidden
			case "/v1/rpc":
				status = http.StatusOK
			}
			writeError(w, status, "update_required", "Update Clubmate on this device")
			return
		}
		if !s.admitted() || s.attempts == nil || linkFrom(r.Context()) == nil {
			writeError(w, http.StatusForbidden, codeNotAllowed, errAdmission.Error())
			return
		}
		switch mode := pairingMode(r.Context()); {
		case mode == pairingSpent:
			writeError(w, http.StatusUnauthorized, codeUnauthorized, "a pairing channel takes one request")
			return
		case mode == pairingOpen && (r.Method != http.MethodPost || r.URL.Path != tunnel.PairPath):
			writeError(w, http.StatusUnauthorized, codeUnauthorized, "this relay ticket is for pairing only")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		mux.ServeHTTP(w, r)
	})
}

func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

func (s *server) syncTickets(ctx context.Context, keep ...string) error {
	if s.tun == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, relaySyncTimeout)
	defer cancel()
	err := s.tun.syncTickets(ctx, keep...)
	if err != nil {
		logf("send the ticket set to the relay: %v", err)
	}
	return err
}

func (s *server) ticketKind(hash string) ticketKind {
	if hash == "" {
		return ticketUnknown
	}
	if s.devices.hasTicket(hash) {
		return ticketDevice
	}
	if live, ok := s.pairing.liveTicket(); ok && live.Hash == hash {
		return ticketPairing
	}
	return ticketUnknown
}

func (s *server) ticketSet(keep ...string) []tunnelrelay.Ticket {
	list := s.devices.tickets()
	room := tunnelrelay.MaxTickets - 1
	if len(list) > room {
		list = list[:room]
	}
	if live, ok := s.pairing.liveTicket(); ok {
		list = append(list, live)
	}
	for _, h := range keep {
		if h != "" && !slices.ContainsFunc(list, func(t tunnelrelay.Ticket) bool { return t.Hash == h }) {
			list = append(list, tunnelrelay.Ticket{Hash: h, Exp: s.pairing.ticket().Exp})
		}
	}
	return list
}

func (s *server) macs(ctx context.Context, d device, macs []macInfo) error {
	if !validMacs(macs) {
		return &apiError{Code: codeInvalidParams, Message: "at most 64 macs, names and colours at most 128 characters"}
	}
	changed, err := s.devices.setMacs(ctx, d, macs)
	if err != nil {
		return err
	}
	// A Mac tells no other Macs, so a colour picked for it could be one that a phone shows already.
	if d.Model != macModel {
		if _, err := s.identity.ensureColour(ctx, s.devices.usedColours()); err != nil {
			return err
		}
	}
	if changed {
		s.changed()
	}
	return nil
}

func (s *server) setIdentityColour(ctx context.Context, colour string) (identityResult, error) {
	c, err := s.identity.setColour(ctx, colour)
	if errors.Is(err, errBadColour) {
		return identityResult{}, &apiError{Code: codeInvalidParams, Message: err.Error()}
	}
	if err != nil {
		return identityResult{}, err
	}
	return identityResult{Computer: c}, nil
}

func (s *server) setIdentityName(ctx context.Context, name string) (identityResult, error) {
	c, err := s.identity.setName(ctx, name)
	if errors.Is(err, errBadName) {
		return identityResult{}, &apiError{Code: codeInvalidParams, Message: err.Error()}
	}
	if err != nil {
		return identityResult{}, err
	}
	return identityResult{Computer: c}, nil
}

func withDevice(ctx context.Context, d device) context.Context {
	return context.WithValue(ctx, deviceCtxKey{}, d.ID)
}

func (e *apiError) Error() string {
	return e.Code + ": " + e.Message
}

func validDevice(d deviceInfo) bool {
	return d.ID != "" && len(d.ID) <= maxDeviceField && len(d.Name) <= maxDeviceField && len(d.Model) <= maxDeviceField
}

func validApp(app *phoneApp) bool {
	return app == nil || len(app.Version) <= maxDeviceField && len(app.Build) <= maxDeviceField && len(app.Features) <= maxAppFeatures && !slices.ContainsFunc(app.Features, func(f string) bool {
		return len(f) > maxDeviceField
	})
}

func validMacs(macs []macInfo) bool {
	return len(macs) <= maxMacs && !slices.ContainsFunc(macs, func(m macInfo) bool {
		return len(m.Name) > maxDeviceField || len(m.Colour) > maxDeviceField
	})
}

func toAPIError(err error) apiError {
	var api *apiError
	if errors.As(err, &api) {
		return *api
	}
	var rpcErr *jsonrpc2.Error
	if errors.As(err, &rpcErr) {
		code := codeFailed
		if rpcErr.Code == jsonrpcInvalid {
			code = codeInvalidParams
		}
		if reason := contract.ReasonIn(rpcErr.Data); reason != "" {
			code = reason
		} else if pluginRefusal(err) {
			code = codeRefused
		}
		if pe, ok := pluginsdk.PluginErrorOf(err); ok {
			return apiError{Code: code, Message: pe.Message}
		}
		return apiError{Code: code, Message: rpcErr.Message}
	}
	return apiError{Code: codeFailed, Message: err.Error()}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: apiError{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", jsonContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func presentedToken(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token, ok && token != ""
}
