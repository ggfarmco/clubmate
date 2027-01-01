package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"clubmate/plugins/agents/harness"
)

const (
	codeRefused   = -32600
	writerWait    = 500 * time.Millisecond
	writerWaitMax = 4 * time.Second
)

const activeWriterText = "This Codex session is in use by another Codex client (the Codex app, the CLI or an IDE extension). Close the session there or quit that client, then try again."

var (
	activeWriter  = regexp.MustCompile(`already has an active writer`)
	missingThread = regexp.MustCompile(`no rollout found|thread not loaded|thread not found`)
)

// thread is the open thread of a session. The mutex of the server guards it.
type thread struct {
	id     string
	model  string
	effort string
	mode   mode
	// collab is the collaboration mode, empty for the default.
	collab string
	// alone keeps the mode of a session that nobody watches.
	alone bool
	roots []string
	run   *run
}

func (c *server) Open(ctx context.Context, in harness.OpenInput) (harness.Opened, error) {
	start, _ := in.Start.(Start)
	if err := c.signedIn(ctx); err != nil {
		return harness.Opened{}, err
	}
	t := &thread{mode: defaultMode(), roots: rootsOf(in), alone: start.Alone}
	if t.alone {
		t.mode = aloneMode
	}
	trust := c.trustHook(ctx, in.Cwd, start.Alone)
	params := openParams{Cwd: in.Cwd, Config: threadConfig(in, c.env, start.Alone), DeveloperInstructions: c.instructions(ctx, in.Cwd, start.SystemText)}
	if trust != nil {
		params.Config[hookStateKey] = trust
	}
	method := methodThreadStart
	switch {
	case in.Resume != "":
		// The thread keeps its own mode, model and effort.
		method, params.ThreadID, params.ExcludeTurns = methodThreadResume, in.Resume, true
	case in.Fork != "":
		method, params.ThreadID, params.ExcludeTurns = methodThreadFork, in.Fork, true
		c.branchOf(in.Fork, t, &params)
	default:
		params.access = t.mode.opens()
	}
	res, err := c.openThread(ctx, method, params)
	if err != nil {
		return harness.Opened{}, openError(method, err)
	}
	if res.Thread.ID == "" {
		return harness.Opened{}, fmt.Errorf("%s: no thread in the answer", method)
	}
	t.id, t.model, t.effort = res.Thread.ID, res.Model, cmp.Or(res.ReasoningEffort, t.effort)
	if params.ApprovalPolicy == nil && !t.alone {
		t.mode = modeOf(res)
	}
	settings := settingsParams{access: t.mode.access(t.roots), ThreadID: t.id}
	if in.Resume != "" {
		t.collab = res.Collaboration.Mode
	}
	leaves := t.alone && t.collab == collaboratePlan
	if leaves {
		t.collab = collaborateDefault
	}
	if in.Fork != "" || leaves {
		// The answer to a fork does not say its mode, so Clubmate sets it.
		settings.Collaboration = t.collaboration()
	}
	if err := c.rpc.Call(ctx, methodThreadSet, settings, nil); err != nil {
		return harness.Opened{}, errors.Join(fmt.Errorf("%s: %w", methodThreadSet, err), c.leave(ctx, t.id))
	}
	c.mu.Lock()
	c.threads[t.id] = t
	c.mu.Unlock()
	models, _ := c.modelList(ctx)
	opened := harness.Opened{SessionID: t.id, Modes: modeState(t.mode.ID, t.alone), ConfigOptions: t.options(models)}
	if opened.Record, err = json.Marshal(opened); err != nil {
		return harness.Opened{}, err
	}
	return opened, nil
}

// openThread waits a little for the last process of the session, which holds the thread until it is gone.
func (c *server) openThread(ctx context.Context, method string, params openParams) (openResult, error) {
	for wait := writerWait; ; wait *= 2 {
		var res openResult
		err := c.rpc.Call(ctx, method, params, &res)
		if err == nil || !isRefused(err, activeWriter) || wait > writerWaitMax {
			return res, err
		}
		select {
		case <-ctx.Done():
			return res, err
		case <-time.After(wait):
		}
	}
}

// branchOf gives a branch the settings of its thread. Codex would take those of the user's config.
func (c *server) branchOf(source string, t *thread, params *openParams) {
	c.mu.Lock()
	defer c.mu.Unlock()
	from := c.threads[source]
	if from == nil {
		return
	}
	t.effort, t.collab = from.effort, from.collab
	if !t.alone {
		t.mode = from.mode
	}
	params.Model, params.access = from.model, t.mode.opens()
	if from.effort != "" {
		params.Config["model_reasoning_effort"] = from.effort
	}
}

func defaultMode() mode {
	m, _ := modeByID(modeAuto)
	return m
}

func openError(method string, err error) error {
	if isRefused(err, activeWriter) {
		return &harness.Error{Code: codeRefused, Message: activeWriterText}
	}
	return fmt.Errorf("%s: %w", method, err)
}

