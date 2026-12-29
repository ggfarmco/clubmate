package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	pairWait   = 5 * time.Second
	settleWait = time.Second
)

var errUnsettled = errors.New("the core did not answer, so it is not known whether the change was made")

type pairRequest struct {
	Code      string     `json:"code"`
	Device    deviceInfo `json:"device"`
	Operation string     `json:"operation"`
	Replace   bool       `json:"replace"`
	Key       []byte     `json:"key"`
	Sign      []byte     `json:"sign"`
}

type deviceInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
}

type pairResponse struct {
	Token       string                 `json:"token"`
	Computer    computer               `json:"computer"`
	RelayTicket string                 `json:"relayTicket"`
	Admission   contract.LineAdmission `json:"admission"`
}

var pairRefusals = map[string]struct {
	status  int
	message string
}{
	pairBadCode: {http.StatusForbidden, "the pairing code is wrong"},
	pairUsed:    {http.StatusConflict, "this link was already used"},
	pairKnown:   {http.StatusConflict, "this device is already paired: revoke it on the computer, or make a link that replaces it"},
	pairGuest:   {http.StatusConflict, "this device belongs to another person here: revoke it on the computer first"},
	pairExpired: {http.StatusGone, "this link has expired"},
}

// pair is reachable only inside a channel that is locked to the key of this computer.
func (s *server) pair(w http.ResponseWriter, r *http.Request) {
	var req pairRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !validDevice(req.Device) || !validRequestID(req.Operation) {
		logEvent("pair", "result", "invalid")
		writeError(w, http.StatusBadRequest, codeInvalidParams, "a pairing needs a code, an operation and a device whose id, name and model are at most 128 characters")
		return
	}
	l := linkFrom(r.Context())
	if l == nil || !l.ch.Signed(req.Key, req.Device.ID, req.Sign) {
		logEvent("pair", "result", "signature")
		writeError(w, http.StatusForbidden, codePairingFailed, "the device did not prove its key")
		return
	}
	res, result, err := s.pairDevice(r.Context(), req)
	if err != nil {
		result = "not-known"
		if !errors.Is(err, errUnsettled) {
			result = pairUsed
		}
	}
	logEvent("pair", "result", result, "device", logID(req.Device.ID))
	if refusal, ok := pairRefusals[result]; ok {
		writeError(w, refusal.status, codePairingFailed, refusal.message)
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, codeFailed, err.Error())
		return
	}
	s.devices.keep(r.Context(), req.Device.ID)
	if _, err := s.companion.paired(r.Context()); err != nil {
		logf("end the pairing offer: %v", err)
	}
	s.changed()
	go s.relayDevicesChanged(context.WithoutCancel(r.Context()))
	// Through the relay the reply still needs the ticket of the link, and the device calls again at once with its own.
	if streamPath(r) == pathRelay {
		_ = s.syncTickets(r.Context(), s.pairing.ticket().Hash)
	}
	after := context.WithoutCancel(r.Context())
	onReplySent(r.Context(), func() { go func() { _ = s.syncTickets(after) }() })
	res.Computer = s.identity.get()
	writeJSON(w, http.StatusOK, res)
}

func (s *server) pairDevice(ctx context.Context, req pairRequest) (pairResponse, string, error) {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if _, busy := s.unsettled[req.Device.ID]; busy {
		return pairResponse{}, "", errUnsettled
	}
	old, paired := s.devices.byID(req.Device.ID)
	invitation, result := s.pairing.try(req.Code, paired, old.guest(), req.Replace)
	if result != pairOK {
		return pairResponse{}, result, nil
	}
	res := pairResponse{Token: newSecret(tokenPrefix), RelayTicket: newSecret(ticketPrefix)}
	b := contract.DeviceBinding{
		Device: req.Device.ID, Person: contract.PersonOwner, PublicKey: req.Key,
		TokenHash: hashToken(res.Token), TicketHash: hashToken(res.RelayTicket),
		Operation: req.Operation, Invitation: invitation,
	}
	action, expected := contract.AdmissionBind, contract.LineAdmission{}
	if paired {
		action, expected = contract.AdmissionReplace, *old.Admission
	}
	err := s.commit(ctx, action, old, expected, b, func(line contract.LineAdmission) {
		res.Admission = line
		s.devices.accept(req.Device, line, b)
		s.hub.revoke(old)
	})
	return res, result, err
}

