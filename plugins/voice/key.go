package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	testModeEnv     = "CLUBMATE_TEST_MODE"
	securityBin     = "/usr/bin/security"
	keychainService = "Clubmate voice key"
	keychainAccount = "elevenlabs"
	keychainLabel   = "Clubmate ElevenLabs key"
	keyFileName     = "scribe.key"
	securityTimeout = 30 * time.Second
	securityMissing = 44
)

var errNoKey = errors.New("no ElevenLabs key")

type keyStore interface {
	load(ctx context.Context) (string, error)
	save(ctx context.Context, key string) error
	remove(ctx context.Context) error
}

type keychainKeyStore struct {
	bin string
}

type fileKeyStore struct {
	path string
}

func newKeyStore() keyStore {
	if os.Getenv(testModeEnv) == "1" {
		return fileKeyStore{path: filepath.Join(pluginsdk.StateDir(), keyFileName)}
	}
	return keychainKeyStore{bin: securityBin}
}

func (k keychainKeyStore) load(ctx context.Context) (string, error) {
	out, err := k.run(ctx, "find-generic-password", "-w")
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(out))
	if key == "" {
		return "", errNoKey
	}
	return key, nil
}

func (k keychainKeyStore) save(ctx context.Context, key string) error {
	_, err := k.run(ctx, "add-generic-password", "-U", "-l", strconv.Quote(keychainLabel), "-w", strconv.Quote(key))
	return err
}

func (k keychainKeyStore) remove(ctx context.Context) error {
	_, err := k.run(ctx, "delete-generic-password")
	if errors.Is(err, errNoKey) {
		return nil
	}
	return err
}

func (k keychainKeyStore) run(ctx context.Context, verb string, args ...string) ([]byte, error) {
	line := append([]string{verb, "-s", strconv.Quote(keychainService), "-a", strconv.Quote(keychainAccount)}, args...)
	ctx, cancel := context.WithTimeout(ctx, securityTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, k.bin, "-i")
	cmd.Stdin = strings.NewReader(strings.Join(line, " ") + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == securityMissing {
		return nil, errNoKey
	}
	if err != nil {
		return nil, fmt.Errorf("the ElevenLabs key is not readable from the Keychain: %s", securityMessage(stderr.String(), err))
	}
	return stdout.Bytes(), nil
}

func securityMessage(stderr string, err error) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if msg := strings.TrimSpace(strings.TrimPrefix(lines[0], "security: ")); msg != "" {
		return msg
	}
	return err.Error()
}

func (f fileKeyStore) load(context.Context) (string, error) {
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return "", errNoKey
	}
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(raw))
	if key == "" {
		return "", errNoKey
	}
	return key, nil
}

func (f fileKeyStore) save(_ context.Context, key string) error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(f.path, []byte(key), 0o600)
}

func (f fileKeyStore) remove(context.Context) error {
	err := os.Remove(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
