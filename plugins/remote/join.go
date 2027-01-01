package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
)

const (
	askTries       = 3
	boardTitleWait = 3 * time.Second
	guestsWait     = 3 * time.Second
)

var errNoInviteHost = errors.New("an invitation needs a Tailscale or HTTPS address")

type lookRequest struct {
	Code string `json:"code"`
}

type lookResponse struct {
	Computer    computer          `json:"computer"`
	From        string            `json:"from"`
	Name        string            `json:"name"`
	Handle      string            `json:"handle"`
	Workspace   string            `json:"workspace"`
	Preset      string            `json:"preset"`
	Rights      []string          `json:"rights"`
	Boards      contract.Boards   `json:"boards"`
	BoardTitles map[string]string `json:"boardTitles,omitempty"`
	ExpiresAt   time.Time         `json:"expiresAt"`
}

// joinRequest has the hashes of the secrets that the device made. The secrets themselves never come here before the first sign-in.
type joinRequest struct {
	Code       string     `json:"code"`
	Operation  string     `json:"operation"`
	Device     deviceInfo `json:"device"`
	TokenHash  string     `json:"tokenHash"`
	TicketHash string     `json:"ticketHash"`
	Key        []byte     `json:"key"`
	Sign       []byte     `json:"sign"`
}

type statusRequest struct {
	Request string `json:"request"`
	Device  string `json:"device"`
	Key     []byte `json:"key"`
	Sign    []byte `json:"sign"`
}

// joinResponse tells how a request stands. Admission comes with an Allow, and the device then opens its line.
type joinResponse struct {
	Request   string                  `json:"request"`
	State     string                  `json:"state"`
	ExpiresAt time.Time               `json:"expiresAt"`
	Computer  computer                `json:"computer"`
	Admission *contract.LineAdmission `json:"admission,omitempty"`
}

type inviteResult struct {
	Link      string `json:"link"`
	ExpiresAt string `json:"expiresAt"`
}

// lookInvite shows what an invitation gives. It spends nothing.
func (s *server) lookInvite(w http.ResponseWriter, r *http.Request) {
	var req lookRequest
	if !joinBody(w, r, &req) || !s.currentKey(w, r) {
		return
	}
	shown, err := askCore[contract.InviteShown](r.Context(), s.ask, contract.MethodInviteLook, contract.InviteLook{CodeHash: codeHash(req.Code)})
	if err != nil {
		refuseJoin(w, "look", err)
		return
	}
	logEvent("invite", "step", "look", "result", "ok")
	boards := shown.Access.Boards.Open()
	writeJSON(w, http.StatusOK, lookResponse{
		Computer: s.identity.get(), From: shown.From, Name: shown.For.Name, Handle: shown.For.Handle, Workspace: shown.WorkspaceName,
		Preset: shown.Access.Preset, Rights: shown.Access.Rights, Boards: boards,
		BoardTitles: s.boardTitles(r.Context(), shown.Workspace, boards), ExpiresAt: shown.ExpiresAt,
	})
}

// joinInvite uses the invitation for the device that proved its key on this channel. A repeat with the same operation finds the same request.
func (s *server) joinInvite(w http.ResponseWriter, r *http.Request) {
	var req joinRequest
	if !joinBody(w, r, &req) || !s.currentKey(w, r) || !proves(w, r, req.Key, req.Device.ID, req.Sign) {
		return
	}
	st, err := askCore[contract.JoinState](r.Context(), s.ask, contract.MethodInviteJoin, contract.InviteJoin{CodeHash: codeHash(req.Code), Request: contract.JoinRequest{
		Operation: req.Operation, Device: req.Device.ID, DeviceName: req.Device.Name, Model: req.Device.Model,
		PublicKey: req.Key, TokenHash: req.TokenHash, TicketHash: req.TicketHash,
	}})
	if err != nil {
		refuseJoin(w, "join", err)
		return
	}
	logEvent("invite", "step", "join", "result", "ok", "device", logID(req.Device.ID))
	s.joining(st.Workspace)
	writeJSON(w, http.StatusOK, s.joinReply(st))
}

// joinStatus answers only the device that made the request.
func (s *server) joinStatus(w http.ResponseWriter, r *http.Request) {
	var req statusRequest
	if !joinBody(w, r, &req) || !proves(w, r, req.Key, req.Device, req.Sign) {
		return
	}
	st, line, err := s.requestState(r.Context(), contract.RequestStatus{ID: req.Request, PublicKey: req.Key})
	if err != nil {
		refuseJoin(w, "status", err)
		return
	}
	out := s.joinReply(st)
	out.Admission = line
	writeJSON(w, http.StatusOK, out)
}

