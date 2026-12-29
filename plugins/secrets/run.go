package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"clubmate/internal/secretmask"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/hookrun"
	"clubmate/plugins/internal/secretsapi"
)

const (
	runPrefix = "run/"

	defaultRunSeconds = 120
	maxRunSeconds     = 600
	runSlack          = 15 * time.Second
	runStop           = 10 * time.Second
	keepRuns          = 30 * 24 * time.Hour
	maxOutput         = 64 << 10
	maxArgv           = 256 << 10
)

var (
	errNoArgv       = errors.New("command: name the program to run")
	errNoPlace      = errors.New("path and cwd: give both as absolute paths")
	errArgvSize     = fmt.Errorf("command: more than %d bytes", maxArgv)
	errNeedSecret   = errors.New("name at least one secret or a profile: this is no general shell")
	errDotenvMode   = errors.New("dotenv: use fifo or file, and only with a profile")
	errOtherCaller  = errors.New("the caller token belongs to another session: use the one of your own shell")
	errAgentSession = errors.New("only an agent session may run this command; in a terminal use cm secrets run")
	errNoCLI        = errors.New("the clubmate command is not in this build")
	errNoStart      = errors.New("Clubmate could not start the program, try again")
	errRunTimeout   = fmt.Errorf("timeout: use 1 to %d seconds", maxRunSeconds)
	errNoRun        = errors.New("there is no such run")
	errNoSessionEnv = errors.New("Clubmate could not read the environment of this session, try again")
)

type runState struct {
	At      time.Time `json:"at"`
	Caller  string    `json:"caller"`
	Dir     string    `json:"dir,omitempty"`
	Records []Record  `json:"records"`
}

type runArgs struct {
	Secrets []string `json:"secrets"`
	Profile string   `json:"profile"`
	Command []string `json:"command"`
	Cwd     string   `json:"cwd"`
	Timeout int      `json:"timeout"`
}

type runReply struct {
	Exit      int    `json:"exit"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated,omitempty"`
	Replaced  bool   `json:"replaced,omitempty"`
}

type maskedOutput struct {
	mu     sync.Mutex
	stream *secretmask.Stream
	out    clippedOutput
	names  []string
}

type clippedOutput struct {
	head []byte
	tail []byte
	lost int
}

func (p *plugin) beginCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in contract.SecretRunBegin
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	if err := cliOnly(cmd); err != nil {
		return nil, err
	}
	c, err := p.callerOf(ctx, cmd, in.Token)
	if err != nil {
		return nil, err
	}
	in.Secrets = cleanList(in.Secrets)
	if err := checkRun(in.Secrets, in.Profile, in.Argv); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(in.Path) || !filepath.IsAbs(in.Cwd) {
		return nil, errNoPlace
	}
	if in.Dotenv != "" && (in.Profile == "" || in.Dotenv != contract.DotenvFIFO && in.Dotenv != contract.DotenvFile) {
		return nil, errDotenvMode
	}
	return p.begin(ctx, c, in)
}

func (p *plugin) callerOf(ctx context.Context, cmd pluginsdk.CommandRun, token string) (caller, error) {
	c, err := p.resolve(ctx, token)
	if err != nil {
		return c, err
	}
	if cmd.Caller != "" && cmd.Caller != c.Session {
		return c, errOtherCaller
	}
	return c, nil
}

func checkRun(names []string, profile string, argv []string) error {
	size := 0
	for _, arg := range argv {
		size += len(arg)
	}
	switch {
	case len(argv) == 0 || strings.TrimSpace(argv[0]) == "":
		return errNoArgv
	case size > maxArgv:
		return errArgvSize
	case len(names) == 0 && profile == "":
		return errNeedSecret
	case len(names) > 0 && profile != "":
		return errOneOf
	}
	return nil
}

