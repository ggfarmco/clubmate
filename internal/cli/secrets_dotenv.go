package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"clubmate/internal/fifoenv"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

type dotenvFile struct {
	path string
	id   fifoenv.ID
	stop context.CancelFunc
	done chan struct{}
}

func (r secretsRun) makeDotenv(ctx context.Context, k *runKit, run contract.SecretRun) error {
	d := run.Dotenv
	if d == nil {
		return nil
	}
	var file *os.File
	var id fifoenv.ID
	var err error
	if d.Mode == contract.DotenvFile {
		if file, err = os.OpenFile(d.Path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
			defer file.Close()
			id, err = fifoenv.Identify(d.Path)
		}
	} else {
		id, err = fifoenv.Make(d.Path)
	}
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists already", d.Path)
	}
	if err != nil {
		return fmt.Errorf("%s was not made: %w", d.Path, err)
	}
	k.dotenv = &dotenvFile{path: d.Path, id: id}
	nctx, cancel := context.WithTimeout(ctx, secretsEndWait)
	defer cancel()
	if err := r.call(nctx, cmdid.SecretsRunDotenv, contract.SecretRunDotenv{Token: r.token, Run: run.Run, Dev: id.Dev, Ino: id.Ino}, nil); err != nil {
		return err
	}
	if file == nil {
		return nil
	}
	if _, err := file.Write(d.Content); err != nil {
		return fmt.Errorf("%s was not written: %w", d.Path, err)
	}
	return nil
}

func (r secretsRun) serveDotenv(ctx context.Context, k *runKit, run contract.SecretRun, root int) {
	if run.Dotenv == nil || run.Dotenv.Mode == contract.DotenvFile {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	k.dotenv.stop, k.dotenv.done = cancel, make(chan struct{})
	name := filepath.Base(run.Dotenv.Path)
	blind := func() {
		fmt.Fprintf(r.stderr, "clubmate secrets: %s gave no text, since Clubmate could not see which programs read it; with --dotenv=file the run gets a real file\n", name)
	}
	leak := func(pid int) {
		reader := ""
		if program := fifoenv.Name(pid); program != "" {
			reader = fmt.Sprintf("%s (process %d)", program, pid)
		}
		fmt.Fprintf(r.stderr, "clubmate secrets: a program outside the run read %s\n", name)
		lctx, stop := context.WithTimeout(context.WithoutCancel(ctx), secretsEndWait)
		defer stop()
		if err := r.call(lctx, cmdid.SecretsRunDotenv, contract.SecretRunDotenv{Token: r.token, Run: run.Run, Leak: true, Reader: reader}, nil); err != nil {
			fmt.Fprintln(r.stderr, "clubmate secrets: this was not recorded:", err)
		}
	}
	go func() {
		defer close(k.dotenv.done)
		if err := fifoenv.Serve(ctx, run.Dotenv.Path, root, run.Dotenv.Content, leak, blind); err != nil {
			fmt.Fprintln(r.stderr, "clubmate secrets:", err)
		}
	}()
}

func (d *dotenvFile) close() {
	if d.stop != nil {
		d.stop()
		<-d.done
	}
	fifoenv.Remove(d.path, d.id)
}
