package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/roles"
)

const (
	quickModel  = "gpt-6-luna"
	quickEffort = "low"

	leaveTime = 10 * time.Second
)

var errNoTexts = errors.New("this process of Codex writes no short texts")

// RoleModel leaves the review and the main role to the model that the user has in Codex.
func (Agent) RoleModel(role roles.Role) (string, string) {
	switch {
	case role.Short():
		return quickModel, quickEffort
	case role == roles.Voice:
		return quickModel, ""
	}
	return "", ""
}

// Texts asks the App Server that belongs to no session, on both routes.
func (Agent) Texts(in agent.TextParts) harness.TextRunner { return onService{in.Serve} }

type onService struct {
	serve func(ctx context.Context, do func(ctx context.Context, c harness.Conn) error) error
}

func (o onService) use(ctx context.Context, do func(ctx context.Context, r harness.TextRunner) error) error {
	return o.serve(ctx, func(ctx context.Context, c harness.Conn) error {
		r, ok := c.(harness.TextRunner)
		if !ok {
			return errNoTexts
		}
		return do(ctx, r)
	})
}

func (o onService) Text(ctx context.Context, in harness.TextInput) (string, error) {
	var text string
	err := o.use(ctx, func(ctx context.Context, r harness.TextRunner) (err error) {
		text, err = r.Text(ctx, in)
		return err
	})
	return text, err
}

func (o onService) Warm(ctx context.Context, in harness.TextInput) error {
	return o.use(ctx, func(ctx context.Context, r harness.TextRunner) error { return r.Warm(ctx, in) })
}

// shortTexts are the threads for short texts. The mutex of the server guards them.
type shortTexts struct {
	// open has each such thread until Codex let go of it, so that none of its events reaches the journal.
	open map[string]*textThread
}

// textThread serves one text. A second one would carry the first in its context.
type textThread struct {
	id     string
	effort string
	turn   string
	text   string
	end    chan turn
}

// textThreadParams open a thread with no tools, no files and no instructions of the user. Codex wants both instructions named, also when they are empty.
type textThreadParams struct {
	access
	Ephemeral             bool           `json:"ephemeral"`
	Isolated              bool           `json:"isolatedDynamicTools"`
	Tools                 []string       `json:"dynamicTools"`
	Environments          []string       `json:"environments"`
	Cwd                   string         `json:"cwd"`
	Model                 string         `json:"model,omitempty"`
	BaseInstructions      string         `json:"baseInstructions"`
	DeveloperInstructions string         `json:"developerInstructions"`
	Config                map[string]any `json:"config"`
}

func (c *server) Warm(ctx context.Context, in harness.TextInput) error { return c.spares.Warm(ctx, in) }

func (c *server) Text(ctx context.Context, in harness.TextInput) (string, error) {
	return c.spares.Use(ctx, in, func(t *textThread) (string, error) { return c.write(ctx, t, in.Input) })
}

func (c *server) write(ctx context.Context, t *textThread, text string) (string, error) {
	var res struct {
		Turn turn `json:"turn"`
	}
	params := turnStartParams{ThreadID: t.id, Input: []userInput{{Type: "text", Text: text}}, Effort: t.effort, Summary: "none"}
	if err := c.rpc.Call(ctx, methodTurnStart, params, &res); err != nil {
		return "", fmt.Errorf("%s: %w", methodTurnStart, err)
	}
	c.mu.Lock()
	t.turn = res.Turn.ID
	c.mu.Unlock()
	select {
	case ended := <-t.end:
		return c.textOf(t, ended)
	case <-ctx.Done():
		return "", ctx.Err()
	case <-c.rpc.Done():
		return "", acp.ErrClosed
	}
}

func (c *server) textOf(t *textThread, ended turn) (string, error) {
	c.mu.Lock()
	text := strings.TrimSpace(t.text)
	t.turn = ""
	c.mu.Unlock()
	switch {
	case ended.Status == turnFailed:
		return "", turnFailure(ended.Error)
	case ended.Status != turnCompleted || text == "":
		return "", fmt.Errorf("codex ended a short text with the status %q and no text", ended.Status)
	}
	return text, nil
}

func (c *server) openText(ctx context.Context, in harness.TextInput) (*textThread, error) {
	if err := c.signedIn(ctx); err != nil {
		return nil, err
	}
	models, _ := c.modelList(ctx)
	name, level := textModel(models, in.Model, in.Effort)
	params := textThreadParams{
		access:    access{ApprovalPolicy: askNever, Sandbox: sandboxNames[policyReadOnly]},
		Ephemeral: true, Isolated: true, Tools: []string{}, Environments: []string{},
		Cwd: c.cold.dir, Model: name, BaseInstructions: in.System, Config: map[string]any{"web_search": "disabled"},
	}
	var res openResult
	if err := c.rpc.Call(ctx, methodThreadStart, params, &res); err != nil {
		return nil, fmt.Errorf("%s: %w", methodThreadStart, err)
	}
	if res.Thread.ID == "" {
		return nil, fmt.Errorf("%s: no thread in the answer", methodThreadStart)
	}
	t := &textThread{id: res.Thread.ID, effort: level, end: make(chan turn, 1)}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.short.open == nil {
		c.short.open = map[string]*textThread{}
	}
	c.short.open[t.id] = t
	return t, nil
}

// textModel takes the default of the account when it does not have the wanted model.
func textModel(models []model, want, level string) (string, string) {
	if _, ok := findModel(models, want); !ok {
		if i := slices.IndexFunc(models, func(m model) bool { return m.Default }); i >= 0 {
			want = models[i].ID
		}
	}
	return want, effortFor(models, want, level)
}

// leaveText stops what still runs. The events of the thread stay out of the journal until Codex has let go of it.
func (c *server) leaveText(t *textThread) {
	ctx, cancel := context.WithTimeout(pluginsdk.Own("close the thread of a short text"), leaveTime)
	defer cancel()
	c.mu.Lock()
	running := t.turn
	c.mu.Unlock()
	if running != "" {
		// The turn can have ended just now.
		_ = c.rpc.Call(ctx, methodTurnInterrupt, turnRef{ThreadID: t.id, TurnID: running}, nil)
	}
	if err := c.leave(ctx, t.id); err != nil && !errors.Is(err, acp.ErrClosed) {
		fmt.Fprintln(os.Stderr, "agents: codex: close the thread of a short text:", err)
		return
	}
	c.mu.Lock()
	delete(c.short.open, t.id)
	c.mu.Unlock()
}

// textNote takes the events of the threads for short texts.
func (c *server) textNote(method string, params json.RawMessage) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.short.open) == 0 {
		return false
	}
	var n notification
	if json.Unmarshal(params, &n) != nil {
		return false
	}
	t := c.short.open[n.ThreadID]
	if t == nil {
		return false
	}
	switch method {
	case "turn/started":
		t.turn = n.Turn.ID
	case noteItemEnd:
		var it item
		if json.Unmarshal(n.Item, &it) == nil && it.Type == "agentMessage" {
			t.text = it.Text
		}
	case "turn/completed":
		select {
		case t.end <- n.Turn:
		default:
		}
	}
	return true
}