func (p *plugin) begin(ctx context.Context, c caller, in contract.SecretRunBegin) (contract.SecretRun, error) {
	pf, secrets, err := p.wanted(ctx, in)
	if err != nil {
		return contract.SecretRun{}, err
	}
	record := Record{Session: c.Session, Workspace: c.Workspace, Caller: c.Kind, Mode: modeRun, Target: clipLine(filepath.Base(in.Argv[0]), maxNameShown)}
	if err := p.checkUse(ctx, c, secrets, in, record); err != nil {
		return contract.SecretRun{}, err
	}
	if in.Dotenv != "" {
		if err := p.freeDotenv(ctx, filepath.Join(in.Cwd, pf.File)); err != nil {
			return contract.SecretRun{}, err
		}
	}
	record.Target, record.seen = p.programLine(ctx, in.Argv)
	record.seen.path, record.seen.cwd, record.seen.profile = in.Path, in.Cwd, in.Profile
	record, permits, err := p.permit(ctx, c, record, p.runUse(in, pf, secrets, record.Target))
	if err != nil {
		return contract.SecretRun{}, err
	}
	if pf, secrets, err = p.wanted(ctx, in); err != nil {
		return contract.SecretRun{}, err
	}
	for _, s := range secrets {
		if _, ok := permits[s.Name]; !ok {
			return contract.SecretRun{}, errProfileChanged
		}
	}
	if err := p.checkUse(ctx, c, secrets, in, record); err != nil {
		return contract.SecretRun{}, err
	}
	run, err := p.deliver(ctx, secrets)
	if err != nil {
		return contract.SecretRun{}, err
	}
	run.Run = newID("run_")
	if in.Dotenv != "" {
		if err := p.addDotenv(ctx, &run, c, pf, secrets, in); err != nil {
			return contract.SecretRun{}, err
		}
	}
	go p.sweepRuns(p.bg)
	state := runState{At: p.now(), Caller: c.ID, Dir: run.Dir}
	for _, s := range secrets {
		r := record
		r.Secret, r.Decision, r.Why, r.Device = s.Name, decisionAllowed, permits[s.Name].Why, permits[s.Name].Device
		if r, err = p.audit(ctx, r); err != nil {
			return contract.SecretRun{}, err
		}
		state.Records = append(state.Records, r)
	}
	if err := p.h.StorageSet(ctx, runPrefix+run.Run, state); err != nil {
		return contract.SecretRun{}, fmt.Errorf("record the run: %w", err)
	}
	return run, nil
}

func (p *plugin) wanted(ctx context.Context, in contract.SecretRunBegin) (Profile, []Secret, error) {
	if in.Profile == "" {
		secrets, err := p.known(in.Secrets)
		return Profile{}, secrets, err
	}
	pf, err := p.profileAt(ctx, in.Cwd, in.Profile)
	if err != nil {
		return pf, nil, err
	}
	secrets, err := p.profileSecrets(pf)
	return pf, secrets, err
}

func (p *plugin) runUse(in contract.SecretRunBegin, pf Profile, secrets []Secret, line string) use {
	u := use{names: make([]string, 0, len(secrets)), line: line, details: runDetails(in), key: p.useKey(modeRun, append([]string{in.Path, in.Cwd, in.Dotenv}, in.Argv...))}
	for _, s := range secrets {
		u.names = append(u.names, s.Name)
	}
	if in.Profile != "" {
		u.group, u.label = pf.key(), clipLine(pf.label(), maxNameShown)
	}
	switch in.Dotenv {
	case contract.DotenvFIFO:
		u.details += "\nOnly this program also reads them in " + pf.File
	case contract.DotenvFile:
		u.details += "\nAny program on this Mac, also the agent, can read " + pf.File + " while it runs."
	}
	return u
}

func (p *plugin) known(names []string) ([]Secret, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Secret, 0, len(names))
	envs := map[string]string{}
	for _, name := range names {
		s, ok := p.secrets[name]
		if !ok {
			return nil, errNoSecret(name)
		}
		if other, taken := envs[s.Env]; taken && s.Env != "" {
			return nil, fmt.Errorf("%s and %s both set %s: run them one after the other", other, s.Name, s.Env)
		}
		envs[s.Env] = s.Name
		out = append(out, s)
	}
	return out, nil
}

func (p *plugin) checkUse(ctx context.Context, c caller, secrets []Secret, in contract.SecretRunBegin, r Record) error {
	for _, s := range secrets {
		err := error(nil)
		if !s.inWorkspace(c.Workspace) {
			err = fmt.Errorf("%s does not work in this workspace", s.Name)
		} else if s.Kind == kindHTTP && s.Env == "" {
			err = fmt.Errorf("%s has no env name, so no program gets it: send the request through the proxy of secrets_list", s.Name)
		} else if s.Kind == kindSigner {
			err = fmt.Errorf("%s is a signing key, so no program gets it: it signs with secrets_sign", s.Name)
		} else if s.Kind == kindSSH {
			err = s.refusesHost(ctx, in.Argv, in.Cwd)
		} else if s.Kind != kindReference {
			err = s.refuses(in.Argv, in.Path)
		}
		if err != nil {
			return errors.Join(p.auditAll(ctx, r, []string{s.Name}, decisionRefused, err.Error()), err)
		}
	}
	return nil
}

