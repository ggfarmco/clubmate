package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"clubmate/internal/rpc"
	"clubmate/internal/secretmask"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

const (
	secretsBeginWait = 170 * time.Second
	secretsEndWait   = 5 * time.Second
	secretsDrain     = 2 * time.Second
	secretsStop      = 3 * time.Second
	secretsPayload   = 256 << 10
	secretsValue     = 64 << 10

	exitNoCaller = 2
	exitTimeout  = 124
	exitNoExec   = 126
	exitNotFound = 127
	exitSignal   = 128

	noCallerText = "no Clubmate caller: run this inside a Clubmate agent session or terminal"
)

var (
	errSecretsOwner = errors.New("only the owner sets a secret, outside an agent session")
	errSecretEmpty  = errors.New("the value is empty; nothing was changed")
	errSecretLong   = fmt.Errorf("the value is longer than %d KiB; nothing was changed", secretsValue>>10)
)

var errRestarted = errors.New("Clubmate's secrets plugin restarted or does not run: run the same command again, a question to the user stays open")

var secretsSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}

type secretsRun struct {
	call    func(ctx context.Context, id string, args, out any) error
	token   string
	secrets []string
	profile string
	dotenv  string
	timeout time.Duration
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
}

type secretsSign struct {
	call   func(ctx context.Context, id string, args, out any) error
	token  string
	key    string
	format string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

func (a *app) secretsCmd() *cobra.Command {
	run := secretsRun{call: a.secretsCall}
	waitFD := 0
	cmd := &cobra.Command{Use: "secrets", Short: "Run programs with the secrets stored in Clubmate"}
	sub := &cobra.Command{
		Use:   "run --secret NAME... | --profile NAME -- program [args...]",
		Short: "Run one program with stored secrets in its environment; its output shows them as ‹NAME›",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if waitFD > 0 && !released(waitFD) {
				return &ExitError{Code: 1}
			}
			run.token = os.Getenv(contract.SecretsCallerEnv)
			run.stdin, run.stdout, run.stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
			if code := run.do(cmd.Context(), args); code != 0 {
				return &ExitError{Code: code}
			}
			return nil
		},
	}
	sub.Flags().SetInterspersed(false)
	sub.Flags().StringArrayVar(&run.secrets, "secret", nil, "a secret the program gets (repeat for more)")
	sub.Flags().StringVar(&run.profile, "profile", "", "a .env profile of this repo in place of --secret")
	sub.Flags().StringVar(&run.dotenv, "dotenv", "", "with --profile: also serve the values as a .env file to this program only; =file writes a real file that is gone after the run")
	sub.Flags().Lookup("dotenv").NoOptDefVal = contract.DotenvFIFO
	sub.Flags().DurationVar(&run.timeout, "timeout", 0, "stop the program after this time (default: no limit)")
	sub.Flags().IntVar(&waitFD, "wait-fd", 0, "read one byte from this file descriptor before the start")
	_ = sub.Flags().MarkHidden("wait-fd")
	cmd.AddCommand(sub, a.secretsSignCmd(), a.secretsSetCmd())
	return cmd
}

func (a *app) secretsSignCmd() *cobra.Command {
	s := secretsSign{call: a.secretsCall}
	cmd := &cobra.Command{
		Use:   "sign --key NAME --format FORMAT < payload.json",
		Short: "Sign one payload with a signing key stored in Clubmate; prints the signature as JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s.token = os.Getenv(contract.SecretsCallerEnv)
			s.stdin, s.stdout, s.stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
			if code := s.do(cmd.Context()); code != 0 {
				return &ExitError{Code: code}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&s.key, "key", "", "the name of the signing key")
	cmd.Flags().StringVar(&s.format, "format", "", "what the payload is, for example evm-tx")
	_ = cmd.MarkFlagRequired("key")
	_ = cmd.MarkFlagRequired("format")
	return cmd
}

// secretSet is what secrets.set takes from a terminal: a field that is left out stays as it is.
type secretSet struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind,omitempty"`
	Value         []byte   `json:"valueBytes"`
	AllWorkspaces bool     `json:"allWorkspaces,omitempty"`
	Scope         []string `json:"scope,omitempty"`
}

