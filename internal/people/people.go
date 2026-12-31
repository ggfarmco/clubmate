package people

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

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

// People keeps who may do what in memory. Mu holds one change at a time; a reader of facts takes no lock.
type People struct {
	store *kv.Store
	now   func() time.Time
	mu    sync.Mutex
	facts atomic.Pointer[facts]
}

// New reads the people once. When that fails, only the owner has access until a later read succeeds.
func New(store *kv.Store) *People {
	p := &People{store: store, now: time.Now}
	_ = p.reload(context.Background())
	return p
}

func (p *People) Owner() string {
	return contract.PersonOwner
}

// Device and SetDevice serve legacy readers only. They cannot grant access.
func (p *People) Device(ctx context.Context, id string) (Device, bool, error) {
	if !validID(id) {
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
	if !validID(d.ID) || d.Person == "" {
		return ErrInvalidDevice
	}
	return p.store.Update(ctx, func(tx *kv.Tx) error {
		var done bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kv WHERE plugin=? AND NOT "+stayRows+")", active).Scan(&done); err != nil {
			return err
		}
		if done {
			return ErrBinding
		}
		return tx.Put(namespace, devicePrefix+d.ID, d)
	})
}

// An id alone can never revoke a generation.
func (p *People) Remove(context.Context, string) error { return ErrBinding }
