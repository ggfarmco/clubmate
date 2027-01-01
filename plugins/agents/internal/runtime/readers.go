package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"clubmate/plugins/agents/harness"
)

const (
	readerQuiet = 10 * time.Minute
	readerTurns = 4
	copyMode    = "default"
	copyOpen    = time.Minute
	copyClose   = 10 * time.Second
	stopLimit   = 5 * time.Second
	stopAgain   = 500 * time.Millisecond
)

var (
	// ErrCopyClosed says that the process of the copy went away, so the copy has to be opened again.
	ErrCopyClosed = errors.New("the copy of the session is not open")
	// ErrCopyStuck says that the copy did not end its last answer and did not let go of it either.
	ErrCopyStuck = errors.New("the agent did not stop the last answer")
	// ErrCopyModel says that no model of today surely holds the history of the author.
	ErrCopyModel = errors.New("the agent no longer offers the model of the author, and no other model surely holds its history")
	// ErrCopyMode says that the agent did not take the mode in which it asks before each change.
	ErrCopyMode = errors.New("the agent did not take the read-only mode")
)

// ReaderKey names one reading process.
type ReaderKey struct {
	Workspace string
	Agent     string
}

// Copy is a read-only branch of a session. It is no session of Clubmate.
type Copy struct {
	Key ReaderKey
	// Source is the thread of the author. Thread is the copy itself, and is empty before its first question.
	Source string
	Thread string
	Cwd    string
	Start  any
	// Past reads what the log of the author says. It runs only when the copy has to be opened.
	Past func(ctx context.Context) (Past, error)
}

// Past is how the author worked last.
type Past struct {
	Model  string
	Effort string
	// Used is the size of the history in tokens, and zero when nobody knows it.
	Used int
}

// OpenedCopy is a copy that can be asked. Model is the name of the model when it is not the one of the author.
type OpenedCopy struct {
	Thread string
	Model  string
}

// ReaderPorts is what the processes of the copies need from the plugin.
type ReaderPorts struct {
	Start func(ctx context.Context, key ReaderKey, ev harness.Events) (ServiceProcess, error)
	// Refuse answers a request for a permission. A copy never gets one.
	Refuse func(options []harness.PermissionOption) harness.PermissionOutcome
	// Meter sees each update of a copy before its receiver.
	Meter func(body json.RawMessage)
	Quota func(agent string, quotas []harness.Quota)
	// Window is the context window of a model in tokens, and zero when nobody knows it.
	Window func(agent, model string) int
}

// Readers runs the copies of sessions that answer questions: one process for each workspace and agent.
type Readers struct {
	ports ReaderPorts
	turns chan struct{}

	mu       sync.Mutex
	services map[ReaderKey]*Service
	copies   map[string]*openCopy
	stopped  bool
}

// openCopy is a copy that a running process holds.
type openCopy struct {
	conn harness.Conn
	key  ReaderKey
	cwd  string
	// model is OpenedCopy.Model.
	model string
	// stuck says that an answer of it may still run, so nobody asks it before it is let go.
	stuck bool
	// one lets one turn run at a time.
	one chan struct{}

	// turns is the one that runs and the one that waits for its end.
	turns []*copyTurn
}

type copyTurn struct {
	on   func(body json.RawMessage)
	stop context.CancelFunc
	// leave ends the wait for the agent. Only a copy that nobody hears any more may leave.
	leave context.CancelFunc
	runs  bool
	done  chan struct{}
}

func NewReaders(ports ReaderPorts) *Readers {
	return &Readers{ports: ports, turns: make(chan struct{}, readerTurns), services: map[ReaderKey]*Service{}, copies: map[string]*openCopy{}}
}

// Warm starts the process and makes no copy.
func (r *Readers) Warm(ctx context.Context, key ReaderKey) error {
	return r.use(ctx, key, func(context.Context, harness.Conn) error { return nil })
}

// Open makes the copy, or goes on with Copy.Thread. It returns the thread before any question.
func (r *Readers) Open(ctx context.Context, c Copy) (OpenedCopy, error) {
	out := OpenedCopy{Thread: c.Thread}
	err := r.use(ctx, c.Key, func(ctx context.Context, conn harness.Conn) error {
		if held := r.held(c.Thread, conn); held != nil {
			if held.cwd == c.Cwd && !r.isStuck(held) {
				out.Model = held.model
				return nil
			}
			// A landing removed the worktree, so the copy goes on in the folder of the workspace. Or it did not stop in time.
			if err := r.Rest(ctx, c.Thread); err != nil {
				return errors.Join(ErrCopyStuck, err)
			}
		}
		made, err := r.openThread(ctx, conn, c)
		if err != nil {
			return err
		}
		out = made
		return nil
	})
	return out, err
}

