package fifoenv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"syscall"
	"time"
)

const (
	filePerm = 0o600

	lookTries = 40
	lookPause = 5 * time.Millisecond
	writeWait = 5 * time.Second
	leaveWait = 2 * time.Second
	leaveMax  = 200 * time.Millisecond
	pokeEvery = 50 * time.Millisecond
	pokeTries = 20
)

var errReplaced = errors.New("the file was replaced by another one")

type ID struct {
	Dev uint64
	Ino uint64
}

type server struct {
	path    string
	root    int
	content []byte
	leak    func(pid int)
	blind   func()
	look    func(dev, ino uint64) ([]proc, error)
}

type opened struct {
	fd  int
	err error
}

type proc struct {
	pid     int
	name    string
	parents []int
}

func Serve(ctx context.Context, path string, root int, content []byte, leak func(pid int), blind func()) error {
	return server{path: path, root: root, content: content, leak: leak, blind: blind, look: readers}.serve(ctx)
}

func Make(path string) (ID, error) {
	if err := syscall.Mkfifo(path, filePerm); err != nil {
		return ID{}, &os.PathError{Op: "mkfifo", Path: path, Err: err}
	}
	return Identify(path)
}

func Identify(path string) (ID, error) {
	var st syscall.Stat_t
	if err := syscall.Lstat(path, &st); err != nil {
		return ID{}, &os.PathError{Op: "lstat", Path: path, Err: err}
	}
	return IDOf(st), nil
}

func Remove(path string, id ID) {
	if now, err := Identify(path); err != nil || now != id {
		return
	}
	fd, err := openPath(path, syscall.O_WRONLY|syscall.O_NONBLOCK)
	_ = syscall.Unlink(path)
	if err == nil {
		_ = syscall.Close(fd)
	}
}

func Name(pid int) string {
	_, name, err := parentOf(pid)
	if err != nil {
		return ""
	}
	return name
}

func (s server) serve(ctx context.Context) error {
	id, err := Identify(s.path)
	if err != nil {
		return err
	}
	s.blind = sync.OnceFunc(s.blind)
	unread := false
	for {
		fd, err := s.open(ctx)
		if ctx.Err() != nil {
			if err == nil {
				_ = syscall.Close(fd)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("serve %s: %w", s.path, err)
		}
		wrote, err := s.answer(fd, id, unread)
		if err != nil {
			return err
		}
		unread = !s.empty(ctx, id) && (wrote || unread)
	}
}

func (s server) open(ctx context.Context) (int, error) {
	got := make(chan opened, 1)
	go func() {
		fd, err := openPath(s.path, syscall.O_WRONLY)
		got <- opened{fd: fd, err: err}
	}()
	select {
	case o := <-got:
		return o.fd, o.err
	case <-ctx.Done():
	}
	for range pokeTries {
		fd, err := openPath(s.path, syscall.O_RDONLY|syscall.O_NONBLOCK)
		select {
		case o := <-got:
			if err == nil {
				_ = syscall.Close(fd)
			}
			return o.fd, o.err
		case <-time.After(pokeEvery):
		}
		if err == nil {
			_ = syscall.Close(fd)
		}
	}
	return 0, ctx.Err()
}

func (s server) answer(fd int, id ID, unread bool) (wrote bool, err error) {
	if err := syscall.SetNonblock(fd, true); err != nil {
		_ = syscall.Close(fd)
		return false, fmt.Errorf("serve %s: %w", s.path, err)
	}
	f := os.NewFile(uintptr(fd), s.path)
	defer f.Close()
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || IDOf(st) != id {
		return false, errReplaced
	}
	who, err := s.find(id)
	if err != nil {
		s.blind()
		return false, nil
	}
	if len(who) == 0 {
		return false, nil
	}
	if out := s.outsiders(who); len(out) > 0 {
		if unread {
			s.report(out)
		}
		return false, nil
	}
	_ = f.SetWriteDeadline(time.Now().Add(writeWait))
	_, _ = f.Write(s.content)
	after, err := s.look(id.Dev, id.Ino)
	if err != nil {
		after, err = s.find(id)
	}
	if err != nil {
		after = []proc{{}}
	}
	s.report(s.outsiders(after))
	return true, nil
}

func (s server) find(id ID) (who []proc, err error) {
	for range lookTries {
		if who, err = s.look(id.Dev, id.Ino); err == nil && len(who) > 0 {
			return who, nil
		}
		time.Sleep(lookPause)
	}
	return who, err
}

func (s server) outsiders(who []proc) []proc {
	return slices.DeleteFunc(slices.Clone(who), func(p proc) bool {
		return p.pid == s.root || slices.Contains(p.parents, s.root)
	})
}

func (s server) report(who []proc) {
	for _, p := range who {
		s.leak(p.pid)
	}
}

func (s server) empty(ctx context.Context, id ID) bool {
	pause := lookPause
	for end := time.Now().Add(leaveWait); time.Now().Before(end); {
		if who, err := s.look(id.Dev, id.Ino); err == nil && len(who) == 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pause):
		}
		pause = min(pause*2, leaveMax)
	}
	return false
}

func openPath(path string, flags int) (int, error) {
	for {
		fd, err := syscall.Open(path, flags|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if !errors.Is(err, syscall.EINTR) {
			return fd, err
		}
	}
}

func IDOf(st syscall.Stat_t) ID { return ID{Dev: uint64(uint32(st.Dev)), Ino: st.Ino} }
