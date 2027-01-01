package codex

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/harness"
)

const (
	interruptLimit = 30 * time.Second
	// toolsLimit is how long a prompt waits for the tools of Clubmate. Without them the model says that they do not exist.
	toolsLimit = 15 * time.Second
)

var (
	errTurnRuns = errors.New("codex: a turn of this thread already runs")
	errNoTurn   = errors.New("codex: no turn of this thread runs")
	errLost     = errors.New("codex: the process went away in the turn")
	errStopped  = errors.New("codex: stopped before the prompt went out")
)

// run is a turn that a prompt waits for.
type run struct {
	id string
	// started closes when the id is known.
	started  chan struct{}
	end      chan turn
	answered func()
	// breach is why Clubmate stopped the turn itself.
	breach error
	// stop is there while the prompt waits for the tools of Clubmate. It closes when the user stops the turn.
	stop chan struct{}
}

func (r *run) named(id string) {
	if r.id == "" && id != "" {
		r.id = id
		close(r.started)
	}
}

func (c *server) Prompt(ctx context.Context, id string, p harness.Prompt) (harness.Ended, error) {
	c.mu.Lock()
	t := c.threads[id]
	if t == nil {
		c.mu.Unlock()
		return harness.Ended{}, unknownThread(id)
	}
	c.mu.Unlock()
	if asksCompaction(p.Blocks) {
		return c.turn(ctx, t, "", p.Answered, methodThreadCompact, threadRef{ThreadID: id})
	}
	answered := sync.OnceFunc(func() {
		if p.Answered != nil {
			p.Answered()
		}
	})
	defer c.forgetQuestions(id)
	ended, err := c.turn(ctx, t, p.ID, answered, methodTurnStart, c.turnParams(t, p.ID, inputOf(p.Blocks)))
	for err == nil && ended.StopReason == harness.StopEndTurn {
		answers, stopped := c.answersOf(ctx, id)
		if c.ctx.Err() != nil {
			// The process went away with a question open, so the work is not done.
			return harness.Ended{End: harness.TurnInterrupted}, errLost
		}
		if stopped {
			ended.StopReason = harness.StopCancelled
		}
		if len(answers) == 0 {
			break
		}
		if ended, err = c.turn(ctx, t, "", answered, methodTurnStart, c.turnParams(t, "", answers)); ended.End == harness.TurnNotSent {
			// The prompt itself went out before.
			ended.End = harness.TurnInterrupted
		}
		if errors.Is(err, errStopped) {
			ended, err = harness.Ended{StopReason: harness.StopCancelled}, nil
		}
	}
	if err == nil {
		answered()
	}
	return ended, err
}

// turnParams takes the settings of now: the user can change them while a question waits.
func (c *server) turnParams(t *thread, prompt string, input []userInput) turnStartParams {
	c.mu.Lock()
	defer c.mu.Unlock()
	return turnStartParams{access: t.mode.access(t.roots), ThreadID: t.id, ClientID: prompt, Input: input, Model: t.model, Effort: t.effort, Summary: "auto"}
}

func (c *server) Compact(ctx context.Context, id string) error {
	c.mu.Lock()
	t := c.threads[id]
	c.mu.Unlock()
	if t == nil {
		return unknownThread(id)
	}
	_, err := c.turn(ctx, t, "", nil, methodThreadCompact, threadRef{ThreadID: id})
	return err
}

