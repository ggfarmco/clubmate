package secretsapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/secretmask"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

const (
	CallerSession  = "session"
	CallerTerminal = "terminal"
	CallerTest     = "test"

	TopicReady   = "secrets.ready"
	TopicChanged = "secrets.changed"
	TopicUsed    = "secrets.used"
	TopicDenied  = "secrets.denied"
	TopicLeak    = "secrets.leak"

	HookRequested = "secret-requested"
	HookUsed      = "secret-used"
	HookDenied    = "secret-denied"
	HookLeakSeen  = "secret-leak-seen"
	HookChanged   = "secret-changed"

	TopicAnswer = "agents.secret-answer"

	AnswerOnce    = "once"
	AnswerSession = "session"
	AnswerDeny    = "deny"
	AnswerGone    = "gone"

	JobCron    = "cron:"
	JobTrigger = "trigger:"
	JobGraph   = "graph:"
	JobNight   = "night"
	JobTest    = "test"

	SurfaceTranscript = "transcript"
	SurfaceMessage    = "message"
	SurfaceHub        = "hub"

	VoiceKey = "ELEVENLABS_API_KEY"

	tokenWait = 2 * time.Second

	codeNotFound = -32004
)

var errNoToken = errors.New("the secrets plugin gave no caller token")

type Runner interface {
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
}

type TokenArgs struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Session    string `json:"session,omitempty"`
	Unattended bool   `json:"unattended,omitempty"`
}

type Token struct {
	Token string `json:"token"`
	URL   string `json:"url,omitempty"`
}

type EndArgs struct {
	ID string `json:"id"`
}

type AskArgs struct {
	Session string `json:"session"`
	Request string `json:"request"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Waiting bool   `json:"waiting"`
	Once    bool   `json:"once"`
}

type AskReply struct {
	Opened     bool   `json:"opened,omitempty"`
	Unattended bool   `json:"unattended,omitempty"`
	Answer     string `json:"answer,omitempty"`
}

type Answer struct {
	Session string `json:"session"`
	Request string `json:"request"`
	Answer  string `json:"answer"`
	Device  string `json:"device,omitempty"`
}

type Lineage struct {
	Workspace string   `json:"workspace"`
	Chain     []string `json:"chain"`
	Job       string   `json:"job,omitempty"`
	Sandboxed bool     `json:"sandboxed,omitempty"`

	Titles map[string]string `json:"titles,omitempty"`
}

type SessionEnv struct {
	Drop []string          `json:"drop"`
	Set  map[string]string `json:"set"`
	Dir  string            `json:"dir"`
}

type EnvNamesArgs struct {
	Kept []KeptNames `json:"kept,omitempty"`
}

type KeptNames struct {
	Agent string   `json:"agent"`
	Names []string `json:"names"`
}

type EnvNames struct {
	Names []string `json:"names"`
}

type FetchArgs struct {
	Name string `json:"name"`
}

type Fetched struct {
	Value  string `json:"value"`
	Stored bool   `json:"stored"`
}

type VoiceSave struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

type RequestOpen struct {
	Request string `json:"request"`
}

type RequestOpened struct {
	Gone string `json:"gone,omitempty"`
}

type Changed struct {
	Values    int    `json:"values"`
	Workspace string `json:"workspace,omitempty"`
	Secret    string `json:"secret,omitempty"`
	Decision  string `json:"decision,omitempty"`
}

type Noted struct {
	Workspace string `json:"workspace,omitempty"`
	Session   string `json:"session,omitempty"`
	Secret    string `json:"secret,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Decision  string `json:"decision,omitempty"`
}

type HookRun struct {
	Event     string   `json:"event"`
	Workspace string   `json:"workspace"`
	Input     string   `json:"input"`
	DropEnv   []string `json:"dropEnv"`
}

type HookRan struct {
	Ran    bool   `json:"ran"`
	Output string `json:"output,omitempty"`
	Failed string `json:"failed,omitempty"`
	Hash   string `json:"hash,omitempty"`
}

type MaskValues struct {
	Values []secretmask.Value `json:"values"`
	Partly bool               `json:"partly,omitempty"`
}

type MaskText struct {
	Text   string   `json:"text"`
	Names  []string `json:"names,omitempty"`
	Values int      `json:"values,omitempty"`
}

type MaskFile struct {
	Bytes   int64    `json:"bytes"`
	Names   []string `json:"names,omitempty"`
	Skipped bool     `json:"skipped,omitempty"`
}

type LeakArgs struct {
	Workspace string   `json:"workspace"`
	Session   string   `json:"session"`
	Title     string   `json:"title"`
	Surface   string   `json:"surface"`
	Names     []string `json:"names"`
}

func ForHooks(payload json.RawMessage) bool {
	var ch Changed
	return json.Unmarshal(payload, &ch) == nil && ch.Workspace != ""
}

func Down(err error) bool {
	rpcErr, ok := errors.AsType[*jsonrpc2.Error](err)
	if !ok {
		return false
	}
	reason := contract.ReasonIn(rpcErr.Data)
	return rpcErr.Code == contract.CodePluginUnavailable && reason != contract.ReasonUnknown || rpcErr.Code == codeNotFound && reason != contract.ReasonStale
}

func Missing(err error) bool {
	rpcErr, ok := errors.AsType[*jsonrpc2.Error](err)
	return ok && rpcErr.Code == codeNotFound && contract.ReasonIn(rpcErr.Data) != contract.ReasonStale
}

func Keeps(patterns []string, name string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool {
		start, any := strings.CutSuffix(p, "*")
		return p == name || any && strings.HasPrefix(name, start)
	})
}

func SessionToken(session string) TokenArgs {
	return TokenArgs{Kind: CallerSession, ID: session, Session: session}
}

func Env(ctx context.Context, r Runner, workspace string, args TokenArgs) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, tokenWait)
	defer cancel()
	var t Token
	if err := r.RunCommand(ctx, cmdid.SecretsCallerToken, workspace, args, &t); err != nil {
		return nil, err
	}
	if t.Token == "" {
		return nil, errNoToken
	}
	env := map[string]string{contract.SecretsCallerEnv: t.Token}
	if t.URL != "" {
		env[contract.SecretsURLEnv] = t.URL
	}
	return env, nil
}

func End(ctx context.Context, r Runner, workspace, id string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tokenWait)
	defer cancel()
	return r.RunCommand(ctx, cmdid.SecretsCallerEnd, workspace, EndArgs{ID: id}, nil)
}
