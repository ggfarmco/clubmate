package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"clubmate/pkg/contract"
)

const (
	runDirPrefix = "clubmate-run-"
	runDirGrace  = time.Minute
	maxFileName  = 200
)

var (
	errNotKey     = errors.New("this is not a private key")
	errPassphrase = errors.New("the key has a passphrase. Clubmate cannot use it yet")
	errNoHosts    = errors.New("name at least one host")
)

func checkSSHKey(value string) error {
	_, err := ssh.ParseRawPrivateKey([]byte(value))
	if _, locked := errors.AsType[*ssh.PassphraseMissingError](err); locked {
		return errPassphrase
	}
	if err != nil {
		return errNotKey
	}
	return nil
}

func homePath(path string) (string, error) {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, rest), nil
}

func readValueFile(path string) (string, error) {
	path, err := homePath(path)
	if err != nil {
		return "", err
	}
	missing := fmt.Errorf("no file at %s", clipLine(path, maxLine))
	info, err := os.Stat(path)
	if err != nil || !filepath.IsAbs(path) || !info.Mode().IsRegular() {
		return "", missing
	}
	if info.Size() > maxValue {
		return "", fmt.Errorf("the file has %d bytes, the limit is %d", info.Size(), maxValue)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("the file cannot be read")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxValue+1))
	if err != nil {
		return "", errors.New("the file cannot be read")
	}
	return string(raw), nil
}

func (s Secret) deliver(run *contract.SecretRun, value []byte) {
	switch s.Kind {
	case kindSSH:
		run.Keys = append(run.Keys, value)
	case kindFile:
		name := s.File
		if name == "" {
			name = strings.ToLower(s.Name)
		}
		run.Files = append(run.Files, contract.SecretFile{Env: s.Env, Name: name, Content: value})
	default:
		run.Env[s.Env] = string(value)
	}
}

func newRunDir() string {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	return filepath.Join(os.TempDir(), runDirPrefix+hex.EncodeToString(raw))
}

func (p *plugin) sweepRuns(ctx context.Context) {
	p.sweepDotenvs(ctx)
	logError("drop old runs", loadEach(ctx, p.h, runPrefix, func(key string, s runState) {
		if s.Dir != "" && !p.dropRunDir(s.Dir) {
			return
		}
		if p.now().Sub(s.At) > keepRuns {
			logError("drop "+key, p.h.StorageDelete(ctx, key))
		}
	}))
}

func (p *plugin) dropRunDir(dir string) (gone bool) {
	if !strings.HasPrefix(filepath.Base(dir), runDirPrefix) {
		return true
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return errors.Is(err, os.ErrNotExist)
	}
	lock, err := os.OpenFile(filepath.Join(dir, contract.SecretRunLock), os.O_RDWR|syscall.O_NOFOLLOW, 0)
	if err == nil {
		defer lock.Close()
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	}
	if err != nil && (!errors.Is(err, os.ErrNotExist) || time.Since(info.ModTime()) < runDirGrace) {
		return false
	}
	err = os.RemoveAll(dir)
	logError("remove the files of an ended run", err)
	return err == nil
}