// turn starts a turn and waits for its end.
func (c *server) turn(ctx context.Context, t *thread, prompt string, answered func(), method string, params any) (harness.Ended, error) {
	r := &run{started: make(chan struct{}), end: make(chan turn, 1), answered: answered, stop: make(chan struct{})}
	c.mu.Lock()
	if t.run != nil {
		c.mu.Unlock()
		return harness.Ended{}, errTurnRuns
	}
	t.run = r
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		t.run = nil
		c.mu.Unlock()
	}()
	if err := c.toolsReady(ctx, t.id, r); err != nil {
		return harness.Ended{End: harness.TurnNotSent}, err
	}
	var res struct {
		Turn turn `json:"turn"`
	}
	err := c.rpc.Call(ctx, method, params, &res)
	switch {
	case errors.Is(err, acp.ErrNotSent):
		return harness.Ended{End: harness.TurnNotSent}, err
	case errors.Is(err, acp.ErrClosed):
		return c.afterBreak(ctx, t.id, prompt, r)
	case err != nil && ctx.Err() != nil:
		return harness.Ended{End: harness.TurnUnknown}, err
	case err != nil:
		return harness.Ended{}, err
	}
	c.mu.Lock()
	r.named(res.Turn.ID)
	c.mu.Unlock()
	select {
	case ended := <-r.end:
		return c.endOf(r, ended)
	case <-ctx.Done():
		return harness.Ended{End: harness.TurnUnknown}, ctx.Err()
	case <-c.rpc.Done():
	}
	select {
	case ended := <-r.end:
		return c.endOf(r, ended)
	default:
		return c.afterBreak(ctx, t.id, prompt, r)
	}
}