func (s *server) joinReply(st contract.JoinState) joinResponse {
	return joinResponse{Request: st.Request.ID, State: st.Request.State, ExpiresAt: st.Request.ExpiresAt, Computer: s.identity.get()}
}

// requestState asks how a request stands. The reply of an Allow can get lost between the core and this plugin,
// so the device that comes to ask also brings its new pairing into the index.
func (s *server) requestState(ctx context.Context, p contract.RequestStatus) (contract.JoinState, *contract.LineAdmission, error) {
	ask := func(ctx context.Context) (contract.JoinState, error) {
		return askCore[contract.JoinState](ctx, s.ask, contract.MethodRequestStatus, p)
	}
	st, err := ask(ctx)
	if err != nil || st.Device == nil {
		return st, nil, err
	}
	s.changes.RLock()
	defer s.changes.RUnlock()
	s.pairMu.Lock()
	// A revoke could have ended the pairing before the lock, and it must not end between this answer and enter.
	// Others wait for the lock meanwhile, so the answer has one short limit.
	short, cancel := context.WithTimeout(ctx, pairWait)
	defer cancel()
	var line *contract.LineAdmission
	var added bool
	if st, err = ask(short); err == nil && st.Device != nil {
		line, added, err = s.enter(ctx, st.Request, *st.Device)
	}
	s.pairMu.Unlock()
	if added {
		s.entered(ctx, st.Request.Device)
	}
	return st, line, err
}

// enter shows a pairing that the core made for a person. Called with pairMu held, right after the core named the pairing.
func (s *server) enter(ctx context.Context, r contract.JoinRequest, b contract.DeviceBinding) (*contract.LineAdmission, bool, error) {
	if s.unsettled[b.Device] != nil {
		return nil, false, errUnsettled
	}
	line, err := s.tun.lineOf(ctx, b)
	if err != nil {
		return nil, false, err
	}
	old, known := s.devices.byID(b.Device)
	if known && old.Generation == b.Generation && old.Name != "" {
		return &line, false, nil
	}
	s.devices.accept(deviceInfo{ID: r.Device, Name: r.DeviceName, Model: r.Model}, line, b)
	if known && old.Generation != b.Generation {
		s.hub.revoke(old)
	}
	return &line, true, nil
}

// entered stores and tells that a device of a person came into the index or left it.
func (s *server) entered(ctx context.Context, device string) {
	s.devices.keep(ctx, device)
	s.changed()
	after := pluginsdk.After(ctx)
	go s.relayDevicesChanged(after)
	go func() { _ = s.syncTickets(after) }()
}

// joinBody takes a request of a new device of a person. The relay does not carry one: the invitation has no address for it.
func joinBody(w http.ResponseWriter, r *http.Request, req any) bool {
	if streamPath(r) == pathRelay {
		writeError(w, http.StatusForbidden, codeNotAllowed, "an invitation of a person does not work through the relay")
		return false
	}
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		writeError(w, http.StatusBadRequest, codeInvalidParams, "the request cannot be read")
		return false
	}
	return true
}

// currentKey refuses an invitation that was made before the key of this computer changed: the two codes would never be the same.
func (s *server) currentKey(w http.ResponseWriter, r *http.Request) bool {
	keys, err := s.tun.hostKeys(r.Context())
	if err != nil {
		refuseJoin(w, "key", err)
		return false
	}
	if l := linkFrom(r.Context()); l == nil || l.ch.KeyID != keys[0].KeyID() {
		writeError(w, http.StatusGone, contract.RefusedRevoked, "This computer has a new key. Ask for a new invitation.")
		return false
	}
	return true
}

func proves(w http.ResponseWriter, r *http.Request, key []byte, device string, sign []byte) bool {
	if l := linkFrom(r.Context()); l == nil || !l.ch.Signed(key, device, sign) {
		logEvent("invite", "result", "signature")
		writeError(w, http.StatusForbidden, codePairingFailed, "the device did not prove its key")
		return false
	}
	return true
}

