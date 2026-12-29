package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
)

type sealedValues struct {
	fileStore
	box cipher.AEAD
}

func platformStore() valueStore {
	return linuxValues(os.Getenv("CREDENTIALS_DIRECTORY"), pluginsdk.StateDir())
}

func linuxValues(dir, state string) valueStore {
	missing := noStore{err: storeError{"Linux secrets require the clubmate-secrets systemd credential"}}
	if !filepath.IsAbs(dir) || !filepath.IsAbs(state) {
		return missing
	}
	key, err := os.ReadFile(filepath.Join(dir, "clubmate-secrets"))
	if err != nil || len(key) != 32 {
		return missing
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return missing
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return missing
	}
	return sealedValues{fileStore{filepath.Join(state, "sealed")}, box}
}

func secretFile(name string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(name))) }

func (s sealedValues) check(ctx context.Context, secret Secret) error {
	for i := range secret.Parts {
		part, err := s.load(ctx, itemName(secret.Name, secret.Gen, i+1))
		clear(part)
		if err != nil {
			return valueError("cannot verify the stored secret with the service key", err)
		}
	}
	return nil
}

func (s sealedValues) save(_ context.Context, name string, v []byte) error {
	return files.Save(filepath.Join(s.dir, secretFile(name)), s.box.Seal(nil, nil, v, []byte(name)))
}

func (s sealedValues) load(ctx context.Context, name string) ([]byte, error) {
	raw, err := s.fileStore.load(ctx, secretFile(name))
	if err != nil {
		return nil, err
	}
	return s.box.Open(nil, nil, raw, []byte(name))
}

func (s sealedValues) remove(ctx context.Context, name string) error {
	return s.fileStore.remove(ctx, secretFile(name))
}
