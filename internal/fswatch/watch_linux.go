package fswatch

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const pollInterval = 30 * time.Second
const watchMask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_MODIFY | unix.IN_ATTRIB | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_DONT_FOLLOW | unix.IN_ONLYDIR

type tree struct {
	fd   int
	dirs map[int]string
}

func openTree(roots []string) (*tree, error) {
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		return nil, err
	}
	t := &tree{fd: fd, dirs: make(map[int]string)}
	for _, root := range roots {
		err = filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				if name == root {
					return unix.ENOTDIR
				}
				return nil
			}
			wd, err := unix.InotifyAddWatch(fd, name, watchMask)
			if err != nil {
				return err
			}
			t.dirs[wd] = name
			return nil
		})
		if err != nil {
			unix.Close(fd)
			return nil, err
		}
	}
	return t, nil
}

// Rebuild on changes to the directory topology. A fresh descriptor discards
// events from moved-out trees. A full refresh covers the installation gap.
func (t *tree) read(buf []byte, p *pending) bool {
	n, err := unix.Read(t.fd, buf)
	if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
		return false
	}
	if err != nil || n == 0 {
		return true
	}
	return t.consume(buf[:n], p)
}

func (t *tree) consume(data []byte, p *pending) bool {
	for len(data) >= unix.SizeofInotifyEvent {
		wd := int(binary.NativeEndian.Uint32(data))
		mask := binary.NativeEndian.Uint32(data[4:])
		size := int(binary.NativeEndian.Uint32(data[12:]))
		data = data[unix.SizeofInotifyEvent:]
		dir, ok := t.dirs[wd]
		if !ok || size > len(data) || mask&(unix.IN_Q_OVERFLOW|unix.IN_IGNORED|unix.IN_UNMOUNT|unix.IN_MOVE_SELF|unix.IN_DELETE_SELF) != 0 {
			return true
		}
		if mask&unix.IN_ISDIR != 0 && mask&(unix.IN_CREATE|unix.IN_DELETE|unix.IN_MOVED_FROM|unix.IN_MOVED_TO) != 0 {
			return true
		}
		name := strings.TrimRight(string(data[:size]), "\x00")
		p.record(filepath.Join(dir, name))
		data = data[size:]
	}
	return len(data) != 0
}

func Watch(roots, gitRoots []string, limit int, fn func([]string, bool)) (func(), error) {
	if len(roots) == 0 {
		return nil, unix.EINVAL
	}
	return watch(roots, newPending(keeper(gitRoots), limit), fn, openTree, pollInterval), nil
}

func watch(roots []string, p *pending, fn func([]string, bool), open func([]string) (*tree, error), poll time.Duration) func() {
	quit, done := make(chan struct{}), make(chan struct{})
	t, err := open(roots)
	go func() {
		defer close(done)
		defer func() {
			if t != nil {
				unix.Close(t.fd)
			}
		}()
		buf := make([]byte, 64<<10)
		const latency = 200 * time.Millisecond
		tick := time.NewTicker(latency)
		defer tick.Stop()
		for {
			if err != nil {
				slog.Warn("inotify unavailable, polling workspace", "interval", poll, "err", err)
				tick.Reset(poll)
				p.setOverflow()
				p.emit(fn)
			}
			select {
			case <-quit:
				return
			case <-tick.C:
			}
			if t != nil {
				if !t.read(buf, p) {
					if !p.empty() {
						p.emit(fn)
					}
					continue
				}
				unix.Close(t.fd)
			}
			t, err = open(roots)
			if err == nil {
				tick.Reset(latency)
				p.setOverflow()
				p.emit(fn)
			}
		}
	}()
	return sync.OnceFunc(func() { close(quit); <-done })
}
