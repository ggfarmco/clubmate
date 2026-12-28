package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/contract"
)

const (
	legacyDevicesKey = "devices"
	devicePrefix     = "device/"
	forgetPrefix     = "forget/"
	pairingsKey      = "pairings"
	tokenPrefix      = "cmt_"
	tokenBytes       = 32
	ticketPrefix     = "cmk_"
	seenPersistAt    = time.Minute
)

var errUnknownDevice = errors.New("unknown device")

type device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Model     string    `json:"model"`
	PairedAt  time.Time `json:"pairedAt"`
	LastSeen  time.Time `json:"lastSeen"`
	TokenHash string    `json:"tokenHash"`

	TicketHash string    `json:"ticketHash,omitempty"`
	Macs       []macInfo `json:"macs,omitempty"`

	PushToken       string `json:"pushToken,omitempty"`
	PushEnvironment string `json:"pushEnvironment,omitempty"`

	App *phoneApp `json:"app,omitempty"`
	// Caps is what the app said it can do when it signed in on its line.
	Caps []string `json:"caps,omitempty"`

	Pairing int64 `json:"-"`
}

type phoneApp struct {
	Version  string   `json:"version"`
	Build    string   `json:"build"`
	Features []string `json:"features,omitempty"`
}

type deviceStore struct {
	kv  kvStore
	now func() time.Time

	writeMu  sync.Mutex
	saveMu   sync.Mutex
	mu       sync.Mutex
	devices  []device
	saved    map[string]time.Time
	pairings int64
}

func newDeviceStore(kv kvStore, now func() time.Time) *deviceStore {
	return &deviceStore{kv: kv, now: now, saved: map[string]time.Time{}}
}

func (s *deviceStore) load(ctx context.Context) error {
	keys, err := s.kv.StorageList(ctx, devicePrefix)
	if err != nil {
		return err
	}
	list := make([]device, 0, len(keys))
	for _, k := range keys {
		var d device
		found, err := s.kv.StorageGet(ctx, k, &d)
		if err != nil {
			return err
		}
		if found && d.ID != "" {
			list = append(list, d)
		}
	}
	if list, err = s.migrate(ctx, list); err != nil {
		return err
	}
	marks, err := s.kv.StorageList(ctx, forgetPrefix)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(d device) bool { return slices.Contains(marks, forgetPrefix+d.ID) })
	var pairings int64
	if _, err := s.kv.StorageGet(ctx, pairingsKey, &pairings); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices, s.pairings = list, pairings
	for i, d := range list {
		s.saved[d.ID] = d.LastSeen
		s.devices[i].Pairing = pairings
	}
	return nil
}

func (s *deviceStore) nextPairing(ctx context.Context) (int64, error) {
	next := s.lastPairing() + 1
	if err := s.kv.StorageSet(ctx, pairingsKey, next); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pairings = next
	return next, nil
}

func (s *deviceStore) lastPairing() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pairings
}

func (s *deviceStore) renumber(id string, pairing int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.devices, func(d device) bool { return d.ID == id }); i >= 0 {
		s.devices[i].Pairing = max(s.devices[i].Pairing, pairing)
	}
}

func (s *deviceStore) tokenHash(id string) string {
	d, _ := s.byID(id)
	return d.TokenHash
}

func (s *deviceStore) byID(id string) (device, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.devices, func(d device) bool { return d.ID == id }); i >= 0 {
		return s.devices[i], true
	}
	return device{}, false
}

func (s *deviceStore) add(ctx context.Context, info deviceInfo, pairing int64) (string, string, error) {
	token := newSecret(tokenPrefix)
	ticket := newSecret(ticketPrefix)
	now := s.now()
	id := info.ID
	d := device{ID: id, Name: info.Name, Model: info.Model, PairedAt: now, LastSeen: now, TokenHash: hashToken(token), TicketHash: hashToken(ticket), Pairing: pairing}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(old device) bool { return old.ID == id })
	var prev *device
	if i >= 0 {
		prev = new(s.devices[i])
		s.devices = slices.Delete(s.devices, i, i+1)
	}
	prevSaved, hadSaved := s.saved[id]
	s.devices = append(s.devices, d)
	s.saved[id] = now
	s.mu.Unlock()
	if err := s.persist(ctx, id); err != nil {
		s.undoAdd(d, prev, prevSaved, hadSaved)
		return "", "", err
	}
	return token, ticket, nil
}

