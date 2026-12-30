package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"clubmate/pkg/files"
)

const (
	testAppGlob  = "clubmate-test-*"
	testAppOwner = "owner"
	testAppEnded = "owner-closed"
	ownerLimit   = 256
)

// TestApps is the folder that holds the instances of scripts/test-app.sh. An
// instance names the session that started it in its owner file; the script's
// watcher stops the instance once the ended mark is there.
type TestApps string

// Ended marks each instance of a session that closed.
func (t TestApps) Ended(session string) error {
	return t.each(session, func(dir, _ string) error {
		return files.Save(filepath.Join(dir, testAppEnded), nil)
	})
}

// Moved gives the instances of a session to the one that continues it.
func (t TestApps) Moved(from, to string) error {
	return t.each(from, func(dir, token string) error {
		return files.Save(filepath.Join(dir, testAppOwner), []byte(to+" "+token+"\n"))
	})
}

func (t TestApps) each(session string, do func(dir, token string) error) error {
	dirs, err := filepath.Glob(filepath.Join(string(t), testAppGlob))
	if err != nil {
		return err
	}
	var errs []error
	for _, dir := range dirs {
		if !ownPrivateDir(dir) {
			continue
		}
		raw, err := files.ReadAtMost(filepath.Join(dir, testAppOwner), ownerLimit)
		if err != nil {
			continue
		}
		if owner, token, ok := strings.Cut(strings.TrimSpace(string(raw)), " "); ok && owner == session {
			errs = append(errs, do(dir, token))
		}
	}
	return errors.Join(errs...)
}

func ownPrivateDir(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
