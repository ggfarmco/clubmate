//go:build darwin

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"clubmate/internal/rpc"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

const (
	holdBrief      = 2 * time.Second
	holdReviewWait = 15 * time.Second

	holdNoKey = 0xff

	holdRed  = "\x1b[31m%s\x1b[0m"
	holdKeys = "  \x1b[2m↩ restart · q close\x1b[0m"

	holdReset = "\x1b7\x1b[?1049l\x1b[?2026l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1004l\x1b[?1006l\x1b[?2004l" +
		"\x1b[?1l\x1b>\x1b[<9u\x1b[>4;0m\x1b7\x1b[r\x1b8\x1b[0m\x1b[?25h"
)

var (
	errHoldTerminal = errors.New("clubmate hold runs in a terminal only")
	errHoldNoArgv   = errors.New("Clubmate gave no command")
	errHoldEnded    = &ExitError{Code: exitSignal + int(syscall.SIGHUP)}

	endsWithOne = []string{"vi"}
)

type hold struct {
	in    *os.File
	out   *os.File
	err   *os.File
	again func(ctx context.Context) ([]string, error)
}

func (a *app) holdCmd() *cobra.Command {
	review := ""
	cmd := &cobra.Command{
		Use:    "hold [--review <id>] -- <program> [args...]",
		Short:  "Run a program in this terminal and keep its text when it ends with an error",
		Hidden: true,
		Args:   cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			h := hold{in: os.Stdin, out: os.Stdout, err: os.Stderr}
			if review != "" {
				h.again = func(ctx context.Context) ([]string, error) { return a.reviewArgv(ctx, review) }
			}
			return h.run(cmd.Context(), args)
		},
	}
	cmd.Flags().StringVar(&review, "review", "", "review whose changes are read again before a restart")
	return cmd
}

func (a *app) reviewArgv(ctx context.Context, review string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, holdReviewWait)
	defer cancel()
	params := commandParams(cmdid.EditorsReviewArgv, "")
	params["args"] = contract.EditorReviewArgv{ID: review, Terminal: os.Getenv(sessionEnv)}
	var reply contract.EditorReviewCommand
	if err := a.call(ctx, "command.run", params, &reply); err != nil {
		if message, refused := rpc.Refusal(err); refused {
			err = errors.New(message)
		}
		return nil, err
	}
	if len(reply.Argv) == 0 {
		return nil, errHoldNoArgv
	}
	return reply.Argv, nil
}

func (h hold) run(ctx context.Context, argv []string) error {
	fd := int(h.in.Fd())
	saved, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		return errHoldTerminal
	}
	saved.Cc[unix.VSUSP], saved.Cc[unix.VDSUSP] = holdNoKey, holdNoKey
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, saved); err != nil {
		return err
	}
	signal.Notify(make(chan os.Signal, 1), syscall.SIGINT, syscall.SIGQUIT)
	for {
		started := time.Now()
		code, err := h.program(argv)
		if errors.Is(err, errHoldEnded) {
			return err
		}
		name := filepath.Base(argv[0])
		if err == nil && endedNormally(name, code, time.Since(started)) {
			return h.restore(fd, saved)
		}
		if err := h.restore(fd, saved); err != nil {
			return err
		}
		if argv, err = h.wait(ctx, fd, argv, endLine(name, code, err)); argv == nil || err != nil {
			return err
		}
	}
}

func (h hold) program(argv []string) (int, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = h.in, h.out, h.err
	cmd.SysProcAttr = &syscall.SysProcAttr{Foreground: true, Ctty: int(h.in.Fd())}
	ends := make(chan os.Signal, 2)
	signal.Notify(ends, syscall.SIGHUP, syscall.SIGTERM)
	defer signal.Stop(ends)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	done := make(chan syscall.WaitStatus, 1)
	go func() { done <- waitAwake(pid) }()
	ended := false
	for {
		select {
		case status := <-done:
			if ended || len(ends) > 0 {
				return 0, errHoldEnded
			}
			return statusCode(status), nil
		case sig := <-ends:
			ended = true
			_ = syscall.Kill(-pid, sig.(syscall.Signal))
		}
	}
}

func waitAwake(pid int) syscall.WaitStatus {
	for {
		var status syscall.WaitStatus
		_, err := syscall.Wait4(pid, &status, syscall.WUNTRACED, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil || status.Exited() || status.Signaled():
			return status
		default:
			_ = syscall.Kill(-pid, syscall.SIGCONT)
		}
	}
}

func (h hold) restore(fd int, saved *unix.Termios) error {
	signal.Ignore(syscall.SIGTTOU)
	defer signal.Reset(syscall.SIGTTOU)
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPGRP, unix.Getpgrp()); err != nil {
		return err
	}
	if err := unix.SetNonblock(fd, false); err != nil {
		return err
	}
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, saved); err != nil {
		return err
	}
	_, err := io.WriteString(h.out, holdReset)
	return err
}

func (h hold) wait(ctx context.Context, fd int, argv []string, line string) ([]string, error) {
	cooked, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	defer term.Restore(fd, cooked)
	for {
		_ = unix.IoctlSetPointerInt(fd, unix.TIOCFLUSH, unix.TCIFLUSH)
		fmt.Fprint(h.out, "\r\n", line, holdKeys)
		if again, err := h.restart(); !again || err != nil {
			return nil, err
		}
		fmt.Fprint(h.out, "\r\n")
		if h.again == nil {
			return argv, nil
		}
		next, err := h.again(ctx)
		if err == nil {
			return next, nil
		}
		line = fmt.Sprintf(holdRed, "Couldn't read the changes: "+strings.Join(strings.Fields(err.Error()), " "))
	}
}

func (h hold) restart() (bool, error) {
	buf := make([]byte, 64)
	for {
		n, err := h.in.Read(buf)
		if err != nil {
			return false, err
		}
		if n != 1 {
			continue
		}
		switch buf[0] {
		case '\r', '\n':
			return true, nil
		case 'q':
			return false, nil
		}
	}
}

func endedNormally(program string, code int, took time.Duration) bool {
	if took < holdBrief {
		return false
	}
	return code == 0 || code == 1 && slices.Contains(endsWithOne, program)
}

func endLine(program string, code int, err error) string {
	switch {
	case err != nil:
		return fmt.Sprintf(holdRed, program+" did not start: "+err.Error())
	case code == 0:
		return program + " finished."
	}
	return fmt.Sprintf(holdRed, fmt.Sprintf("%s exited (code %d).", program, code))
}
