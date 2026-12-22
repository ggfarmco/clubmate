package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/keychain"
	"clubmate/plugins/internal/secretsapi"
)

const (
	releaseFlavor  = "release"
	keyAheadKey    = "scribe-key-ahead"
	secretsWait    = 2 * time.Second
	secretsSave    = 8 * time.Second
	secretsRetryIn = 30 * time.Second
)

type sharedKeys struct {
	h   host
	old keychain.Store
	now func() time.Time

	mu     sync.Mutex
	key    string
	cached bool
	last   string
	retry  time.Time
}

func (v *voice) shareKeys() {
	if pluginsdk.Flavor() == releaseFlavor && os.Getenv(testModeEnv) != "1" {
		v.keys = &sharedKeys{h: v.h, old: v.keys, now: v.now}
	}
}

func (k *sharedKeys) Load(ctx context.Context) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.read(ctx)
}

func (k *sharedKeys) Save(ctx context.Context, key string) error {
	return k.write(ctx, key, func() error { return k.old.Save(ctx, key) })
}

func (k *sharedKeys) Remove(ctx context.Context) error {
	return k.write(ctx, "", func() error { return k.old.Remove(ctx) })
}

func (k *sharedKeys) refresh(ctx context.Context) (changed bool, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	before := k.last
	k.cached, k.retry = false, time.Time{}
	key, err := k.read(ctx)
	if errors.Is(err, errNoKey) {
		err = nil
	}
	return key != before, err
}

func (k *sharedKeys) read(ctx context.Context) (string, error) {
	if !k.cached {
		if err := k.fill(ctx); err != nil {
			return "", err
		}
	}
	k.last = k.key
	if k.key == "" {
		return "", errNoKey
	}
	return k.key, nil
}

func (k *sharedKeys) fill(ctx context.Context) error {
	var ahead bool
	if _, err := k.h.StorageGet(ctx, keyAheadKey, &ahead); err != nil {
		return err
	}
	waits := k.now().Before(k.retry)
	if !ahead && !waits {
		var got secretsapi.Fetched
		fctx, cancel := context.WithTimeout(ctx, secretsWait)
		defer cancel()
		err := k.h.RunCommand(fctx, cmdid.SecretsFetch, "", secretsapi.FetchArgs{Name: secretsapi.VoiceKey}, &got)
		if err == nil {
			k.key, k.cached = got.Value, true
			return nil
		}
		k.later("read the ElevenLabs key from the secrets plugin", err)
	}
	key, err := k.old.Load(ctx)
	if err != nil && !errors.Is(err, errNoKey) {
		return err
	}
	k.key = key
	if ahead && !waits {
		k.push(ctx, key)
	}
	return nil
}

func (k *sharedKeys) write(ctx context.Context, key string, write func() error) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	var ahead bool
	if _, err := k.h.StorageGet(ctx, keyAheadKey, &ahead); err != nil {
		return err
	}
	if err := k.h.StorageSet(ctx, keyAheadKey, true); err != nil {
		return err
	}
	k.cached = false
	if err := write(); err != nil {
		logError("keep the ElevenLabs key", k.h.StorageSet(ctx, keyAheadKey, ahead))
		return err
	}
	k.key, k.last = key, key
	k.push(ctx, key)
	return nil
}

func (k *sharedKeys) push(ctx context.Context, key string) {
	ctx, cancel := context.WithTimeout(ctx, secretsSave)
	defer cancel()
	id := cmdid.SecretsSet
	if key == "" {
		id = cmdid.SecretsDelete
	}
	err := k.h.RunCommand(ctx, id, "", secretsapi.VoiceSave{Name: secretsapi.VoiceKey, Value: key}, nil)
	if err == nil {
		err = k.h.StorageSet(ctx, keyAheadKey, false)
	}
	if err != nil {
		k.later("save the ElevenLabs key in the secrets plugin", err)
		return
	}
	k.cached = true
}

func (k *sharedKeys) later(what string, err error) {
	logError(what, err)
	k.retry = k.now().Add(secretsRetryIn)
}

func (v *voice) secretsChanged() {
	keys, ok := v.keys.(*sharedKeys)
	if !ok {
		return
	}
	v.settingsMu.Lock()
	defer v.settingsMu.Unlock()
	changed, err := keys.refresh(v.ctx)
	logError("read the ElevenLabs key", err)
	if err != nil || !changed {
		return
	}
	s, key, err := v.loadSettings(v.ctx)
	if err != nil {
		logError("load settings", err)
		return
	}
	v.use(v.ctx, s, key)
}