func (a *app) secretsSetCmd() *cobra.Command {
	var in secretSet
	cmd := &cobra.Command{
		Use:   "set NAME [< value]",
		Short: "Add a secret or replace its value; the value comes from the input or a prompt that does not show it",
		Long: "Add a secret or replace its value. The value comes from the input or from a prompt that does not show it.\n" +
			"A secret of the kind file keeps each byte. The other kinds are text: one line end at the end is cut, and data that is not text is refused.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if os.Getenv(agentSessionEnv) != "" {
				return errSecretsOwner
			}
			in.Name = args[0]
			var err error
			if in.Value, err = readSecret(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr(), in.Name); err != nil {
				return err
			}
			var done struct {
				Name    string `json:"name"`
				Created bool   `json:"created"`
				Short   bool   `json:"short"`
			}
			if err := a.secretsCall(cmd.Context(), cmdid.SecretsSet, in, &done); err != nil {
				if errors.Is(err, rpc.ErrPluginError) && !in.AllWorkspaces && len(in.Scope) == 0 {
					return fmt.Errorf("%w (a new secret needs --kind, and --all-workspaces or --workspace <id>)", err)
				}
				return err
			}
			return a.render(done, func(w io.Writer) {
				fmt.Fprintln(w, map[bool]string{true: "added", false: "changed"}[done.Created], done.Name)
				if done.Short {
					fmt.Fprintln(w, "The value is too short to hide in the output of programs.")
				}
			})
		},
	}
	cmd.Flags().StringVar(&in.Kind, "kind", "", "for a new secret: env (a variable for a program) or file")
	cmd.Flags().BoolVar(&in.AllWorkspaces, "all-workspaces", false, "the secret works in every workspace")
	cmd.Flags().StringArrayVar(&in.Scope, "workspace", nil, "id of a workspace where the secret works (repeat for more)")
	cmd.MarkFlagsMutuallyExclusive("all-workspaces", "workspace")
	return cmd
}

// readSecret takes the whole input as it is, or one line that the terminal does not show. The plugin knows the kind,
// so it cuts the last line end of a text and has the exact limit.
func readSecret(ctx context.Context, in io.Reader, prompt io.Writer, name string) ([]byte, error) {
	var raw []byte
	var err error
	if isTerminal(in) {
		raw, err = askSecret(ctx, int(in.(*os.File).Fd()), prompt, name)
	} else {
		raw, err = io.ReadAll(io.LimitReader(in, secretsValue+2))
	}
	switch {
	case err != nil:
		return nil, err
	case len(raw) == 0:
		return nil, errSecretEmpty
	case len(raw) > secretsValue+1:
		return nil, errSecretLong
	}
	return raw, nil
}

// askSecret shows the letters again also when the user stops it.
func askSecret(ctx context.Context, fd int, prompt io.Writer, name string) ([]byte, error) {
	before, err := term.GetState(fd)
	if err != nil {
		return nil, err
	}
	ctx, stop := signal.NotifyContext(ctx, secretsSignals...)
	defer stop()
	fmt.Fprintf(prompt, "Value of %s (not shown): ", name)
	type typed struct {
		raw []byte
		err error
	}
	done := make(chan typed, 1)
	go func() {
		raw, err := term.ReadPassword(fd)
		done <- typed{raw, err}
	}()
	defer fmt.Fprintln(prompt)
	select {
	case got := <-done:
		return got.raw, got.err
	case <-ctx.Done():
		return nil, errors.Join(errors.New("stopped; nothing was changed"), term.Restore(fd, before))
	}
}

func released(fd int) bool {
	f := os.NewFile(uintptr(fd), "wait")
	if f == nil {
		return false
	}
	defer f.Close()
	n, _ := f.Read(make([]byte, 1))
	return n == 1
}

func (a *app) secretsCall(ctx context.Context, id string, args, out any) error {
	params := commandParams(id, "")
	params["args"] = args
	return restarted(a.call(ctx, "command.run", params, out))
}

func restarted(err error) error {
	if errors.Is(err, rpc.ErrPluginUnavailable) {
		return errRestarted
	}
	return err
}

func (r secretsRun) do(ctx context.Context, argv []string) int {
	if r.token == "" {
		return r.fail(exitNoCaller, noCallerText)
	}
	path, err := exec.LookPath(argv[0])
	switch {
	case errors.Is(err, fs.ErrPermission):
		return r.fail(exitNoExec, argv[0]+" cannot be run")
	case err != nil:
		return r.fail(exitNotFound, argv[0]+" was not found")
	}
	if path, err = filepath.Abs(path); err != nil {
		return r.fail(1, err.Error())
	}
	cwd, err := os.Getwd()
	if err != nil {
		return r.fail(1, err.Error())
	}
	bctx, cancel := context.WithTimeout(ctx, secretsBeginWait)
	defer cancel()
	var run contract.SecretRun
	begin := contract.SecretRunBegin{Token: r.token, Secrets: r.secrets, Profile: r.profile, Dotenv: r.dotenv, Argv: argv, Path: path, Cwd: cwd}
	if err := r.call(bctx, cmdid.SecretsRunBegin, begin, &run); err != nil {
		return r.fail(1, err.Error())
	}
	started := time.Now()
	code := r.exec(ctx, path, argv, run)
	ectx, stop := context.WithTimeout(context.WithoutCancel(ctx), secretsEndWait)
	defer stop()
	end := contract.SecretRunEnd{Token: r.token, Run: run.Run, Exit: code, DurationMS: time.Since(started).Milliseconds()}
	if err := r.call(ectx, cmdid.SecretsRunEnd, end, nil); err != nil {
		fmt.Fprintln(r.stderr, "clubmate secrets: the end of the run was not recorded:", err)
	}
	return code
}

