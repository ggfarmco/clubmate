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
	rotateWait = 10 * time.Second
	rotatePoll = 20 * time.Millisecond
)

var (
	errUnsettled = errors.New("the core did not answer, so it is not known whether the change was made")
	errChanging  = errors.New("A device is changing. Try again.")
)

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

// busyDevice is a device with a change whose outcome is not known yet. pairMu guards it.
type busyDevice struct {
	// operation is of the pairing that the core was asked to make.
	operation string
	// revoke is set when the device has to go, whatever the outcome is.
	revoke *revokeWish
	// asked closes when the first question to the core has ended.
	asked chan struct{}
}

func (s *server) pairDevice(ctx context.Context, req pairRequest) (pairResponse, string, error) {
	s.changes.RLock()
	defer s.changes.RUnlock()
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if s.waitBusy(req.Device.ID) != nil {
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
	err := s.commit(ctx, action, expected, b, func(line contract.LineAdmission) {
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

// revokeDevice closes the device here at once. What the core does not confirm is asked again, also after a restart.
func (s *server) revokeDevice(ctx context.Context, id string) error {
	s.changes.RLock()
	defer s.changes.RUnlock()
	s.pairMu.Lock()
	busy := s.waitBusy(id)
	d, ok := s.devices.byID(id)
	if !ok {
		s.pairMu.Unlock()
		return errUnknownDevice
	}
	wish := revokeWish{Device: id, Generation: d.Generation, Operation: d.Admission.Operation}
	pending := busy != nil
	if pending {
		wish.Operation = busy.operation
	} else {
		busy = s.occupy(id, "")
	}
	busy.revoke = &wish
	s.devices.revokes.add(wish)
	s.dropDevice(d)
	s.pairMu.Unlock()
	s.devices.revokes.save()
	if pending {
		return errUnsettled
	}
	defer close(busy.asked)
	err := s.askRevoke(ctx, id, *d.Admission)
	// The core refuses to end a pairing that ended already, with the access of its person.
	if err == nil || !outcomeUnknown(err) && s.tryRevoke(ctx, wish) {
		s.revokeDone(wish)
		return nil
	}
	go s.keepRevoking(wish, settleWait)
	return errUnsettled
}

func (s *server) askRevoke(ctx context.Context, id string, expected contract.LineAdmission) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pairWait)
	defer cancel()
	_, err := s.tun.change(ctx, contract.AdmissionRevoke, expected, contract.DeviceBinding{Device: id, Operation: rand.Text()})
	if err != nil {
		logEvent("device change", "action", contract.AdmissionRevoke, "device", logID(id), "err", err.Error())
	}
	return err
}

// tryRevoke reports whether the pairing is gone for certain. A refusal alone does not say that.
func (s *server) tryRevoke(ctx context.Context, w revokeWish) bool {
	list, err := askOnce[[]contract.DeviceBinding](context.WithoutCancel(ctx), s.ask, contract.MethodPeopleDevices, struct{}{})
	if err != nil {
		logEvent("read the pairings", "device", logID(w.Device), "err", err.Error())
		return false
	}
	i := slices.IndexFunc(list, w.names)
	return i < 0 || s.askRevoke(ctx, w.Device, contract.LineAdmission{DeviceGeneration: list[i].Generation, Operation: list[i].Operation}) == nil
}

func (s *server) keepRevoking(w revokeWish, wait time.Duration) {
	for pluginsdk.Sleep(s.tun.ctx, wait) {
		s.changes.RLock()
		done := s.tryRevoke(s.tun.ctx, w)
		s.changes.RUnlock()
		if done {
			s.revokeDone(w)
			s.devices.keep(s.tun.ctx, w.Device)
			s.changed()
			return
		}
		wait = min(max(2*wait, settleWait), pairWait)
	}
}

func (s *server) revokeDone(w revokeWish) {
	s.pairMu.Lock()
	s.devices.revokes.remove(w)
	delete(s.unsettled, w.Device)
	s.pairMu.Unlock()
	s.devices.revokes.save()
}

// resumeRevokes goes on with the revokes that nobody works on: those of the last run, before the doors open.
func (s *server) resumeRevokes() {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	for _, w := range s.devices.revokes.list() {
		if s.unsettled[w.Device] != nil {
			continue
		}
		if d, ok := s.devices.byID(w.Device); ok && w.names(contract.DeviceBinding{Device: d.ID, Generation: d.Generation, Operation: d.Admission.Operation}) {
			s.dropDevice(d)
		}
		busy := s.occupy(w.Device, "")
		busy.revoke = &w
		close(busy.asked)
		go s.keepRevoking(w, 0)
	}
}

// peopleChanged takes the devices of a person who lost the last access out of the index, with their lines and relay tickets.
func (s *server) peopleChanged(ctx context.Context) {
	s.pairMu.Lock()
	had := s.devices.list()
	s.pairMu.Unlock()
	if !slices.ContainsFunc(had, device.guest) {
		return
	}
	list, err := askCore[[]contract.DeviceBinding](ctx, s.ask, contract.MethodPeopleDevices, struct{}{})
	if err != nil {
		logEvent("people changed", "err", err.Error())
		return
	}
	for _, id := range s.dropEnded(had, list) {
		s.entered(ctx, id)
	}
}

// dropEnded forgets the pairings of had that the core does not have any more. One that came after had was read stays.
func (s *server) dropEnded(had []device, list []contract.DeviceBinding) []string {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	var gone []string
	for _, d := range had {
		if s.unsettled[d.ID] != nil || slices.ContainsFunc(list, func(b contract.DeviceBinding) bool { return b.Device == d.ID && b.Generation == d.Generation }) {
			continue
		}
		if now, ok := s.devices.byID(d.ID); ok && now.same(d) {
			s.dropDevice(d)
			gone = append(gone, d.ID)
		}
	}
	return gone
}

func (s *server) dropDevice(d device) {
	s.devices.drop(d)
	s.hub.revoke(d)
}

// waitBusy waits for the first question about this device, and returns its change when the outcome is still not known.
// Called with pairMu held, which it gives back while it waits: a silent core holds up this device only.
func (s *server) waitBusy(id string) *busyDevice {
	for {
		busy := s.unsettled[id]
		if busy == nil {
			return nil
		}
		select {
		case <-busy.asked:
			return busy
		default:
		}
		s.pairMu.Unlock()
		<-busy.asked
		s.pairMu.Lock()
	}
}

func (s *server) occupy(id, operation string) *busyDevice {
	if s.unsettled == nil {
		s.unsettled = map[string]*busyDevice{}
	}
	busy := &busyDevice{operation: operation, asked: make(chan struct{})}
	s.unsettled[id] = busy
	return busy
}

// changing reports whether some change still names the machine key of now.
func (s *server) changing() bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return len(s.unsettled) > 0 || len(s.devices.revokes.list()) > 0
}

// commit makes one pairing in the core. The core answers a repeated operation with its first outcome,
// so a change with no answer is asked again and never made twice. Called with pairMu held, which it gives back while it asks.
func (s *server) commit(ctx context.Context, action string, expected contract.LineAdmission, b contract.DeviceBinding, apply func(contract.LineAdmission)) error {
	ask := func() (contract.LineAdmission, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pairWait)
		defer cancel()
		return s.tun.change(ctx, action, expected, b)
	}
	busy := s.occupy(b.Device, b.Operation)
	s.pairMu.Unlock()
	line, err := ask()
	s.pairMu.Lock()
	defer close(busy.asked)
	if err != nil {
		logEvent("device change", "action", action, "device", logID(b.Device), "err", err.Error())
		if outcomeUnknown(err) {
			go s.settle(b.Device, ask, apply)
			return errUnsettled
		}
	}
	delete(s.unsettled, b.Device)
	if err == nil {
		apply(line)
	}
	return err
}

func (s *server) settle(id string, ask func() (contract.LineAdmission, error), apply func(contract.LineAdmission)) {
	for pluginsdk.Sleep(s.tun.ctx, settleWait) {
		if s.settled(id, ask, apply) {
			s.devices.keep(s.tun.ctx, id)
			s.changed()
			return
		}
	}
}

// settled reports whether the outcome is known now. A revoke that came in the meantime is made then.
func (s *server) settled(id string, ask func() (contract.LineAdmission, error), apply func(contract.LineAdmission)) bool {
	s.changes.RLock()
	defer s.changes.RUnlock()
	line, err := ask()
	if err != nil && outcomeUnknown(err) {
		return false
	}
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if w := s.unsettled[id].revoke; w != nil {
		go s.keepRevoking(*w, 0)
		return true
	}
	delete(s.unsettled, id)
	if err == nil {
		apply(line)
	}
	return true
}
