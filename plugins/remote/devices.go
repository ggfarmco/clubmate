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

	"clubmate/internal/notify"
	"clubmate/internal/tunnelrelay"
	"clubmate/pkg/contract"
)

const (
	// Main kept credentials in device/ and forget/. A row there makes the core refuse this computer.
	displayPrefix = "display/"
	tokenPrefix   = "cmt_"
	tokenBytes    = 32
	ticketPrefix  = "cmk_"
	seenPersistAt = time.Minute
)

var errUnknownDevice = errors.New("unknown device")

// device joins what the core says about a pairing with what this plugin shows about it.
// Only the fields with a name in JSON are stored here, and none of them gives access.
type device struct {
	// Person is whose device it is, as the core says. It is the owner's when the core names nobody.
	Person     string    `json:"-"`
	ID         string    `json:"id"`
	Generation string    `json:"generation"`
	Name       string    `json:"name"`
	Model      string    `json:"model"`
	PairedAt   time.Time `json:"pairedAt"`
	LastSeen   time.Time `json:"lastSeen"`
	Macs       []macInfo `json:"macs,omitempty"`

	PushToken       string `json:"pushToken,omitempty"`
	PushEnvironment string `json:"pushEnvironment,omitempty"`

	App *phoneApp `json:"app,omitempty"`
	// Caps is what the app said it can do when it signed in on its line.
	Caps []string `json:"caps,omitempty"`

	TokenHash  string                  `json:"-"`
	TicketHash string                  `json:"-"`
	PublicKey  []byte                  `json:"-"`
	Admission  *contract.LineAdmission `json:"-"`
}

type phoneApp struct {
	Version  string   `json:"version"`
	Build    string   `json:"build"`
	Features []string `json:"features,omitempty"`
}

type deviceStore struct {
	kv  kvStore
	now func() time.Time

	writeMu sync.Mutex
	saveMu  sync.Mutex
	mu      sync.Mutex
	devices []device
	saved   map[string]time.Time
}

func newDeviceStore(kv kvStore, now func() time.Time) *deviceStore {
	return &deviceStore{kv: kv, now: now, saved: map[string]time.Time{}}
}

// index takes the pairings that the core returned with a verified computer, also after a new machine key.
func (s *deviceStore) index(machine string, list []contract.DeviceBinding) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]device, 0, len(list))
	for _, b := range list {
		d := device{ID: b.Device, Generation: b.Generation}
		if i := slices.IndexFunc(s.devices, d.same); i >= 0 {
			d = s.devices[i]
		}
		next = append(next, d.bound(machine, b))
	}
	s.devices = next
}

func (d device) bound(machine string, b contract.DeviceBinding) device {
	d.Person = b.Person
	d.TokenHash, d.TicketHash, d.PublicKey = b.TokenHash, b.TicketHash, b.PublicKey
	d.Admission = &contract.LineAdmission{MachineGeneration: machine, DeviceGeneration: b.Generation, Operation: b.Operation}
	return d
}

// gets reports whether a notification for to goes to this device.
func (d device) gets(to string) bool { return notify.For(to, notify.Person(d.Person)) }

func (d device) guest() bool { return d.Person != "" && d.Person != contract.PersonOwner }

// same is true for the same pairing, not only for the same phone.
func (d device) same(other device) bool {
	return d.ID == other.ID && d.Generation == other.Generation
}

// load adds the names and settings of the devices that the core knows, and drops the rows of older pairings.
func (s *deviceStore) load(ctx context.Context) error {
	keys, err := s.kv.StorageList(ctx, displayPrefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		var d device
		if _, err := s.kv.StorageGet(ctx, key, &d); err != nil {
			logEvent("load device", "device", logID(strings.TrimPrefix(key, displayPrefix)), "err", err.Error())
			continue
		}
		if key == displayPrefix+d.ID && s.show(d) {
			continue
		}
		if err := s.kv.StorageDelete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

func (s *deviceStore) show(d device) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.devices, d.same)
	if i < 0 {
		return false
	}
	cur := s.devices[i]
	d.Person = cur.Person
	d.TokenHash, d.TicketHash, d.PublicKey, d.Admission = cur.TokenHash, cur.TicketHash, cur.PublicKey, cur.Admission
	s.devices[i], s.saved[d.ID] = d, d.LastSeen
	return true
}

func (s *deviceStore) byID(id string) (device, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.devices, func(d device) bool { return d.ID == id }); i >= 0 {
		return s.devices[i], true
	}
	return device{}, false
}