// openThread opens the thread in the agent and sets it up.
func (r *Readers) openThread(ctx context.Context, conn harness.Conn, c Copy) (OpenedCopy, error) {
	ctx, cancel := context.WithTimeout(ctx, copyOpen)
	defer cancel()
	past, err := c.Past(ctx)
	if err != nil {
		return OpenedCopy{}, err
	}
	in := harness.OpenInput{Resume: c.Thread, Cwd: c.Cwd, MCP: []harness.McpServer{}, Start: c.Start}
	if c.Thread == "" {
		in.Fork = c.Source
	}
	opened, err := conn.Open(ctx, in)
	if err != nil {
		return OpenedCopy{}, cutBy(conn, err)
	}
	model, err := setUp(ctx, conn, opened, past, func(model string) int { return r.ports.Window(c.Key.Agent, model) })
	if err != nil {
		// A new copy that nobody can ask leaves no history.
		return OpenedCopy{}, cutBy(conn, errors.Join(err, letGo(ctx, conn, opened.SessionID, c.Thread == "")))
	}
	r.hold(opened.SessionID, &openCopy{conn: conn, key: c.Key, cwd: c.Cwd, model: model, one: make(chan struct{}, 1)})
	return OpenedCopy{Thread: opened.SessionID, Model: model}, nil
}

// cutBy says apart if the process went away.
func cutBy(conn harness.Conn, err error) error {
	select {
	case <-conn.Done():
		return errors.Join(ErrCopyClosed, err)
	default:
		return err
	}
}

// setUp takes the read-only mode first. Without it no question goes out. It returns the name of a model that stands in for the one of the author.
func setUp(ctx context.Context, conn harness.Conn, opened harness.Opened, past Past, window func(model string) int) (string, error) {
	if _, err := conn.Set(ctx, opened.SessionID, harness.Option{Value: copyMode}); err != nil {
		return "", fmt.Errorf("%w: %w", ErrCopyMode, err)
	}
	options, other := opened.ConfigOptions, ""
	set := func(o harness.ConfigOption, value string) error {
		if value == "" || value == o.Current() || !o.Valid(value) {
			return nil
		}
		next, err := conn.Set(ctx, opened.SessionID, harness.Option{Config: &o, Value: value})
		if next != nil {
			options = next
		}
		return err
	}
	if o, ok := optionOf(options, harness.CategoryModel); ok {
		value, swapped, fits := copyModel(o, past, window)
		if !fits {
			return "", ErrCopyModel
		}
		if err := set(o, value); err != nil {
			return "", err
		}
		if swapped {
			other = modelName(o, value)
		}
	}
	// Each model has its own levels of effort.
	if o, ok := optionOf(options, harness.CategoryThoughtLevel); ok {
		return other, set(o, past.Effort)
	}
	return other, nil
}

func optionOf(options []harness.ConfigOption, category string) (harness.ConfigOption, bool) {
	i := slices.IndexFunc(options, func(o harness.ConfigOption) bool { return o.Category == category })
	if i < 0 {
		return harness.ConfigOption{}, false
	}
	return options[i], true
}

// Ask runs one answer and returns at its end. on gets the updates in order, and none after the return.
func (r *Readers) Ask(ctx context.Context, thread string, blocks []harness.ContentBlock, on func(body json.RawMessage)) (harness.Ended, error) {
	ended := harness.Ended{End: harness.TurnNotSent}
	c := r.held(thread, nil)
	if c == nil {
		return ended, ErrCopyClosed
	}
	err := r.use(ctx, c.key, func(ctx context.Context, conn harness.Conn) error {
		if r.held(thread, conn) != c {
			return ErrCopyClosed
		}
		stopped, stop := context.WithCancel(ctx)
		defer stop()
		heard, leave := context.WithCancel(ctx)
		defer leave()
		turn := &copyTurn{on: on, stop: stop, leave: leave, done: make(chan struct{})}
		r.edit(func() { c.turns = append(c.turns, turn) })
		defer func() {
			r.edit(func() { c.turns = slices.DeleteFunc(c.turns, func(t *copyTurn) bool { return t == turn }) })
			close(turn.done)
		}()
		if !take(stopped, c.one) {
			ended.StopReason = harness.StopCancelled
			return ctx.Err()
		}
		defer func() { <-c.one }()
		r.edit(func() { turn.runs = true })
		if !take(stopped, r.turns) {
			ended.StopReason = harness.StopCancelled
			return ctx.Err()
		}
		defer func() { <-r.turns }()
		var err error
		// The prompt ends with the word of the agent and not with stopped: a turn that only looks over would mix its words into the next one.
		ended, err = conn.Prompt(heard, thread, harness.Prompt{Blocks: blocks})
		if err != nil && heard.Err() != nil && ctx.Err() == nil {
			ended.StopReason, err = harness.StopCancelled, nil
		}
		return err
	})
	return ended, err
}

