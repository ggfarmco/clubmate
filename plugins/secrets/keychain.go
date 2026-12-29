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
	"syscall"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	testModeEnv     = "CLUBMATE_TEST_MODE"
	testFileEnv     = "CLUBMATE_TEST_SECRETS_FILE"
	releaseFlavor   = "release"
	securityBin     = "/usr/bin/security"
	keychainService = "Clubmate secrets"
	keychainLabel   = "Clubmate secret"
	securityTimeout = 10 * time.Second
	securityWait    = time.Second
	securityMissing = 44
)

var (
	errNoValue = errors.New("the store has no such value")
	errNoStore = errors.New("this build has no flavor, so it does not use the Keychain")
)

type valueStore interface {
	load(ctx context.Context, name string) ([]byte, error)
	save(ctx context.Context, name string, v []byte) error
	remove(ctx context.Context, name string) error
}

type storeError struct {
	text string
}

type keychainStore struct {
	bin     string
	service string
}

type fileStore struct {
	dir string
}

type noStore struct {
	err error
}

func newValueStore() valueStore {
	if store := platformStore(); store != nil {
		return store
	}
	if os.Getenv(testModeEnv) == "1" || os.Getenv(testFileEnv) == "1" {
		return fileStore{dir: filepath.Join(pluginsdk.StateDir(), "values")}
	}
	switch flavor := pluginsdk.Flavor(); flavor {
	case "":
		return noStore{err: errNoStore}
	case releaseFlavor:
		return keychainStore{bin: securityBin, service: keychainService}
	default:
		return keychainStore{bin: securityBin, service: keychainService + " (" + flavor + ")"}
	}
}

func (e storeError) Error() string { return e.text }

func valueError(what string, err error) error {
	var known storeError
	switch {
	case errors.As(err, &known), errors.Is(err, errNoValue), errors.Is(err, errNoStore), errors.Is(err, errUnsigned):
		return fmt.Errorf("%s: %w", what, err)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: the store did not answer in time", what)
	}
	return errors.New(what)
}

func (k keychainStore) load(ctx context.Context, name string) ([]byte, error) {
	out, err := k.run(ctx, "read", "find-generic-password", name, "-w")
	if err != nil {
		return nil, err
	}
	return bytes.TrimSpace(out), nil
}

func (k keychainStore) save(ctx context.Context, name string, v []byte) error {
	_, err := k.run(ctx, "save", "add-generic-password", name, "-U", "-l", strconv.Quote(keychainLabel), "-w", strconv.Quote(string(v)))
	return err
}

func (k keychainStore) remove(ctx context.Context, name string) error {
	_, err := k.run(ctx, "remove", "delete-generic-password", name)
	if errors.Is(err, errNoValue) {
		return nil
	}
	return err
}

func (k keychainStore) run(ctx context.Context, what, verb, name string, args ...string) ([]byte, error) {
	line := append([]string{verb, "-s", strconv.Quote(k.service), "-a", strconv.Quote(name)}, args...)
	ctx, cancel := context.WithTimeout(ctx, securityTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, k.bin, "-i")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = securityWait
	cmd.Stdin = strings.NewReader(strings.Join(line, " ") + "\n")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	exit, exited := errors.AsType[*exec.ExitError](err)
	switch {
	case err == nil:
		return stdout.Bytes(), nil
	case ctx.Err() != nil:
		return nil, storeError{fmt.Sprintf("the Keychain did not %s the value in time", what)}
	case exited && exit.ExitCode() == securityMissing:
		return nil, errNoValue
	case exited:
		return nil, storeError{fmt.Sprintf("the Keychain did not %s the value (exit %d)", what, exit.ExitCode())}
	}
	return nil, storeError{fmt.Sprintf("the Keychain did not %s the value: security did not start", what)}
}

func (f fileStore) load(_ context.Context, name string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(f.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNoValue
	}
	return raw, err
}

func (f fileStore) save(_ context.Context, name string, v []byte) error {
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.dir, name), v, 0o600)
}

func (f fileStore) remove(_ context.Context, name string) error {
	err := os.Remove(filepath.Join(f.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (n noStore) load(context.Context, string) ([]byte, error) { return nil, n.err }

func (n noStore) save(context.Context, string, []byte) error { return n.err }

func (n noStore) remove(context.Context, string) error { return n.err }
