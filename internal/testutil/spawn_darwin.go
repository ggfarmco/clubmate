package testutil

/*
#include <fcntl.h>
#include <signal.h>
#include <spawn.h>
#include <stdlib.h>

static int cm_spawn(pid_t *pid, const char *path, int out, char *const argv[], char *const envp[]) {
	posix_spawn_file_actions_t actions;
	posix_spawnattr_t attr;
	sigset_t none, all;
	int rc = posix_spawn_file_actions_init(&actions);
	if (rc != 0) {
		return rc;
	}
	rc = posix_spawnattr_init(&attr);
	if (rc != 0) {
		posix_spawn_file_actions_destroy(&actions);
		return rc;
	}
	sigemptyset(&none);
	sigfillset(&all);
	posix_spawnattr_setsigmask(&attr, &none);
	posix_spawnattr_setsigdefault(&attr, &all);
	posix_spawnattr_setflags(&attr, POSIX_SPAWN_CLOEXEC_DEFAULT | POSIX_SPAWN_SETSIGMASK | POSIX_SPAWN_SETSIGDEF);
	posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", O_RDONLY, 0);
	posix_spawn_file_actions_adddup2(&actions, out, 1);
	posix_spawn_file_actions_adddup2(&actions, out, 2);
	rc = posix_spawn(pid, path, &actions, &attr, argv, envp);
	posix_spawnattr_destroy(&attr);
	posix_spawn_file_actions_destroy(&actions);
	return rc;
}
*/
import "C"

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

type SpawnError struct {
	Name   string
	Status syscall.WaitStatus
}

func (e *SpawnError) Error() string {
	if e.Status.Signaled() {
		return fmt.Sprintf("%s: signal: %v", e.Name, e.Status.Signal())
	}
	return fmt.Sprintf("%s: exit status %d", e.Name, e.Status.ExitStatus())
}

func Spawn(name string, args ...string) ([]byte, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	argv := cStrings(append([]string{name}, args...))
	defer freeStrings(argv)
	envp := cStrings(os.Environ())
	defer freeStrings(envp)
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var pid C.pid_t
	rc := C.cm_spawn(&pid, cpath, C.int(w.Fd()), &argv[0], &envp[0])
	w.Close()
	if rc != 0 {
		return nil, fmt.Errorf("spawn %s: %w", name, syscall.Errno(rc))
	}
	var out bytes.Buffer
	_, readErr := io.Copy(&out, r)
	var status syscall.WaitStatus
	for {
		_, err = syscall.Wait4(int(pid), &status, 0, nil)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		return out.Bytes(), fmt.Errorf("wait %s: %w", name, err)
	}
	if readErr != nil {
		return out.Bytes(), readErr
	}
	if !status.Exited() || status.ExitStatus() != 0 {
		return out.Bytes(), &SpawnError{Name: name, Status: status}
	}
	return out.Bytes(), nil
}

func cStrings(list []string) []*C.char {
	out := make([]*C.char, len(list)+1)
	for i, s := range list {
		out[i] = C.CString(s)
	}
	return out
}

func freeStrings(list []*C.char) {
	for _, p := range list {
		if p != nil {
			C.free(unsafe.Pointer(p))
		}
	}
}