// take is false when ctx ended first.
func take(ctx context.Context, slots chan struct{}) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// Stop ends the answer that runs and returns when the agent said so. A copy that does not stop is let go.
func (r *Readers) Stop(ctx context.Context, thread string) error {
	c := r.held(thread, nil)
	if c == nil {
		return nil
	}
	var turns []*copyTurn
	r.edit(func() { turns = slices.Clone(c.turns) })
	for _, turn := range turns {
		turn.stop()
	}
	for _, turn := range turns {
		if err := r.endTurn(ctx, thread, c, turn); err != nil {
			return err
		}
	}
	return nil
}

// endTurn asks the agent to stop until it does.
func (r *Readers) endTurn(ctx context.Context, thread string, c *openCopy, turn *copyTurn) error {
	limit := time.NewTimer(stopLimit)
	defer limit.Stop()
	again := time.NewTicker(stopAgain)
	defer again.Stop()
	for {
		// A cancel that came before the prompt is lost, so it goes out again.
		if err := c.conn.Cancel(ctx, thread); err != nil {
			return err
		}
		select {
		case <-turn.done:
			return nil
		case <-c.conn.Done():
			return nil
		case <-again.C:
		case <-limit.C:
			r.edit(func() { c.stuck = true })
			err := r.Rest(ctx, thread)
			// Nobody hears this copy any more: it is closed, or the next question closes it first.
			turn.leave()
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Rest lets go of a copy and keeps its history.
func (r *Readers) Rest(ctx context.Context, thread string) error {
	c := r.held(thread, nil)
	if c == nil {
		return nil
	}
	if err := letGo(ctx, c.conn, thread, false); err != nil {
		return err
	}
	r.drop(thread, c)
	return nil
}

// Forget also deletes the history. A copy that is gone already is no fault.
func (r *Readers) Forget(ctx context.Context, key ReaderKey, thread string) error {
	return r.use(ctx, key, func(ctx context.Context, conn harness.Conn) error {
		if err := letGo(ctx, conn, thread, true); err != nil && !errors.Is(err, harness.ErrNoSession) {
			return err
		}
		if c := r.held(thread, conn); c != nil {
			r.drop(thread, c)
		}
		return nil
	})
}

func letGo(ctx context.Context, conn harness.Conn, thread string, forget bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), copyClose)
	defer cancel()
	return conn.Close(ctx, thread, forget)
}

// Close ends each process for good.
func (r *Readers) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.stopped = true
	services := r.services
	r.services = map[ReaderKey]*Service{}
	r.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range services {
		wg.Go(s.Stop)
	}
	wg.Wait()
}

func (r *Readers) use(ctx context.Context, key ReaderKey, do func(ctx context.Context, conn harness.Conn) error) error {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return ErrServiceStopped
	}
	s := r.services[key]
	if s == nil {
		s = NewService(func(ctx context.Context) (ServiceProcess, error) {
			return r.ports.Start(ctx, key, readerEvents{readers: r, key: key})
		}, readerQuiet)
		r.services[key] = s
	}
	r.mu.Unlock()
	return s.Use(ctx, do)
}

// held finds an open copy. With conn it must live in that process.
func (r *Readers) held(thread string, conn harness.Conn) *openCopy {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.copies[thread]
	if c == nil || conn != nil && c.conn != conn {
		return nil
	}
	return c
}

func (r *Readers) isStuck(c *openCopy) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return c.stuck
}

func (r *Readers) hold(thread string, c *openCopy) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.copies[thread] = c
}

func (r *Readers) drop(thread string, c *openCopy) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.copies[thread] == c {
		delete(r.copies, thread)
	}
}

func (r *Readers) edit(do func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	do()
}

// readerEvents is the receiver of one process.
type readerEvents struct {
	readers *Readers
	key     ReaderKey
}

func (e readerEvents) Update(thread string, u harness.Update) {
	e.readers.ports.Meter(u.Body)
	r := e.readers
	r.mu.Lock()
	var on func(json.RawMessage)
	if c := r.copies[thread]; c != nil {
		for _, turn := range c.turns {
			if turn.runs {
				on = turn.on
			}
		}
	}
	r.mu.Unlock()
	if on != nil {
		on(u.Body)
	}
}

func (e readerEvents) Permission(_ context.Context, _ string, q harness.PermissionRequest) harness.PermissionOutcome {
	return e.readers.ports.Refuse(q.Options)
}

func (e readerEvents) Ask(context.Context, string, harness.Question) harness.Answer {
	return harness.Answer{Action: harness.AnswerCancel}
}

func (e readerEvents) Withdrawn(string) {}

func (e readerEvents) Answered(string) {}

func (e readerEvents) Quota(quotas []harness.Quota) { e.readers.ports.Quota(e.key.Agent, quotas) }
