package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const (
	viaVoice     = "voice"
	callerVoice  = "plugin:voice"
	voiceService = "Clubmate voice key"
	voiceOldItem = "elevenlabs"
	voiceDone    = "migrated/elevenlabs"
	migrateWait  = time.Minute
)

var errVoiceName = fmt.Errorf("the voice plugin reads only %s", secretsapi.VoiceKey)

type voiceKey struct {
	mu      sync.Mutex
	old     valueStore
	release bool
}

func newVoiceKey() voiceKey {
	test := os.Getenv(testModeEnv) == "1" || os.Getenv(testFileEnv) == "1"
	return voiceKey{old: keychainStore{bin: securityBin, service: voiceService}, release: pluginsdk.Flavor() == releaseFlavor && !test}
}

func (p *plugin) fetchCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if err := pluginOnly(cmd, viaVoice); err != nil {
		return nil, err
	}
	var in secretsapi.FetchArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	if in.Name != secretsapi.VoiceKey {
		return nil, errVoiceName
	}
	if err := p.migrateVoiceKey(ctx); err != nil {
		return nil, err
	}
	s, ok, err := p.secret(ctx, in.Name)
	if err != nil || !ok || s.Gen == 0 {
		return secretsapi.Fetched{}, err
	}
	value, err := p.loadValue(ctx, s)
	if err != nil {
		return nil, err
	}
	if _, err := p.audit(ctx, Record{Caller: callerVoice, Secret: s.Name, Mode: modeFetch, Decision: decisionAllowed}); err != nil {
		return nil, err
	}
	return secretsapi.Fetched{Value: string(value), Stored: true}, nil
}

func (p *plugin) migrateAtStart(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, migrateWait)
	defer cancel()
	logError("copy the ElevenLabs key", p.migrateVoiceKey(ctx))
}

func (p *plugin) migrateVoiceKey(ctx context.Context) error {
	if !p.voice.release {
		return nil
	}
	p.voice.mu.Lock()
	defer p.voice.mu.Unlock()
	var done bool
	if _, err := p.h.StorageGet(ctx, voiceDone, &done); err != nil || done {
		return err
	}
	if _, ok, err := p.secret(ctx, secretsapi.VoiceKey); err != nil || ok {
		return errors.Join(err, p.h.StorageSet(ctx, voiceDone, true))
	}
	value, err := p.voice.old.load(ctx, voiceOldItem)
	if errors.Is(err, errNoValue) || err == nil && len(value) == 0 {
		return nil
	}
	if err != nil {
		return valueError("the ElevenLabs key was not read", err)
	}
	if err := p.setVoiceKey(ctx, string(value)); err != nil {
		return err
	}
	return p.h.StorageSet(ctx, voiceDone, true)
}

func (p *plugin) setVoiceKey(ctx context.Context, value string) error {
	in := setInput{Name: secretsapi.VoiceKey, Value: &value}
	_, stored, err := p.secret(ctx, in.Name)
	if err != nil {
		return err
	}
	if !stored {
		note := "The ElevenLabs key of Settings › Voice."
		in.Kind, in.AllWorkspaces, in.Note, in.create = kindEnv, true, &note, true
	}
	_, err = p.set(ctx, in)
	return err
}

func (p *plugin) savesVoiceKey(cmd pluginsdk.CommandRun) (secretsapi.VoiceSave, bool) {
	var in secretsapi.VoiceSave
	ok := p.voice.release && pluginOnly(cmd, viaVoice) == nil && decode(cmd.Args, &in) == nil && in.Name == secretsapi.VoiceKey
	return in, ok
}

func (p *plugin) setByUserOrVoice(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	in, ok := p.savesVoiceKey(cmd)
	if !ok {
		return userOnly(p.setCmd)(ctx, cmd)
	}
	p.voice.mu.Lock()
	defer p.voice.mu.Unlock()
	if err := p.setVoiceKey(ctx, in.Value); err != nil {
		return nil, err
	}
	return nil, p.h.StorageSet(ctx, voiceDone, true)
}

func (p *plugin) deleteByUserOrVoice(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	in, ok := p.savesVoiceKey(cmd)
	if !ok {
		return userOnly(p.deleteCmd)(ctx, cmd)
	}
	p.voice.mu.Lock()
	defer p.voice.mu.Unlock()
	if _, stored, err := p.secret(ctx, in.Name); err != nil || !stored {
		return nil, err
	}
	return p.remove(ctx, in.Name)
}
