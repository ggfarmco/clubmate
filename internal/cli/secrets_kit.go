package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/contract"
)

const (
	sshAgentBin  = "/usr/bin/ssh-agent"
	sshAddBin    = "/usr/bin/ssh-add"
	sshAgentSock = "SSH_AUTH_SOCK"
	sshHolder    = `echo "$SSH_AGENT_PID"; exec cat`
	sshWait      = 10 * time.Second
	freshEvery   = 6 * time.Hour
)

var errSSHAgent = errors.New("ssh-agent did not start, so the key was not used")

type runKit struct {
	dir    string
	env    map[string]string
	drop   []string
	lock   *os.File
	hold   io.Closer
	agent  *exec.Cmd
	pid    int
	dotenv *dotenvFile
	stale  chan struct{}
}

func openKit(ctx context.Context, run contract.SecretRun) (*runKit, error) {
	k := &runKit{env: maps.Clone(run.Env)}
	if run.Dir == "" {
		return k, nil
	}
	if k.env == nil {
		k.env = map[string]string{}
	}
	if err := k.fill(ctx, run); err != nil {
		k.close()
		return nil, err
	}
	return k, nil
}

func (k *runKit) fill(ctx context.Context, run contract.SecretRun) error {
	if err := os.Mkdir(run.Dir, 0o700); err != nil {
		return fmt.Errorf("the private folder of the run was not made: %w", err)
	}
	k.dir = run.Dir
	lock, err := os.OpenFile(filepath.Join(k.dir, contract.SecretRunLock), os.O_CREATE|os.O_EXCL|os.O_RDWR|syscall.O_EXLOCK|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return fmt.Errorf("the private folder of the run was not locked: %w", err)
	}
	k.lock = lock
	k.keepFresh()
	for i, f := range run.Files {
		path := filepath.Join(k.dir, strconv.Itoa(i), filepath.Base(f.Name))
		if err := writePrivate(path, f.Content); err != nil {
			return fmt.Errorf("the file for %s was not written: %w", f.Env, err)
		}
		k.env[f.Env] = path
	}
	if len(run.Keys) == 0 {
		return nil
	}
	k.drop = []string{"GIT_", "RSYNC_"}
	return k.startAgent(ctx, run.Keys)
}

func writePrivate(path string, content []byte) error {
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	return errors.Join(err, f.Close())
}

func (k *runKit) startAgent(ctx context.Context, keys [][]byte) error {
	sock := filepath.Join(k.dir, "agent")
	agent := exec.Command(sshAgentBin, "-a", sock, "/bin/sh", "-c", sshHolder)
	agent.Dir = "/"
	agent.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, err := agent.StdinPipe()
	if err != nil {
		return errSSHAgent
	}
	out, err := agent.StdoutPipe()
	if err != nil {
		return errSSHAgent
	}
	if err := agent.Start(); err != nil {
		return errSSHAgent
	}
	k.agent, k.hold = agent, in
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		return errSSHAgent
	}
	if k.pid, err = strconv.Atoi(strings.TrimSpace(line)); err != nil {
		return errSSHAgent
	}
	for _, key := range keys {
		if err := addKey(ctx, sock, key); err != nil {
			return err
		}
	}
	k.env[sshAgentSock] = sock
	return nil
}

func addKey(ctx context.Context, sock string, key []byte) error {
	ctx, cancel := context.WithTimeout(ctx, sshWait)
	defer cancel()
	add := exec.CommandContext(ctx, sshAddBin, "-q", "-")
	add.Env = []string{sshAgentSock + "=" + sock, "HOME=/var/empty"}
	add.Stdin = bytes.NewReader(append(bytes.TrimRight(key, "\r\n"), '\n'))
	add.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	add.WaitDelay = time.Second
	if add.Run() != nil {
		return errors.New("ssh-agent did not take the key: it needs a private key without a passphrase")
	}
	return nil
}

func (k *runKit) environ() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return slices.ContainsFunc(k.drop, func(prefix string) bool { return strings.HasPrefix(kv, prefix) })
	})
	for name, value := range k.env {
		env = append(env, name+"="+value)
	}
	return env
}

func (k *runKit) keepFresh() {
	tick, stop, dir := time.NewTicker(freshEvery), make(chan struct{}), k.dir
	k.stale = stop
	go func() {
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-tick.C:
				_ = filepath.WalkDir(dir, func(path string, _ fs.DirEntry, _ error) error { return os.Chtimes(path, now, now) })
			}
		}
	}()
}

func (k *runKit) close() {
	if k.stale != nil {
		close(k.stale)
	}
	if k.dotenv != nil {
		k.dotenv.close()
	}
	if k.pid > 1 {
		_ = syscall.Kill(k.pid, syscall.SIGTERM)
	}
	if k.agent != nil {
		_ = k.hold.Close()
		_ = syscall.Kill(-k.agent.Process.Pid, syscall.SIGTERM)
		_ = k.agent.Wait()
	}
	if k.dir != "" {
		_ = os.RemoveAll(k.dir)
	}
	if k.lock != nil {
		_ = k.lock.Close()
	}
}
