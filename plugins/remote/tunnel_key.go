package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
	"clubmate/plugins/internal/keychain"
)

const (
	keychainService = "Clubmate tunnel key"
	keychainLabel   = "Clubmate relay key"
	keyFileName     = "tunnel-key"
	oldSuffix       = ".old"
	keyUnreadable   = "relay key not readable from the Keychain"
)

var errNoKey = errors.New("no relay key")

type keyStore interface {
	load(ctx context.Context) ([]byte, error)
	save(ctx context.Context, key []byte) error
	remove(ctx context.Context) error
	old() keyStore
}

type keychainStore struct {
	bin      string
	account  string
	keychain string
}

type fileStore struct {
	path string
}

func newKeyStore(account string) keyStore {
	if os.Getenv(testModeEnv) == "1" {
		return fileStore{path: filepath.Join(pluginsdk.StateDir(), keyFileName)}
	}
	return keychainStore{bin: keychain.SecurityBin, account: account}
}

func loadOrCreateKey(ctx context.Context, ks keyStore) (*tunnel.Static, error) {
	b, err := ks.load(ctx)
	if errors.Is(err, errNoKey) {
		s, err := tunnel.NewStatic()
		if err != nil {
			return nil, err
		}
		if err := ks.save(ctx, s.Bytes()); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return tunnel.LoadStatic(b)
}

func (k keychainStore) load(ctx context.Context) ([]byte, error) {
	return loadKey(ctx, k.item())
}

func (k keychainStore) save(ctx context.Context, key []byte) error {
	return k.item().Save(ctx, encodeKey(key))
}

func (k keychainStore) remove(ctx context.Context) error {
	return k.item().Remove(ctx)
}

func (k keychainStore) old() keyStore {
	k.account += oldSuffix
	return k
}

func (k keychainStore) item() keychain.Item {
	return keychain.Item{Bin: k.bin, Service: keychainService, Account: k.account, Label: keychainLabel, Keychain: k.keychain, Missing: errNoKey, Unreadable: keyUnreadable}
}

func (f fileStore) load(ctx context.Context) ([]byte, error) {
	return loadKey(ctx, f.file())
}

func (f fileStore) save(ctx context.Context, key []byte) error {
	return f.file().Save(ctx, encodeKey(key))
}

func (f fileStore) remove(ctx context.Context) error {
	return f.file().Remove(ctx)
}

func (f fileStore) old() keyStore {
	return fileStore{path: f.path + oldSuffix}
}

func (f fileStore) file() keychain.File {
	return keychain.File{Path: f.path, Missing: errNoKey}
}

func loadKey(ctx context.Context, from keychain.Store) ([]byte, error) {
	stored, err := from.Load(ctx)
	if err != nil {
		return nil, err
	}
	return decodeStoredKey(stored)
}

func encodeKey(key []byte) string {
	return base64.StdEncoding.EncodeToString(key)
}

func decodeStoredKey(stored string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(stored)
	if err != nil || len(b) != tunnel.KeySize {
		return nil, fmt.Errorf("relay key: stored value is not a %d-byte key", tunnel.KeySize)
	}
	return b, nil
}
