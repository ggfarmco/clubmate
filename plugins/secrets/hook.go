package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
	"clubmate/plugins/secrets/sign"
)

const (
	hookAllow = "allow"
	hookAsk   = "ask"
	hookDeny  = "deny"
	hookDefer = "defer"

	hookFailedPrefix = "hook-failed/"

	hookWait     = 14 * time.Second
	hiddenTarget = "target"

	hookRetry  = 300 * time.Millisecond
	hookLanes  = 4
	seenBuffer = 256

	whyHook       = "allowed by your hook"
	whyHookRefuse = "by your hook"
	hookDown      = "the hooks plugin did not answer"
	hookNoAnswer  = "it printed no decision"
	hookNobody    = "it asks you, and nobody is there"
	deniedText    = "denied by user"
	hookFailTitle = "The secret-requested hook gave no answer"
	hookFailText  = "%s Until it answers, Clubmate asks you for each use of a secret and refuses jobs that run by themselves."
)

var (
	errHookDenied = errors.New("the user's secret-requested hook refused it")
	errSeenFull   = errors.New("too many events wait")

	hookRank = map[string]int{hookAllow: 0, hookAsk: 1, hookDeny: 2}
)

type hookCaller struct {
	Kind      string `json:"kind"`
	Session   string `json:"session,omitempty"`
	Title     string `json:"title,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Parent    string `json:"parent,omitempty"`
	Job       string `json:"job,omitempty"`
}

type hookSecret struct {
	Name   string `json:"name"`
	Kind   string `json:"kind,omitempty"`
	Policy string `json:"policy,omitempty"`
}

type hookSign struct {
	Format  string      `json:"format"`
	Summary []sign.Line `json:"summary"`
}

type hookSeen struct {
	target  string
	path    string
	cwd     string
	profile string
	argv    []string
	hidden  []string
}

type hookInput struct {
	Event    string     `json:"event"`
	At       string     `json:"at"`
	Caller   hookCaller `json:"caller"`
	Secret   hookSecret `json:"secret"`
	Mode     string     `json:"mode"`
	Target   string     `json:"target,omitempty"`
	Argv     []string   `json:"argv,omitempty"`
	Path     string     `json:"path,omitempty"`
	Cwd      string     `json:"cwd,omitempty"`
	Profile  string     `json:"profile,omitempty"`
	Hidden   []string   `json:"hidden,omitempty"`
	Sign     *hookSign  `json:"sign,omitempty"`
	Policy   string     `json:"policy,omitempty"`
	Decision string     `json:"decision,omitempty"`
	Why      string     `json:"why,omitempty"`
}

type hookAnswer struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

type verdict struct {
	decision string
	reason   string
	hash     string

	refused bool
	asks    bool
	widens  bool
}

type verdicts map[string]verdict

type hookBook struct {
	mu     sync.Mutex
	failed map[string]string
	seen   chan Record
}

func newHookBook() hookBook {
	return hookBook{failed: map[string]string{}, seen: make(chan Record, seenBuffer)}
}

func (vs verdicts) refusal(names []string) error {
	for _, name := range names {
		if v := vs[name]; v.refused {
			return fmt.Errorf("%w: %s", errHookDenied, cmp.Or(v.reason, name))
		}
	}
	return nil
}

func (vs verdicts) question(names []string) (string, bool) {
	for _, name := range names {
		if v := vs[name]; v.asks {
			return strings.TrimSuffix("your hook asks: "+v.reason, ": "), true
		}
	}
	return "", false
}

func (p *plugin) askHooks(ctx context.Context, c caller, lin secretsapi.Lineage, r Record, names []string, policy func(Secret) string) (verdicts, error) {
	if c.Workspace == "" {
		return nil, nil
	}
	secrets := make([]Secret, 0, len(names))
	for _, name := range names {
		s, ok, err := p.secret(ctx, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errNoSecret(name)
		}
		secrets = append(secrets, s)
	}
	out := make([]verdict, len(secrets))
	lanes := make(chan struct{}, hookLanes)
	var wg sync.WaitGroup
	for i, s := range secrets {
		in := inputOf(r, s)
		in.Caller.Job = lin.Job
		if len(lin.Chain) > 1 {
			in.Caller.Parent = lin.Chain[1]
		}
		wg.Go(func() {
			lanes <- struct{}{}
			defer func() { <-lanes }()
			out[i] = p.hookDecision(ctx, in, s.HookMayAllow, policy(s))
		})
	}
	wg.Wait()
	vs := verdicts{}
	for i, s := range secrets {
		vs[s.Name] = out[i]
	}
	return vs, nil
}

func inputOf(r Record, s Secret) hookInput {
	in := hookInput{
		Caller:  hookCaller{Kind: r.Caller, Session: r.Session, Title: r.SessionTitle, Workspace: r.Workspace},
		Secret:  hookSecret{Name: s.Name, Kind: s.Kind, Policy: s.Policy},
		Mode:    r.Mode,
		Target:  cmp.Or(r.seen.target, r.Target),
		Argv:    r.seen.argv,
		Path:    r.seen.path,
		Cwd:     r.seen.cwd,
		Profile: r.seen.profile,
		Hidden:  r.seen.hidden,
	}
	if r.Sign != nil {
		in.Sign = &hookSign{Format: r.Sign.Format, Summary: r.Sign.Summary}
	}
	return in
}

func (p *plugin) hookDecision(ctx context.Context, in hookInput, mayAllow bool, policy string) verdict {
	in.Event, in.Policy = secretsapi.HookRequested, policy
	in.At = p.now().UTC().Format(time.RFC3339)
	ran, err := p.runHook(ctx, in, in.Caller.Workspace)
	switch {
	case secretsapi.Missing(err):
		return verdict{decision: policy}
	case err != nil:
		logError("run the secret-requested hook", err)
		ran = secretsapi.HookRan{Failed: hookDown}
	case !ran.Ran && ran.Failed == "":
		return verdict{decision: policy}
	}
	answer, failed := hookAnswer{}, ran.Failed
	if failed == "" {
		answer, failed = readAnswer(ran.Output)
	}
	if ctx.Err() == nil {
		p.noteHook(in.Caller.Workspace, ran.Hash, failed)
	}
	if failed != "" {
		answer = hookAnswer{Decision: hookAsk, Reason: "it gave no answer, " + failed}
	}
	answer.Reason = p.maskReason(ctx, answer.Reason)
	return settleAnswer(answer, ran.Hash, policy, in.Caller.Job != "", mayAllow && in.Secret.Kind != kindSigner && !slices.Contains(in.Hidden, hiddenTarget))
}

func settleAnswer(a hookAnswer, hash, policy string, unattended, mayAllow bool) verdict {
	v := verdict{decision: policy, reason: a.Reason, hash: hash}
	switch {
	case a.Decision == hookDefer:
	case a.Decision == hookAllow && policy != hookAllow && mayAllow:
		v.decision, v.widens = hookAllow, true
	case hookRank[a.Decision] > hookRank[policy]:
		v.decision = a.Decision
		v.refused = a.Decision == hookDeny
	case a.Decision == hookDeny:
		v.refused = true
	}
	v.asks = a.Decision == hookAsk
	if v.asks && unattended && policy == hookAllow {
		v.decision, v.asks, v.refused = hookDeny, false, true
		v.reason = strings.TrimSuffix(hookNobody+": "+v.reason, ": ")
	}
	return v
}

func readAnswer(output string) (hookAnswer, string) {
	var a hookAnswer
	if err := json.Unmarshal([]byte(output), &a); err != nil {
		return a, hookNoAnswer
	}
	if _, ok := hookRank[a.Decision]; !ok && a.Decision != hookDefer {
		return a, hookNoAnswer
	}
	return a, ""
}

func (p *plugin) maskReason(ctx context.Context, reason string) string {
	if strings.TrimSpace(reason) == "" {
		return ""
	}
	m, whole := p.masker(ctx)
	if !whole {
		return hiddenWhy
	}
	return clipLine(m.String(strings.TrimSpace(reason)), maxWhy)
}

func (p *plugin) runHook(ctx context.Context, in hookInput, workspace string) (secretsapi.HookRan, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return secretsapi.HookRan{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, hookWait)
	defer cancel()
	args := secretsapi.HookRun{Event: in.Event, Workspace: workspace, Input: string(raw), DropEnv: envNames(p.all())}
	for {
		var ran secretsapi.HookRan
		err := p.h.RunCommand(ctx, cmdid.HooksRunSecret, workspace, args, &ran)
		if err == nil || secretsapi.Missing(err) || !pluginsdk.Down(err) {
			return ran, err
		}
		select {
		case <-ctx.Done():
			return ran, err
		case <-time.After(hookRetry):
		}
	}
}

func (p *plugin) noteHook(workspace, hash, failed string) {
	mark := ""
	if failed != "" {
		mark = hash + " " + failed
	}
	p.hooks.mu.Lock()
	defer p.hooks.mu.Unlock()
	if p.hooks.failed[workspace] == mark {
		return
	}
	p.hooks.failed[workspace] = mark
	go p.storeHookMark(p.bg, workspace, mark, failed)
}

func (p *plugin) storeHookMark(ctx context.Context, workspace, mark, failed string) {
	key := hookFailedPrefix + workspace
	defer p.lockName(key)()
	ctx, cancel := context.WithTimeout(ctx, notifyWait)
	defer cancel()
	if failed == "" {
		logError("forget a failed hook", p.h.StorageDelete(ctx, key))
		return
	}
	logError("store a failed hook", p.h.StorageSet(ctx, key, mark))
	note := contract.Notification{WorkspaceID: workspace, Title: hookFailTitle, Message: fmt.Sprintf(hookFailText, sentence(errors.New(failed))), Kind: "info", Source: "secrets"}
	logError("notify about a failed hook", p.h.Call(ctx, "notify.post", note, nil))
}

func (p *plugin) loadHooks(ctx context.Context) error {
	return loadEach(ctx, p.h, hookFailedPrefix, func(key, mark string) {
		p.hooks.failed[strings.TrimPrefix(key, hookFailedPrefix)] = mark
	})
}

func (p *plugin) approveInTerminal(ctx context.Context, c caller, r Record, u use) error {
	why, asks := u.hooks.question(u.names)
	if !asks {
		return nil
	}
	if u.unshown != nil {
		return u.unshown
	}
	ctx, cancel := context.WithTimeout(ctx, p.askWait)
	defer cancel()
	args := map[string]string{"secret": clipLine(strings.Join(u.names, ", "), maxNameShown*2), "why": clipLine(why, maxNameShown*2)}
	ask := map[string]any{"workspaceId": c.Workspace, "title": "Use a secret in your terminal", "command": "secrets." + r.Mode, "args": args, "body": u.line + "\n" + u.details}
	if err := p.h.Call(ctx, approveMethod, ask, nil); err != nil {
		if strings.Contains(err.Error(), deniedText) {
			return errDenied
		}
		logError("ask the user", err)
		return errAskFailed
	}
	return nil
}

func (p *plugin) observe(r Record) {
	select {
	case p.hooks.seen <- r:
	default:
		logError("tell the hooks about "+r.Secret, errSeenFull)
	}
}

func (p *plugin) observeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-p.hooks.seen:
			p.tellHooks(ctx, r)
		}
	}
}

func (p *plugin) tellHooks(ctx context.Context, r Record) {
	event, topic := r.event()
	for _, workspace := range p.toldSpaces(ctx, r) {
		var note any = secretsapi.Noted{Workspace: workspace, Session: r.Session, Secret: r.Secret, Mode: r.Mode, Decision: r.Decision}
		if topic == secretsapi.TopicChanged {
			note = secretsapi.Changed{Values: p.maskedCount(), Workspace: workspace, Secret: r.Secret, Decision: r.Decision}
		}
		pctx, cancel := context.WithTimeout(ctx, notifyWait)
		_, err := p.h.Publish(pctx, topic, note)
		cancel()
		logError("publish "+topic, err)
		s, _, _ := p.secret(ctx, r.Secret)
		s.Name = r.Secret
		in := inputOf(r, s)
		in.Event, in.At, in.Decision, in.Why = event, r.At.Format(time.RFC3339), r.Decision, r.Why
		in.Caller.Workspace = workspace
		if _, err := p.runHook(ctx, in, workspace); !secretsapi.Missing(err) {
			logError("run the "+event+" hook", err)
		}
	}
}

func (p *plugin) toldSpaces(ctx context.Context, r Record) []string {
	switch {
	case r.Workspace != "":
		return []string{r.Workspace}
	case r.Mode != modeChange:
		return nil
	case len(r.spaces) > 0:
		return r.spaces
	}
	ctx, cancel := context.WithTimeout(ctx, liveWait)
	defer cancel()
	list, err := p.h.ListWorkspaces(ctx)
	logError("list the workspaces", err)
	out := make([]string, 0, len(list))
	for _, w := range list {
		out = append(out, w.ID)
	}
	return out
}

func (r Record) event() (event, topic string) {
	switch {
	case r.Mode == modeChange:
		return secretsapi.HookChanged, secretsapi.TopicChanged
	case r.Mode == modeLeak:
		return secretsapi.HookLeakSeen, secretsapi.TopicLeak
	case r.Decision == decisionAllowed:
		return secretsapi.HookUsed, secretsapi.TopicUsed
	}
	return secretsapi.HookDenied, secretsapi.TopicDenied
}