func (p *plugin) auditAll(ctx context.Context, r Record, names []string, decision, why string) error {
	for _, name := range names {
		r.Secret, r.Decision, r.Why = name, decision, why
		if _, err := p.audit(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

func runDetails(in contract.SecretRunBegin) string {
	return "Program: " + clipLine(in.Path, maxLine) + "\nFolder: " + clipLine(in.Cwd, maxLine)
}

func (p *plugin) useKey(mode string, parts []string) string {
	h := hmac.New(sha256.New, p.key)
	h.Write([]byte(mode))
	for _, part := range parts {
		h.Write([]byte{0})
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (p *plugin) deliver(ctx context.Context, secrets []Secret) (contract.SecretRun, error) {
	ctx, cancel := context.WithTimeout(ctx, valueTimeout)
	defer cancel()
	values := make([][]byte, len(secrets))
	errs := make([]error, len(secrets))
	var wg sync.WaitGroup
	for i, s := range secrets {
		if s.Kind == kindReference {
			continue
		}
		wg.Go(func() { values[i], errs[i] = p.loadValue(ctx, s) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return contract.SecretRun{}, err
	}
	run := contract.SecretRun{Env: map[string]string{}}
	for i, s := range secrets {
		if s.Kind == kindReference {
			continue
		}
		s.deliver(&run, values[i])
		if s.masked() {
			run.Mask = append(run.Mask, contract.SecretMask{Name: s.Name, Secret: values[i]})
		}
	}
	if len(run.Keys) > 0 {
		maps.Copy(run.Env, sshRunEnv)
	}
	if len(run.Keys) > 0 || len(run.Files) > 0 {
		run.Dir = newRunDir()
	}
	return run, nil
}

func (p *plugin) runEndCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in contract.SecretRunEnd
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	if err := cliOnly(cmd); err != nil {
		return nil, err
	}
	c, err := p.callerOf(ctx, cmd, in.Token)
	if err != nil && !errors.Is(err, errCallerGone) {
		return nil, err
	}
	var state runState
	found, err := p.h.StorageGet(ctx, runPrefix+in.Run, &state)
	if err != nil {
		return nil, fmt.Errorf("read the run: %w", err)
	}
	if !found || state.Caller != c.ID {
		return nil, errNoRun
	}
	for _, r := range state.Records {
		r.Result, r.DurationMS = "exit "+strconv.Itoa(in.Exit), max(in.DurationMS, 0)
		if err := p.finish(ctx, r); err != nil {
			return nil, err
		}
	}
	if state.Dir != "" && !p.dropRunDir(state.Dir) {
		return nil, nil
	}
	if err := p.dropDotenv(ctx, in.Run); err != nil {
		return nil, err
	}
	return nil, p.h.StorageDelete(ctx, runPrefix+in.Run)
}

func (p *plugin) runCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in runArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	in.Secrets, in.Timeout = cleanList(in.Secrets), cmp.Or(in.Timeout, defaultRunSeconds)
	if cmd.Caller == "" || cmd.Via != "" && cmd.Via != pluginsdk.ViaCore {
		return nil, errAgentSession
	}
	if in.Timeout < 1 || in.Timeout > maxRunSeconds {
		return nil, errRunTimeout
	}
	if err := checkRun(in.Secrets, in.Profile, in.Command); err != nil {
		return nil, err
	}
	if p.cli == "" {
		return nil, errNoCLI
	}
	lin, err := p.lineage(ctx, cmd.Caller)
	if err != nil {
		return nil, err
	}
	env, dir, err := p.sessionEnv(ctx, cmd.Caller, lin.Workspace)
	if err != nil {
		return nil, err
	}
	if dir, err = runDir(cmp.Or(in.Cwd, dir), dir); err != nil {
		return nil, err
	}
	return p.runCLI(ctx, cmd.Caller, lin, in, env, dir)
}

func (p *plugin) sessionEnv(ctx context.Context, session, workspace string) ([]string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, agentsWait)
	defer cancel()
	var got secretsapi.SessionEnv
	if err := p.h.RunCommand(ctx, cmdid.AgentsSessionEnv, "", map[string]string{"session": session}, &got); err != nil {
		logError("read the environment of a session", err)
		return nil, "", errNoSessionEnv
	}
	token, err := p.sign(caller{Kind: secretsapi.CallerSession, ID: session, Session: session, Workspace: workspace})
	if err != nil {
		return nil, "", err
	}
	drop := map[string]bool{}
	for _, name := range got.Drop {
		drop[name] = true
	}
	for _, name := range p.droppedNames() {
		drop[name] = true
	}
	for name := range got.Set {
		drop[name] = true
	}
	drop[contract.SecretsURLEnv] = true
	env := slices.DeleteFunc(slices.Clone(p.environ()), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return drop[name]
	})
	for name, value := range got.Set {
		env = append(env, name+"="+value)
	}
	env = append(env, contract.SecretsCallerEnv+"="+token)
	if p.proxy.url != "" {
		env = append(env, contract.SecretsURLEnv+"="+p.proxy.url)
	}
	return withTools(env, pluginsdk.ToolsDir()), got.Dir, nil
}

func withTools(env []string, tools string) []string {
	i := slices.IndexFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "PATH=") })
	if tools == "" || i < 0 {
		return env
	}
	env[i] += string(os.PathListSeparator) + tools
	return env
}