func (s *deviceStore) hasTicket(hash string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.devices, func(d device) bool { return d.TicketHash == hash })
}

func (s *deviceStore) tickets() []tunnelrelay.Ticket {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.Clone(s.devices)
	slices.SortStableFunc(list, func(a, b device) int { return b.PairedAt.Compare(a.PairedAt) })
	out := make([]tunnelrelay.Ticket, 0, len(list))
	for _, d := range list {
		if d.TicketHash != "" {
			out = append(out, tunnelrelay.Ticket{Hash: d.TicketHash})
		}
	}
	return out
}

func (s *deviceStore) authenticate(ctx context.Context, token string) (device, bool) {
	sum := hashToken(token)
	now := s.now()
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d device) bool {
		return subtle.ConstantTimeCompare([]byte(d.TokenHash), []byte(sum)) == 1
	})
	if i < 0 {
		s.mu.Unlock()
		return device{}, false
	}
	s.devices[i].LastSeen = now
	d := s.devices[i]
	persist := now.Sub(s.saved[d.ID]) >= seenPersistAt
	if persist {
		s.saved[d.ID] = now
	}
	s.mu.Unlock()
	if persist {
		if err := s.persist(ctx, d.ID); err != nil {
			logEvent("save device", "device", logID(d.ID), "err", err.Error())
		}
	}
	return d, true
}

func (s *deviceStore) valid(d device) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.devices, func(cur device) bool {
		return cur.ID == d.ID && subtle.ConstantTimeCompare([]byte(cur.TokenHash), []byte(d.TokenHash)) == 1
	})
}

func (s *deviceStore) revoke(ctx context.Context, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.tokenHash(id) == "" {
		return errUnknownDevice
	}
	if err := s.kv.StorageSet(ctx, forgetPrefix+id, true); err != nil {
		return errors.Join(err, s.kv.StorageDelete(ctx, forgetPrefix+id))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices = slices.DeleteFunc(s.devices, func(d device) bool { return d.ID == id })
	delete(s.saved, id)
	return nil
}

func (s *deviceStore) revoking(ctx context.Context, id string) (bool, error) {
	var marked bool
	_, err := s.kv.StorageGet(ctx, forgetPrefix+id, &marked)
	return marked, err
}

func (s *deviceStore) setMacs(ctx context.Context, id string, macs []macInfo) (bool, error) {
	return s.edit(ctx, id, func(d *device) bool {
		same := slices.Equal(d.Macs, macs)
		d.Macs = slices.Clone(macs)
		return !same
	})
}

func (s *deviceStore) setApp(ctx context.Context, id string, app *phoneApp) error {
	_, err := s.edit(ctx, id, func(d *device) bool {
		same := sameApp(d.App, app)
		d.App = app
		return !same
	})
	return err
}

func (s *deviceStore) setCaps(ctx context.Context, id string, caps []string) error {
	_, err := s.edit(ctx, id, func(d *device) bool {
		same := slices.Equal(d.Caps, caps)
		d.Caps = caps
		return !same
	})
	return err
}

func (s *deviceStore) edit(ctx context.Context, id string, change func(*device) bool) (bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d device) bool { return d.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return false, errUnknownDevice
	}
	prev := s.devices[i]
	next := prev
	if !change(&next) {
		s.mu.Unlock()
		return false, nil
	}
	s.devices[i].Macs, s.devices[i].App, s.devices[i].Caps = next.Macs, next.App, next.Caps
	s.mu.Unlock()
	if err := s.persist(ctx, id); err != nil {
		s.mu.Lock()
		if i := slices.IndexFunc(s.devices, func(d device) bool { return d.ID == id }); i >= 0 {
			s.devices[i].Macs, s.devices[i].App, s.devices[i].Caps = prev.Macs, prev.App, prev.Caps
		}
		s.mu.Unlock()
		return false, err
	}
	return true, nil
}