// toolsNote follows the start of Clubmate's own MCP server: a thread opens before its servers run.
func (c *server) toolsNote(n notification) {
	if n.Name != clubmateServer {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ready := c.waking[n.ThreadID]
	switch starts := n.word() == statusStarting; {
	case starts && ready == nil:
		c.waking[n.ThreadID] = make(chan struct{})
	case !starts && ready != nil:
		close(ready)
		delete(c.waking, n.ThreadID)
	}
}

// toolsReady waits for the tools of Clubmate. The turn goes also without them, after the limit.
func (c *server) toolsReady(ctx context.Context, thread string, r *run) error {
	c.mu.Lock()
	ready := c.waking[thread]
	c.mu.Unlock()
	if ready != nil {
		select {
		case <-ready:
		case <-time.After(toolsLimit):
		case <-r.stop:
		case <-c.rpc.Done():
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-r.stop:
		return errStopped
	default:
		r.stop = nil
		return nil
	}
}

// stopEarly stops a prompt that did not go out yet.
func (c *server) stopEarly(thread string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.threads[thread]
	if t == nil || t.run == nil || t.run.stop == nil {
		return false
	}
	select {
	case <-t.run.stop:
	default:
		close(t.run.stop)
	}
	return true
}

// afterBreak asks the thread on the disk what became of a prompt. Whoever sent the prompt decides what to do with it.
func (c *server) afterBreak(ctx context.Context, thread, prompt string, r *run) (harness.Ended, error) {
	c.mu.Lock()
	id := r.id
	c.mu.Unlock()
	turns, err := c.cold.lastTurns(ctx, thread)
	if isMissing(err) {
		turns, err = nil, nil
	}
	if err != nil {
		return harness.Ended{End: harness.TurnUnknown}, errors.Join(errLost, err)
	}
	return outcomeOf(turns, prompt, id)
}

// HasPrompt asks a process that does not have the thread open.
func (c *server) HasPrompt(ctx context.Context, thread, prompt string) (bool, error) {
	var res turnsList
	if err := c.rpc.Call(ctx, methodThreadTurns, turnsListParams{ThreadID: thread, Limit: turnsRead, ItemsView: "full"}, &res); err != nil {
		return false, err
	}
	return slices.ContainsFunc(res.Data, func(t turn) bool { return t.has(prompt) }), nil
}

func (t turn) has(prompt string) bool {
	return prompt != "" && slices.ContainsFunc(t.Items, func(i turnItem) bool { return i.ClientID == prompt })
}

// PromptLost says that Codex has no such thread. It writes one only with the first prompt.
func (Agent) PromptLost(err error) bool { return isMissing(err) }

// outcomeOf finds the prompt by its own id or by its turn.
func outcomeOf(turns []turn, prompt, id string) (harness.Ended, error) {
	for _, t := range turns {
		if has := id != "" && t.ID == id || t.has(prompt); !has {
			continue
		}
		if t.Status == turnCompleted || t.Status == turnFailed {
			return endOf(t)
		}
		return harness.Ended{End: harness.TurnInterrupted}, errLost
	}
	if id == "" && prompt != "" {
		return harness.Ended{End: harness.TurnNotSent}, errLost
	}
	return harness.Ended{End: harness.TurnUnknown}, errLost
}

func (c *server) endOf(r *run, t turn) (harness.Ended, error) {
	c.mu.Lock()
	breach := r.breach
	c.mu.Unlock()
	if breach != nil {
		return harness.Ended{}, breach
	}
	return endOf(t)
}

func endOf(t turn) (harness.Ended, error) {
	switch t.Status {
	case turnInterrupted:
		return harness.Ended{StopReason: harness.StopCancelled}, nil
	case turnFailed:
		return harness.Ended{}, turnFailure(t.Error)
	}
	return harness.Ended{StopReason: harness.StopEndTurn}, nil
}

// turnFailure keeps the words of Codex: the plugin finds a used-up limit and a missing sign-in in them.
func turnFailure(e *turnError) error {
	if e == nil {
		return &harness.Error{Code: harness.CodeInternal, Message: "Codex ended the turn with an error"}
	}
	if signedOut(e.CodexErrorInfo) {
		return signedOutError()
	}
	data, _ := json.Marshal(e)
	return &harness.Error{Code: harness.CodeInternal, Message: e.Message, Data: data}
}

func signedOut(info json.RawMessage) bool {
	var word string
	if json.Unmarshal(info, &word) == nil {
		return word == "unauthorized"
	}
	var kinds map[string]struct {
		Status int `json:"httpStatusCode"`
	}
	_ = json.Unmarshal(info, &kinds)
	for _, k := range kinds {
		if k.Status == 401 {
			return true
		}
	}
	return false
}

func (c *server) turnStarted(thread, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.active[thread] = id
	if t := c.threads[thread]; t != nil && t.run != nil {
		t.run.named(id)
	}
}

func (c *server) turnEnded(thread string, ended turn) {
	c.mu.Lock()
	if c.active[thread] == ended.ID {
		delete(c.active, thread)
	}
	var r *run
	if t := c.threads[thread]; t != nil && t.run != nil && (t.run.id == "" || t.run.id == ended.ID) {
		r = t.run
		r.named(ended.ID)
	}
	goesOn := ended.Status == turnCompleted && c.later[thread].waits()
	c.mu.Unlock()
	if r == nil {
		c.forgetQuestions(thread)
		return
	}
	if r.answered != nil && !goesOn {
		r.answered()
	}
	select {
	case r.end <- ended:
	default:
	}
}

// activeTurn waits for the id of a turn that just starts.
func (c *server) activeTurn(ctx context.Context, thread string) (string, error) {
	c.mu.Lock()
	id := c.active[thread]
	var r *run
	if t := c.threads[thread]; t != nil {
		r = t.run
	}
	c.mu.Unlock()
	if id != "" {
		return id, nil
	}
	if r == nil {
		return "", errNoTurn
	}
	select {
	case <-r.started:
		c.mu.Lock()
		defer c.mu.Unlock()
		return r.id, nil
	case <-c.rpc.Done():
		return "", acp.ErrClosed
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (c *server) Steer(ctx context.Context, thread string, p harness.Prompt) (harness.SteerEnd, error) {
	id, err := c.activeTurn(ctx, thread)
	if err != nil {
		// Nothing went out.
		return harness.SteerRefused, err
	}
	err = c.rpc.Call(ctx, methodTurnSteer, turnSteerParams{ThreadID: thread, ClientID: p.ID, Input: inputOf(p.Blocks), Expected: id}, nil)
	var refused *harness.Error
	switch {
	case err == nil:
		return harness.SteerSent, nil
	case errors.As(err, &refused), errors.Is(err, acp.ErrNotSent):
		return harness.SteerRefused, err
	}
	return harness.SteerUnknown, err
}

func (c *server) Cancel(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, interruptLimit)
	defer cancel()
	thread := threadOf(name)
	c.dropQuestions(thread)
	if c.stopEarly(thread) {
		return nil
	}
	id, err := c.activeTurn(ctx, thread)
	if errors.Is(err, errNoTurn) {
		return nil
	}
	if err != nil {
		return err
	}
	err = c.rpc.Call(ctx, methodTurnInterrupt, turnRef{ThreadID: thread, TurnID: id}, nil)
	var refused *harness.Error
	if errors.As(err, &refused) && strings.Contains(refused.Message, "no active turn") {
		return nil
	}
	return err
}
