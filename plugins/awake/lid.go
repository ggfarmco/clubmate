package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

const (
	guardArg = "lid-guard"
	lockName = "clubmate-awake-lid.lock"

	guardLockWait = 2 * time.Second
	guardGrace    = 60 * time.Second
	lockRetry     = 20 * time.Millisecond
	handOverPoll  = 200 * time.Millisecond
)

var errLidBusy = errors.New("another keep awake holds the lid")

type lidControl interface {
	Hold() error
	Free() error
}

type clamshell struct {
	mu       sync.Mutex
	write    func(disable bool) error
	lockPath string
	oldLock  string
	lock     *lockSet
	guardIn  io.WriteCloser
	grace    time.Duration
}

func newClamshell() *clamshell {
	return &clamshell{
		write:    setClamshellIOKit,
		lockPath: lockPath(),
		oldLock:  filepath.Join(os.TempDir(), lockName),
		grace:    guardGrace,
	}
}

func lockPath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		u, uerr := user.Current()
		if uerr != nil || u.HomeDir == "" {
			return filepath.Join(os.TempDir(), lockName)
		}
		dir = filepath.Join(u.HomeDir, "Library", "Caches")
	}
	dir = filepath.Join(dir, "clubmate")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return filepath.Join(os.TempDir(), lockName)
	}
	return filepath.Join(dir, lockName)
}

type lockSet struct{ files []*os.File }

func (l *lockSet) Close() error {
	var err error
	for _, f := range l.files {
		err = errors.Join(err, f.Close())
	}
	return err
}

func (c *clamshell) paths() []string {
	if c.oldLock == "" || c.oldLock == c.lockPath {
		return []string{c.lockPath}
	}
	return []string{c.lockPath, c.oldLock}
}

func (c *clamshell) tryLockAll() (*lockSet, error) {
	set := &lockSet{}
	for _, p := range c.paths() {
		f, err := tryLock(p)
		if err != nil {
			set.Close()
			return nil, err
		}
		set.files = append(set.files, f)
	}
	return set, nil
}

func (c *clamshell) lockAllWithin(wait time.Duration) (*lockSet, error) {
	deadline := time.Now().Add(wait)
	for {
		set, err := c.tryLockAll()
		if !errors.Is(err, errLidBusy) || !time.Now().Before(deadline) {
			return set, err
		}
		time.Sleep(lockRetry)
	}
}

func (c *clamshell) Hold() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.startGuard(); err != nil {
		return fmt.Errorf("start lid guard: %w", err)
	}
	if c.lock == nil {
		set, err := c.tryLockAll()
		if err != nil {
			return err
		}
		c.lock = set
	}
	return c.write(true)
}

func (c *clamshell) Free() error {
	return c.free(0)
}

func (c *clamshell) free(wait time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lock == nil {
		set, err := c.lockAllWithin(wait)
		if errors.Is(err, errLidBusy) {
			return nil
		}
		if err != nil {
			return err
		}
		c.lock = set
	}
	err := c.write(false)
	c.lock.Close()
	c.lock = nil
	return err
}

func (c *clamshell) startGuard() error {
	if c.guardIn != nil {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, guardArg, strconv.Itoa(os.Getpid()))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	c.guardIn = in
	go func() {
		_ = cmd.Wait()
		c.mu.Lock()
		if c.guardIn == in {
			c.guardIn = nil
		}
		c.mu.Unlock()
	}()
	return nil
}

func tryLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errLidBusy
		}
		return nil, err
	}
	return f, nil
}

func (c *clamshell) handOver() error {
	for end := time.Now().Add(c.grace); time.Now().Before(end); time.Sleep(handOverPoll) {
		set, err := c.tryLockAll()
		if errors.Is(err, errLidBusy) {
			return nil
		}
		if err != nil {
			return err
		}
		set.Close()
	}
	return c.free(guardLockWait)
}

func waitGone(parent int, wait time.Duration) {
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(lockRetry) {
		if os.Getppid() != parent {
			return
		}
	}
}

func runGuard(c *clamshell, args []string) {
	parent := os.Getppid()
	if len(args) > 0 {
		if pid, err := strconv.Atoi(args[0]); err == nil {
			parent = pid
		}
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
	waitGone(parent, guardLockWait)
	logError("lid guard", c.handOver())
}