func (s *server) revoke(ctx context.Context, id string) error {
	err := s.revokeDevice(ctx, id)
	if err != nil && !errors.Is(err, errUnsettled) {
		return err
	}
	s.devices.keep(ctx, id)
	s.changed()
	s.relayDevicesChanged(ctx)
	_ = s.syncTickets(ctx)
	return err
}

func (s *server) revokeDevice(ctx context.Context, id string) error {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	d, ok := s.devices.byID(id)
	if !ok {
		return errUnknownDevice
	}
	if _, busy := s.unsettled[id]; busy {
		s.unsettled[id] = true
		s.dropDevice(d)
		return errUnsettled
	}
	err := s.commitRevoke(ctx, d, *d.Admission)
	if err != nil && !errors.Is(err, errUnsettled) {
		// The core refuses to end a pairing that ended already, with the access of its person.
		if gone, _ := s.dropEnded(ctx); slices.Contains(gone, id) {
			return nil
		}
	}
	return err
}

// dropEnded forgets the devices whose pairing the core does not have any more. Called with pairMu held.
func (s *server) dropEnded(ctx context.Context) ([]string, error) {
	list, err := askCore[[]contract.DeviceBinding](ctx, s.ask, contract.MethodPeopleDevices, struct{}{})
	if err != nil {
		return nil, err
	}
	var gone []string
	for _, d := range s.devices.list() {
		_, busy := s.unsettled[d.ID]
		if busy || slices.ContainsFunc(list, func(b contract.DeviceBinding) bool { return b.Device == d.ID && b.Generation == d.Generation }) {
			continue
		}
		s.dropDevice(d)
		gone = append(gone, d.ID)
	}
	return gone, nil
}

// peopleChanged takes the devices of a person who lost the last access out of the index, with their lines and relay tickets.
func (s *server) peopleChanged(ctx context.Context) {
	if len(s.devices.list()) == len(s.devices.owners()) {
		return
	}
	s.pairMu.Lock()
	gone, err := s.dropEnded(ctx)
	s.pairMu.Unlock()
	if err != nil {
		logEvent("people changed", "err", err.Error())
	}
	for _, id := range gone {
		s.entered(ctx, id)
	}
}

func (s *server) dropDevice(d device) {
	s.devices.drop(d)
	s.hub.revoke(d)
}

// commitRevoke closes the device here also when the core does not answer. Called with pairMu held.
func (s *server) commitRevoke(ctx context.Context, d device, expected contract.LineAdmission) error {
	err := s.commit(ctx, contract.AdmissionRevoke, d, expected, contract.DeviceBinding{Device: d.ID, Operation: rand.Text()}, func(contract.LineAdmission) { s.dropDevice(d) })
	if errors.Is(err, errUnsettled) {
		s.dropDevice(d)
	}
	return err
}

// commit makes one change of a device in the core. The core answers a repeated operation with its
// first outcome, so a change with no answer is asked again and never made twice. Called with pairMu held.
func (s *server) commit(ctx context.Context, action string, old device, expected contract.LineAdmission, b contract.DeviceBinding, apply func(contract.LineAdmission)) error {
	ask := func() (contract.LineAdmission, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pairWait)
		defer cancel()
		return s.tun.change(ctx, action, expected, b)
	}
	line, err := ask()
	if err == nil {
		apply(line)
		return nil
	}
	logEvent("device change", "action", action, "device", logID(b.Device), "err", err.Error())
	if !outcomeUnknown(err) {
		return err
	}
	if s.unsettled == nil {
		s.unsettled = map[string]bool{}
	}
	s.unsettled[b.Device] = false
	go s.settle(b.Device, old, ask, apply)
	return errUnsettled
}

func (s *server) settle(id string, old device, ask func() (contract.LineAdmission, error), apply func(contract.LineAdmission)) {
	for pluginsdk.Sleep(s.tun.ctx, settleWait) {
		if s.settled(id, old, ask, apply) {
			s.devices.keep(s.tun.ctx, id)
			s.changed()
			return
		}
	}
}

// settled reports whether the outcome is known now. A revoke that came in the meantime is made then.
func (s *server) settled(id string, old device, ask func() (contract.LineAdmission, error), apply func(contract.LineAdmission)) bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	line, err := ask()
	if err != nil && outcomeUnknown(err) {
		return false
	}
	revoked := s.unsettled[id]
	delete(s.unsettled, id)
	switch {
	case revoked && err == nil:
		_ = s.commitRevoke(s.tun.ctx, old, line)
	case revoked:
		_ = s.commitRevoke(s.tun.ctx, old, *old.Admission)
	case err == nil:
		apply(line)
	}
	return true
}