func refuseJoin(w http.ResponseWriter, step string, err error) {
	var reason string
	if refused, ok := errors.AsType[*jsonrpc2.Error](err); ok {
		reason = contract.ReasonIn(refused.Data)
	}
	logEvent("invite", "step", step, "result", cmp.Or(reason, "not-known"))
	if reason == "" {
		writeError(w, joinRefusal(reason), codeFailed, "This computer did not answer. Try again.")
		return
	}
	writeError(w, joinRefusal(reason), reason, toAPIError(err).Message)
}

// askCore repeats a call that got no answer. Each of these calls finds its first outcome again.
func askCore[R, P any](ctx context.Context, ask func(context.Context, string, any, any) error, method string, p P) (R, error) {
	var out R
	var err error
	for range askTries {
		out, err = askOnce[R](ctx, ask, method, p)
		if err == nil || !outcomeUnknown(err) || ctx.Err() != nil {
			break
		}
	}
	return out, err
}

func askOnce[R, P any](ctx context.Context, ask func(context.Context, string, any, any) error, method string, p P) (out R, err error) {
	ctx, cancel := context.WithTimeout(ctx, pairWait)
	defer cancel()
	err = ask(ctx, method, p, &out)
	return out, err
}

func codeHash(code string) string { return hashToken(strings.ToUpper(code)) }

// boardTitles names the boards that the access names. Without them the device shows how many there are.
func (s *server) boardTitles(ctx context.Context, workspace string, boards contract.Boards) map[string]string {
	if len(boards.Of) == 0 {
		return nil
	}
	list, err := s.boardNames(ctx, workspace)
	if err != nil {
		logEvent("invite", "step", "boards", "err", err.Error())
		return nil
	}
	out := map[string]string{}
	for _, b := range list {
		if _, named := boards.Of[b.ID]; named {
			out[b.ID] = b.Title
		}
	}
	return out
}

// invitePerson makes a link that lets one device ask for this access. It lives in the core, so a restart keeps it.
func (a *app) invitePerson(ctx context.Context, act contract.PeopleAct, in contract.Invite) (inviteResult, error) {
	code := newCode()
	in.CodeHash = codeHash(code)
	made, err := askCore[contract.Invite](ctx, a.srv.ask, contract.MethodInviteMake, contract.InviteMake{PeopleAct: act, Invite: in})
	if err != nil {
		return inviteResult{}, err
	}
	link, err := a.personLink(ctx, code, made.ExpiresAt)
	if err != nil {
		act.Operation = rand.Text()
		if undo := a.revokeInvite(ctx, act, made.ID); undo != nil {
			logEvent("invite", "step", "undo", "err", undo.Error())
		}
		return inviteResult{}, err
	}
	return inviteResult{Link: link, ExpiresAt: made.ExpiresAt.UTC().Format(time.RFC3339)}, nil
}

// personLink turns remote access on. The core has accepted the invitation before that, so a refused one opens nothing.
func (a *app) personLink(ctx context.Context, code string, expires time.Time) (string, error) {
	a.enableMu.Lock()
	defer a.enableMu.Unlock()
	if err := a.setEnabledLocked(ctx, true); err != nil {
		return "", err
	}
	key, err := a.tun.key(ctx)
	if err != nil {
		return "", err
	}
	st := a.status()
	hosts := linkHosts(st)
	if len(hosts) == 0 {
		return "", fmt.Errorf("%w: %s", errNoInviteHost, cmp.Or(st.Error, errNoTailnet))
	}
	return pairLink(linkInvite, code, hosts, st.Port, a.ident.get(), expires, tunnel.EncodeKey(key.Public()), nil), nil
}

func (a *app) revokeInvite(ctx context.Context, act contract.PeopleAct, id string) error {
	_, err := askCore[contract.Invite](ctx, a.srv.ask, contract.MethodInviteRevoke, contract.InviteRevoke{PeopleAct: act, ID: id})
	return err
}

// answerJoin lets a device in or refuses it. After an Allow the device can sign in at once.
func (a *app) answerJoin(ctx context.Context, p contract.RequestAnswer) error {
	out, err := askCore[contract.JoinAnswer](ctx, a.srv.ask, contract.MethodRequestAnswer, p)
	if err != nil || out.Device == nil {
		return err
	}
	// A repeat gets the first answer, also after a revoke, so the pairing of now is asked again.
	// The access is given: when the index does not take the device now, it does when the device asks.
	if _, _, later := a.srv.requestState(ctx, contract.RequestStatus{ID: out.Request.ID, PublicKey: out.Request.PublicKey}); later != nil {
		logEvent("invite", "step", "allow", "err", later.Error())
	}
	return nil
}