func (s secretsSign) do(ctx context.Context) int {
	fail := func(code int, text string) int {
		fmt.Fprintln(s.stderr, "clubmate secrets:", text)
		return code
	}
	if s.token == "" {
		return fail(exitNoCaller, noCallerText)
	}
	payload, err := io.ReadAll(io.LimitReader(s.stdin, secretsPayload+1))
	if err != nil {
		return fail(1, err.Error())
	}
	if len(payload) > secretsPayload {
		return fail(1, "the payload is too large")
	}
	ctx, cancel := context.WithTimeout(ctx, secretsBeginWait)
	defer cancel()
	var reply json.RawMessage
	args := contract.SecretSign{Token: s.token, Key: s.key, Format: s.format, Payload: string(payload)}
	if err := s.call(ctx, cmdid.SecretsSign, args, &reply); err != nil {
		return fail(1, err.Error())
	}
	fmt.Fprintln(s.stdout, string(reply))
	return 0
}

func (r secretsRun) fail(code int, text string) int {
	fmt.Fprintln(r.stderr, "clubmate secrets:", text)
	return code
}

func (r secretsRun) exec(ctx context.Context, path string, argv []string, run contract.SecretRun) int {
	values := make([]secretmask.Value, 0, len(run.Mask))
	for _, m := range run.Mask {
		values = append(values, secretmask.Value(m))
	}
	mask := secretmask.New(values)
	stdout, stderr := mask.Writer(r.stdout), mask.Writer(r.stderr)
	defer stdout.Close()
	defer stderr.Close()

	signals := make(chan os.Signal, 4)
	signal.Notify(signals, secretsSignals...)
	defer signal.Stop(signals)
	kit, err := openKit(ctx, run)
	if err == nil {
		err = r.makeDotenv(ctx, kit, run)
	}
	if err != nil {
		if kit != nil {
			kit.close()
		}
		return r.fail(1, err.Error())
	}
	defer kit.close()
	cmd := &exec.Cmd{Path: path, Args: argv, Env: kit.environ(), Stdin: r.stdin, Stdout: stdout, Stderr: stderr, WaitDelay: secretsDrain}
	group := !isTerminal(r.stdin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: group}
	if err := cmd.Start(); err != nil {
		return r.fail(exitNoExec, argv[0]+" did not start")
	}
	r.serveDotenv(ctx, kit, run, cmd.Process.Pid)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	target := cmd.Process.Pid
	if group {
		target = -target
	}
	return r.wait(ctx, target, group, signals, done)
}

func (r secretsRun) wait(ctx context.Context, target int, group bool, signals <-chan os.Signal, done <-chan error) int {
	var limit <-chan time.Time
	if r.timeout > 0 {
		timer := time.NewTimer(r.timeout)
		defer timer.Stop()
		limit = timer.C
	}
	var kill <-chan time.Time
	stopped := false
	for {
		select {
		case err := <-done:
			if stopped {
				return exitTimeout
			}
			return exitCode(err)
		case sig := <-signals:
			if group || sig == syscall.SIGTERM || sig == syscall.SIGHUP {
				_ = syscall.Kill(target, sig.(syscall.Signal))
			}
			if sig == syscall.SIGTERM && kill == nil {
				kill = time.After(secretsStop)
			}
		case <-limit:
			fmt.Fprintf(r.stderr, "clubmate secrets: stopped after %s\n", r.timeout)
			stopped, limit = true, nil
			_ = syscall.Kill(target, syscall.SIGTERM)
			kill = time.After(secretsStop)
		case <-ctx.Done():
			ctx = context.WithoutCancel(ctx)
			_ = syscall.Kill(target, syscall.SIGTERM)
			kill = time.After(secretsStop)
		case <-kill:
			_ = syscall.Kill(target, syscall.SIGKILL)
		}
	}
}

func isTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func exitCode(err error) int {
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return 0
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok {
		return statusCode(status)
	}
	return exit.ExitCode()
}

func statusCode(status syscall.WaitStatus) int {
	if status.Signaled() {
		return exitSignal + int(status.Signal())
	}
	return status.ExitStatus()
}