func rootsOf(in harness.OpenInput) []string {
	var out []string
	for _, dir := range slices.Concat(in.Dirs, in.GitDirs) {
		if dir != "" && !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	return out
}

type mcpServer struct {
	Command  string            `json:"command"`
	Args     []string          `json:"args"`
	Env      map[string]string `json:"env"`
	Approval string            `json:"default_tools_approval_mode,omitempty"`
}

// threadConfig is what a thread adds to the config of the user. A key with dots changes only that part.
// The writable folders are not here: with that key Codex opens a read-only thread again with the right to write.
// A session that nobody watches asks nothing: no question of the model, and no request before a tool of Clubmate, which checks the rights itself. Each other session sends the request to Clubmate, whose rules read it.
func threadConfig(in harness.OpenInput, env map[string]string, alone bool) map[string]any {
	config := map[string]any{
		"features.default_mode_request_user_input": !alone,
		// Codex warns about the feature above at the start of each thread, and the user did not turn it on.
		"suppress_unstable_features_warning": true,
		"projects":                           map[string]any{in.Cwd: map[string]string{"trust_level": "trusted"}},
	}
	for name, value := range env {
		config["shell_environment_policy.set."+name] = value
	}
	for _, s := range in.MCP {
		vars := map[string]string{}
		for _, v := range s.Env {
			vars[v.Name] = v.Value
		}
		server := mcpServer{Command: s.Command, Args: s.Args, Env: vars}
		if alone && s.Name == clubmateServer {
			server.Approval = "approve"
		}
		config["mcp_servers."+s.Name] = server
	}
	return config
}

// instructions puts Clubmate's text after the user's own developer_instructions, which it would replace.
func (c *server) instructions(ctx context.Context, cwd, text string) string {
	if text == "" {
		return ""
	}
	var res struct {
		Config struct {
			DeveloperInstructions string `json:"developer_instructions"`
		} `json:"config"`
	}
	if err := c.rpc.Call(ctx, methodConfigRead, map[string]string{"cwd": cwd}, &res); err != nil || res.Config.DeveloperInstructions == "" {
		return text
	}
	return res.Config.DeveloperInstructions + "\n\n" + text
}

func (c *server) Set(ctx context.Context, id string, o harness.Option) ([]harness.ConfigOption, error) {
	// With no list the session still has the model that it runs on.
	models, _ := c.modelList(ctx)
	c.mu.Lock()
	t := c.threads[id]
	if t == nil {
		c.mu.Unlock()
		return nil, unknownThread(id)
	}
	next := *t
	c.mu.Unlock()
	params := settingsParams{ThreadID: id}
	switch {
	case o.Config == nil:
		m, ok := modeByID(o.Value)
		if !ok || next.alone && o.Value != next.mode.ID {
			return nil, fmt.Errorf("codex has no permission mode %q for this session", o.Value)
		}
		if next.alone {
			m = next.mode
		}
		next.mode = m
		params.access = m.access(next.roots)
	case o.Config.ID == optionModel:
		next.model, next.effort = o.Value, effortFor(models, o.Value, next.effort)
		params.Model, params.Effort = next.model, next.effort
	case o.Config.ID == optionEffort:
		next.effort = o.Value
		params.Effort = o.Value
	case o.Config.ID == optionCollaboration && !next.alone && (o.Value == collaborateDefault || o.Value == collaboratePlan):
		next.collab = o.Value
		params.Collaboration = next.collaboration()
	default:
		return nil, fmt.Errorf("codex has no option %q", o.Config.ID)
	}
	if err := c.rpc.Call(ctx, methodThreadSet, params, nil); err != nil {
		return nil, fmt.Errorf("%s: %w", methodThreadSet, err)
	}
	c.mu.Lock()
	t.mode, t.model, t.effort, t.collab = next.mode, next.model, next.effort, next.collab
	c.mu.Unlock()
	if o.Config == nil {
		return nil, nil
	}
	return next.options(models), nil
}

func (c *server) Close(ctx context.Context, id string, forget bool) error {
	c.mu.Lock()
	delete(c.threads, id)
	c.mu.Unlock()
	err := c.leave(ctx, id)
	if forget {
		err = errors.Join(err, known(c.rpc.Call(ctx, methodThreadDelete, threadRef{ThreadID: id}, nil)))
	}
	return err
}

func (c *server) leave(ctx context.Context, id string) error {
	return known(c.rpc.Call(ctx, methodThreadLeave, threadRef{ThreadID: id}, nil))
}

// known drops the refusal of a thread that is not there: Codex writes one only with its first prompt.
func known(err error) error {
	if isMissing(err) {
		return nil
	}
	return err
}

// isMissing reads the data too: codex-acp puts the words of Codex there.
func isMissing(err error) bool {
	var refused *harness.Error
	return errors.As(err, &refused) && (missingThread.MatchString(refused.Message) || missingThread.Match(refused.Data))
}

func isRefused(err error, why *regexp.Regexp) bool {
	var refused *harness.Error
	return errors.As(err, &refused) && why.MatchString(refused.Message)
}

func unknownThread(id string) error {
	return fmt.Errorf("codex: the thread %s is not open", id)
}
