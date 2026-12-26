package people

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

const (
	namespace    = "core"
	devicePrefix = "device."
	maxIDBytes   = 128
)

var (
	ErrInvalidDevice = errors.New("a device needs an id of 1 to 128 bytes and a person")
	ErrInvalidKey    = errors.New("the public key of a device is an Ed25519 key of 32 bytes")
)

type Device struct {
	ID        string `json:"id"`
	Person    string `json:"person"`
	PublicKey []byte `json:"publicKey,omitempty"`
}

type People struct {
	store *kv.Store
	pinMu sync.Mutex
}

func New(store *kv.Store) *People {
	return &People{store: store}
}

func (p *People) Owner() string {
	return contract.PersonOwner
}

func (p *People) Device(ctx context.Context, id string) (Device, bool, error) {
	if id == "" || len(id) > maxIDBytes {
		return Device{}, false, ErrInvalidDevice
	}
	raw, found, err := p.store.Get(ctx, namespace, devicePrefix+id)
	if err != nil || !found {
		return Device{}, false, err
	}
	var d Device
	if err := json.Unmarshal(raw, &d); err != nil {
		return Device{}, false, fmt.Errorf("read device %s: %w", id, err)
	}
	return d, true, nil
}

func (p *People) SetDevice(ctx context.Context, d Device) error {
	if d.ID == "" || len(d.ID) > maxIDBytes || d.Person == "" {
		return ErrInvalidDevice
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return p.store.Set(ctx, namespace, devicePrefix+d.ID, raw)
}

func (p *People) Pin(ctx context.Context, id string, key []byte) ([]byte, error) {
	if len(key) != ed25519.PublicKeySize {
		return nil, ErrInvalidKey
	}
	p.pinMu.Lock()
	defer p.pinMu.Unlock()
	d, _, err := p.Device(ctx, id)
	if err != nil || len(d.PublicKey) > 0 {
		return d.PublicKey, err
	}
	return key, p.SetDevice(ctx, Device{ID: id, Person: cmp.Or(d.Person, p.Owner()), PublicKey: key})
}

func (p *People) Remove(ctx context.Context, id string) error {
	if id == "" || len(id) > maxIDBytes {
		return ErrInvalidDevice
	}
	return p.store.Delete(ctx, namespace, devicePrefix+id)
}
