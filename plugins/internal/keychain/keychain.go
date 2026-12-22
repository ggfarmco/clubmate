package keychain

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
)

const (
	SecurityBin = "/usr/bin/security"

	commandTimeout = 30 * time.Second
	exitMissing    = 44
)

type Store interface {
	Load(ctx context.Context) (string, error)
	Save(ctx context.Context, value string) error
	Remove(ctx context.Context) error
}

type Item struct {
	Bin        string
	Service    string
	Account    string
	Label      string
	Keychain   string
	Missing    error
	Unreadable string
}

type File struct {
	Path    string
	Missing error
}

func (k Item) Load(ctx context.Context) (string, error) {
	out, err := k.run(ctx, "find-generic-password", "-w")
	if err != nil {
		return "", err
	}
	return present(out, k.Missing)
}

func (k Item) Save(ctx context.Context, value string) error {
	_, err := k.run(ctx, "add-generic-password", "-U", "-l", strconv.Quote(k.Label), "-w", strconv.Quote(value))
	return err
}

func (k Item) Remove(ctx context.Context) error {
	_, err := k.run(ctx, "delete-generic-password")
	if errors.Is(err, k.Missing) {
		return nil
	}
	return err
}

func (f File) Load(context.Context) (string, error) {
	raw, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return "", f.Missing
	}
	if err != nil {
		return "", err
	}
	return present(raw, f.Missing)
}

func (f File) Save(_ context.Context, value string) error {
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	tmp := f.Path + ".tmp"
	if err := os.WriteFile(tmp, []byte(value), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.Path)
}

func (f File) Remove(context.Context) error {
	err := os.Remove(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (k Item) run(ctx context.Context, verb string, args ...string) ([]byte, error) {
	line := append([]string{verb, "-s", strconv.Quote(k.Service), "-a", strconv.Quote(k.Account)}, args...)
	if k.Keychain != "" {
		line = append(line, strconv.Quote(k.Keychain))
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, k.Bin, "-i")
	cmd.Stdin = strings.NewReader(strings.Join(line, " ") + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == exitMissing {
		return nil, k.Missing
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %s", k.Unreadable, reason(stderr.String(), err))
	}
	return stdout.Bytes(), nil
}

func present(raw []byte, missing error) (string, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return "", missing
	}
	return value, nil
}

func reason(stderr string, err error) string {
	first, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n")
	if msg := strings.TrimSpace(strings.TrimPrefix(first, "security: ")); msg != "" {
		return msg
	}
	return err.Error()
}