func (p *phoneApp) has(feature string) bool {
	return p != nil && slices.Contains(p.Features, feature)
}

func (d device) opensPages() bool {
	return d.App.has(featureOpensPages) || slices.Contains(d.Caps, contract.CapNav)
}

func sameApp(a, b *phoneApp) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Version == b.Version && a.Build == b.Build && slices.Equal(a.Features, b.Features)
}

func (s *deviceStore) setPush(ctx context.Context, id, token, env string) error {
	return s.editPush(ctx, id, func(d device) (string, string) {
		switch {
		case d.ID == id:
			return token, env
		case token != "" && d.PushToken == token:
			return "", ""
		}
		return d.PushToken, d.PushEnvironment
	})
}

func (s *deviceStore) dropPush(ctx context.Context, token string) error {
	return s.editPush(ctx, "", func(d device) (string, string) {
		if d.PushToken == token {
			return "", ""
		}
		return d.PushToken, d.PushEnvironment
	})
}

func (s *deviceStore) pushTokens() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.devices))
	for _, d := range s.devices {
		if d.PushToken != "" {
			out = append(out, strings.ToLower(d.PushToken))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (s *deviceStore) usedColours() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, d := range s.devices {
		for _, m := range d.Macs {
			out = append(out, m.Colour)
		}
	}
	return out
}

func (s *deviceStore) list() []device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.devices)
	slices.SortStableFunc(out, func(a, b device) int { return b.PairedAt.Compare(a.PairedAt) })
	return out
}

func (s *deviceStore) undoAdd(added device, prev *device, prevSaved time.Time, hadSaved bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices = slices.DeleteFunc(s.devices, func(d device) bool { return d.TokenHash == added.TokenHash })
	if prev != nil {
		s.devices = append(s.devices, *prev)
	}
	if hadSaved {
		s.saved[added.ID] = prevSaved
	} else {
		delete(s.saved, added.ID)
	}
}

func (s *deviceStore) editPush(ctx context.Context, need string, edit func(device) (string, string)) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	if need != "" && !slices.ContainsFunc(s.devices, func(d device) bool { return d.ID == need }) {
		s.mu.Unlock()
		return errUnknownDevice
	}
	var prev []device
	for i, d := range s.devices {
		token, env := edit(d)
		if token == d.PushToken && env == d.PushEnvironment {
			continue
		}
		prev = append(prev, d)
		s.devices[i].PushToken, s.devices[i].PushEnvironment = token, env
	}
	s.mu.Unlock()
	for _, p := range prev {
		if err := s.persist(ctx, p.ID); err != nil {
			s.restorePush(prev)
			return err
		}
	}
	return nil
}

func (s *deviceStore) restorePush(prev []device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range prev {
		if i := slices.IndexFunc(s.devices, func(d device) bool { return d.ID == p.ID }); i >= 0 {
			s.devices[i].PushToken, s.devices[i].PushEnvironment = p.PushToken, p.PushEnvironment
		}
	}
}

func (s *deviceStore) migrate(ctx context.Context, list []device) ([]device, error) {
	var legacy []device
	if found, err := s.kv.StorageGet(ctx, legacyDevicesKey, &legacy); err != nil || !found {
		return list, err
	}
	for _, d := range legacy {
		if err := s.kv.StorageSet(ctx, deviceKey(d.ID), d); err != nil {
			return nil, err
		}
		list = slices.DeleteFunc(list, func(cur device) bool { return cur.ID == d.ID })
		list = append(list, d)
	}
	return list, s.kv.StorageDelete(ctx, legacyDevicesKey)
}

func (s *deviceStore) persist(ctx context.Context, id string) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d device) bool { return d.ID == id })
	var d device
	if i >= 0 {
		d = s.devices[i]
	}
	s.mu.Unlock()
	if i < 0 {
		return s.kv.StorageDelete(ctx, deviceKey(id))
	}
	return s.kv.StorageSet(ctx, deviceKey(id), d)
}

func deviceKey(id string) string {
	return devicePrefix + id
}

func newSecret(prefix string) string {
	raw := make([]byte, tokenBytes)
	_, _ = rand.Read(raw)
	return prefix + base64.RawURLEncoding.EncodeToString(raw)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