func runDir(dir, worktree string) (string, error) {
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(worktree, dir)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("cwd: there is no folder %s", clipLine(dir, maxLine))
	}
	return dir, nil
}

func (p *plugin) runCLI(ctx context.Context, session string, lin secretsapi.Lineage, in runArgs, env []string, dir string) (runReply, error) {
	ctx, cancel := context.WithTimeout(ctx, p.askWait+valueTimeout+time.Duration(in.Timeout)*time.Second+runSlack)
	defer cancel()
	mask, _ := p.masker(ctx)
	args := []string{"secrets", "run", "--wait-fd", "3", "--timeout", strconv.Itoa(in.Timeout) + "s"}
	for _, name := range in.Secrets {
		args = append(args, "--secret", name)
	}
	if in.Profile != "" {
		args = append(args, "--profile", in.Profile)
	}
	cmd := exec.CommandContext(ctx, p.cli, append(append(args, "--"), in.Command...)...)
	cmd.Dir, cmd.Env = dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = runStop
	out := maskedOutput{stream: mask.Stream()}
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := p.startAsAgent(ctx, cmd, session, lin.Workspace, filepath.Base(in.Command[0])); err != nil {
		return runReply{}, err
	}
	err := cmd.Wait()
	exit, exited := errors.AsType[*exec.ExitError](err)
	if err != nil && !exited && !errors.Is(err, exec.ErrWaitDelay) {
		logError("run a program", errors.New("clubmate secrets run did not end"))
		return runReply{}, errNoStart
	}
	reply := runReply{}
	if exited {
		reply.Exit = exit.ExitCode()
	}
	names := out.close()
	reply.Output, reply.Truncated, reply.Replaced = out.out.text()
	if len(names) > 0 {
		seen := secretsapi.LeakArgs{Workspace: lin.Workspace, Session: session, Title: lin.Titles[session], Surface: secretsapi.SurfaceTranscript, Names: names}
		logError("record a masked value", p.leakSeen(ctx, seen))
	}
	return reply, nil
}

func (p *plugin) startAsAgent(ctx context.Context, cmd *exec.Cmd, session, workspace, program string) error {
	wait, begin, err := os.Pipe()
	if err != nil {
		return errNoStart
	}
	defer begin.Close()
	cmd.ExtraFiles = []*os.File{wait}
	release, err := hookrun.StartAgent(cmd)
	wait.Close()
	if err != nil {
		logError("run a program", errors.New("clubmate secrets run did not start"))
		return errNoStart
	}
	// The caller owns Wait. Cleanup retries while this CLI or a descendant lives.
	defer func() { go release() }()
	rctx, cancel := context.WithTimeout(ctx, agentsWait)
	defer cancel()
	_, err = p.h.RegisterAgentProcess(rctx, workspace, cmd.Process.Pid, clipLine(program, maxNameShown)+" · with secrets")
	if err == nil {
		err = p.h.SetAgentProcessSessions(rctx, cmd.Process.Pid, []string{session})
	}
	if err == nil {
		_, err = begin.Write([]byte{1})
	}
	if err != nil {
		logError("register the process of a run", err)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		return errNoStart
	}
	return nil
}

func (o *maskedOutput) Write(b []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.take(o.stream.Push(b))
	return len(b), nil
}

func (o *maskedOutput) close() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.take(o.stream.Close())
	slices.Sort(o.names)
	return slices.Compact(o.names)
}

func (o *maskedOutput) take(b []byte, names []string) {
	o.out.add(b)
	o.names = append(o.names, names...)
}

func (o *clippedOutput) add(b []byte) {
	if room := maxOutput/2 - len(o.head); room > 0 {
		take := min(room, len(b))
		o.head, b = append(o.head, b[:take]...), b[take:]
	}
	o.tail = append(o.tail, b...)
	if over := len(o.tail) - maxOutput/2; over > 0 {
		o.lost += over
		o.tail = bytes.Clone(o.tail[over:])
	}
}

func (o *clippedOutput) text() (text string, truncated, replaced bool) {
	if o.lost == 0 {
		text = string(o.head) + string(o.tail)
		return strings.ToValidUTF8(text, "�"), false, !utf8.ValidString(text)
	}
	head, tail := o.head[:wholeRunes(o.head)], o.tail
	for range min(utf8.UTFMax-1, len(tail)) {
		if utf8.RuneStart(tail[0]) {
			break
		}
		tail = tail[1:]
	}
	text = string(head) + fmt.Sprintf("\n… %d bytes left out …\n", o.lost) + string(tail)
	return strings.ToValidUTF8(text, "�"), true, !utf8.ValidString(text)
}

func bundledCLI() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return ""
	}
	cli := filepath.Join(filepath.Dir(exe), "..", "..", "clubmate")
	if info, err := os.Stat(cli); err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
		return ""
	}
	return cli
}