// accept shows a pairing that the core has made. The caller then calls persist, outside its locks.
func (s *deviceStore) accept(info deviceInfo, line contract.LineAdmission, b contract.DeviceBinding) device {
	now := s.now()
	b.Generation = line.DeviceGeneration
	d := device{ID: info.ID, Generation: b.Generation, Name: info.Name, Model: info.Model, PairedAt: now, LastSeen: now}.bound(line.MachineGeneration, b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices = slices.DeleteFunc(s.devices, func(old device) bool { return old.ID == d.ID })
	s.devices = append(s.devices, d)
	s.saved[d.ID] = now
	return d
}

// pinned keeps the key that the core has just accepted for an older pairing.
func (s *deviceStore) pinned(d device, key []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.devices, d.same); i >= 0 {
		s.devices[i].PublicKey = slices.Clone(key)
	}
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

// byToken finds the device of a token and changes nothing. A token alone gives no access.
func (s *deviceStore) byToken(token string) (device, bool) {
	sum := []byte(hashToken(token))
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.devices, func(d device) bool { return subtle.ConstantTimeCompare([]byte(d.TokenHash), sum) == 1 })
	if i < 0 {
		return device{}, false
	}
	return s.devices[i], true
}

// seen marks a device whose proof was accepted.
func (s *deviceStore) seen(ctx context.Context, d device) {
	now := s.now()
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, d.same)
	if i < 0 {
		s.mu.Unlock()
		return
	}
	s.devices[i].LastSeen = now
	persist := now.Sub(s.saved[d.ID]) >= seenPersistAt
	if persist {
		s.saved[d.ID] = now
	}
	s.mu.Unlock()
	if persist {
		s.keep(ctx, d.ID)
	}
}

// keep stores what is shown about a device. Its access does not depend on it, so a failure is only logged.
func (s *deviceStore) keep(ctx context.Context, id string) {
	if err := s.persist(ctx, id); err != nil {
		logEvent("save device", "device", logID(id), "err", err.Error())
	}
}

func (s *deviceStore) valid(d device) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return d.Admission != nil && slices.ContainsFunc(s.devices, func(cur device) bool {
		return cur.same(d) && cur.Admission != nil && *cur.Admission == *d.Admission
	})
}

// drop forgets one pairing. A later pairing of the same phone stays.
func (s *deviceStore) drop(d device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.devices)
	if s.devices = slices.DeleteFunc(s.devices, d.same); len(s.devices) < n {
		delete(s.saved, d.ID)
	}
}

func (s *deviceStore) setMacs(ctx context.Context, d device, macs []macInfo) (bool, error) {
	return s.edit(ctx, d, func(d *device) bool {
		same := slices.Equal(d.Macs, macs)
		d.Macs = slices.Clone(macs)
		return !same
	})
}

func (s *deviceStore) setApp(ctx context.Context, d device, app *phoneApp) error {
	_, err := s.edit(ctx, d, func(d *device) bool {
		same := sameApp(d.App, app)
		d.App = app
		return !same
	})
	return err
}

func (s *deviceStore) setCaps(ctx context.Context, d device, caps []string) error {
	_, err := s.edit(ctx, d, func(d *device) bool {
		same := slices.Equal(d.Caps, caps)
		d.Caps = caps
		return !same
	})
	return err
}

func (s *deviceStore) edit(ctx context.Context, of device, change func(*device) bool) (bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, of.same)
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
	if err := s.persist(ctx, of.ID); err != nil {
		s.mu.Lock()
		if i := slices.IndexFunc(s.devices, of.same); i >= 0 {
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

func (s *deviceStore) setPush(ctx context.Context, of device, token, env string) error {
	return s.editPush(ctx, &of, func(d device) (string, string) {
		switch {
		case d.same(of):
			return token, env
		case token != "" && d.PushToken == token:
			return "", ""
		}
		return d.PushToken, d.PushEnvironment
	})
}

func (s *deviceStore) dropPush(ctx context.Context, token string) error {
	return s.editPush(ctx, nil, func(d device) (string, string) {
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

// owners are the devices of the owner. What the owner sees of their own phones and Macs does not count a guest.
func (s *deviceStore) owners() []device {
	return slices.DeleteFunc(s.list(), device.guest)
}

func (s *deviceStore) editPush(ctx context.Context, need *device, edit func(device) (string, string)) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	if need != nil && !slices.ContainsFunc(s.devices, need.same) {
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
		if i := slices.IndexFunc(s.devices, p.same); i >= 0 {
			s.devices[i].PushToken, s.devices[i].PushEnvironment = p.PushToken, p.PushEnvironment
		}
	}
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
		return s.kv.StorageDelete(ctx, displayPrefix+id)
	}
	return s.kv.StorageSet(ctx, displayPrefix+id, d)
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
