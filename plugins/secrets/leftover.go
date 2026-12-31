package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"clubmate/internal/fifoenv"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	leftoverPrefix = "leftover/"
	dotenvPerm     = 0o600

	outsideTitle = "A program outside the run read a .env"
	outsideText  = "%s read the %s of %s while a run served it. If you do not know this program, replace the values of the profile."
	unknownName  = "An unknown program"
)

type leftover struct {
	Path    string    `json:"path"`
	Mode    string    `json:"mode"`
	Dir     string    `json:"dir"`
	At      time.Time `json:"at"`
	Caller  string    `json:"caller"`
	Session string    `json:"session,omitempty"`
	Kind    string    `json:"kind"`
	Space   string    `json:"workspace,omitempty"`
	Label   string    `json:"label"`
	Names   []string  `json:"names"`
	Dev     uint64    `json:"dev,omitempty,string"`
	Ino     uint64    `json:"ino,omitempty,string"`
}

func (p *plugin) addDotenv(ctx context.Context, run *contract.SecretRun, c caller, pf Profile, secrets []Secret, in contract.SecretRunBegin) error {
	pairs := make([]envPair, 0, len(secrets))
	names := make([]string, 0, len(secrets))
	for _, s := range secrets {
		pairs, names = append(pairs, envPair{Env: s.Env, Value: run.Env[s.Env]}), append(names, s.Name)
	}
	content, err := writeDotenv(pairs)
	if err != nil {
		return err
	}
	if run.Dir == "" {
		run.Dir = newRunDir()
	}
	path := filepath.Join(in.Cwd, pf.File)
	run.Dotenv = &contract.SecretDotenv{Path: path, Mode: in.Dotenv, Content: content}
	left := leftover{Path: path, Mode: in.Dotenv, Dir: run.Dir, At: p.now(), Caller: c.ID, Session: c.Session, Kind: c.Kind, Space: c.Workspace, Label: pf.label(), Names: names}
	if err := p.h.StorageSet(ctx, leftoverPrefix+run.Run, left); err != nil {
		return fmt.Errorf("record the .env of the run: %w", err)
	}
	return nil
}

func (p *plugin) freeDotenv(ctx context.Context, path string) error {
	p.sweepDotenvs(ctx)
	_, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s cannot be made", clipLine(path, maxLine))
	}
	return fmt.Errorf("%s exists already, and Clubmate never replaces it: another run serves it, or it is your file. Run without --dotenv, the program has the values in its environment", clipLine(path, maxLine))
}

func (p *plugin) runDotenvCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in contract.SecretRunDotenv
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	if cmd.Via != "" && cmd.Via != pluginsdk.ViaCore {
		return nil, errPluginOnly
	}
	c, err := p.callerOf(ctx, cmd, in.Token)
	if err != nil && !errors.Is(err, errCallerGone) {
		return nil, err
	}
	var left leftover
	found, err := p.h.StorageGet(ctx, leftoverPrefix+in.Run, &left)
	if err != nil {
		return nil, fmt.Errorf("read the .env of the run: %w", err)
	}
	if !found || left.Caller != c.ID {
		return nil, errNoRun
	}
	if in.Leak {
		return nil, p.readOutside(ctx, left, in.Reader)
	}
	if left.Ino != 0 || in.Ino == 0 {
		return nil, errBadArgs
	}
	left.Dev, left.Ino = in.Dev, in.Ino
	return nil, p.h.StorageSet(ctx, leftoverPrefix+in.Run, left)
}

func (p *plugin) readOutside(ctx context.Context, left leftover, reader string) error {
	reader, file := clipLine(reader, maxNameShown), filepath.Base(left.Path)
	if reader == "" {
		reader = unknownName
	}
	var errs []error
	for _, name := range left.Names {
		_, err := p.audit(ctx, Record{Session: left.Session, Workspace: left.Space, Caller: left.Kind, Secret: name, Mode: modeLeak, Target: "seen by " + reader + " in the " + file + " of a run"})
		errs = append(errs, err)
	}
	go func() {
		ctx, cancel := context.WithTimeout(p.bg, notifyWait)
		defer cancel()
		note := contract.Notification{WorkspaceID: left.Space, Session: left.Session, Title: outsideTitle, Message: fmt.Sprintf(outsideText, reader, file, left.Label), Kind: "info", Source: "secrets"}
		logError("notify about a read .env", p.h.Call(ctx, "notify.post", note, nil))
	}()
	return errors.Join(errs...)
}

func (p *plugin) sweepDotenvs(ctx context.Context) {
	logError("drop old .env files", loadEach(ctx, p.h, leftoverPrefix, func(key string, left leftover) {
		if _, err := os.Lstat(left.Dir); errors.Is(err, os.ErrNotExist) && left.Ino == 0 && p.now().Sub(left.At) < runDirGrace {
			return
		}
		if p.dropRunDir(left.Dir) {
			logError("drop an old .env file", p.dropDotenv(ctx, strings.TrimPrefix(key, leftoverPrefix)))
		}
	}))
}

func (p *plugin) dropDotenv(ctx context.Context, run string) error {
	var left leftover
	found, err := p.h.StorageGet(ctx, leftoverPrefix+run, &left)
	if err != nil || !found {
		return err
	}
	if id, ours := left.made(); ours {
		fifoenv.Remove(left.Path, id)
	}
	return p.h.StorageDelete(ctx, leftoverPrefix+run)
}

func (l leftover) made() (fifoenv.ID, bool) {
	var st syscall.Stat_t
	if syscall.Lstat(l.Path, &st) != nil {
		return fifoenv.ID{}, false
	}
	id, fifo := fifoenv.IDOf(st), st.Mode&syscall.S_IFMT == syscall.S_IFIFO
	if fifo != (l.Mode == contract.DotenvFIFO) || !fifo && st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return id, false
	}
	if l.Ino != 0 {
		return id, id == fifoenv.ID{Dev: l.Dev, Ino: l.Ino}
	}
	born, known := birthTime(st)
	if !known {
		return id, false
	}
	return id, !born.Before(l.At.Truncate(time.Second)) && st.Mode&0o777 == dotenvPerm && st.Size == 0 && int(st.Uid) == os.Getuid()
}
