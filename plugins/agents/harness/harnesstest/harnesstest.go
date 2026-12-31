// Package harnesstest is the suite that each adapter under agent/ passes. A new adapter runs it on a fake of its agent.
package harnesstest

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
)

// The prompts of the suite. The fake agent does what each one says.
const (
	// Say answers with a text.
	Say = "SAY"
	// Hold sends a text and works until it is stopped.
	Hold = "HOLD"
	// Ask asks a form question and ends the turn after the answer.
	Ask = "ASK"
	// Tool asks if it may use a tool and offers a yes and a no.
	Tool = "TOOL"
	// BadHook uses a tool while the hook of Clubmate fails.
	BadHook = "BAD HOOK"
	// Die ends the process in the turn.
	Die = "DIE"
	// Used says how full the context is.
	Used = "USED"
)

// Ability is what an agent may lack.
type Ability string

const (
	Resume     Ability = "resume"
	Fork       Ability = "fork"
	Steer      Ability = "steer"
	Question   Ability = "question"
	Permission Ability = "permission"
	Hooks      Ability = "hooks"
	Context    Ability = "context"
	Quotas     Ability = "quotas"
	Text       Ability = "text"
)

const (
	waitLimit = 20 * time.Second
)

type Subject struct {
	Agent agent.Agent
	// Command and Env start the fake agent.
	Command string
	Env     []string
	// Cannot says why the agent lacks an ability. The suite then checks that the adapter refuses it.
	Cannot map[Ability]string
}

func Run(t *testing.T, s Subject) {
	for ability, why := range s.Cannot {
		assert.NotEmpty(t, why, "the reason why there is no %s", ability)
	}
	t.Run("new thread", s.opens)
	t.Run("resume", s.resumes)
	t.Run("fork", s.forks)
	t.Run("turn", s.runsTurn)
	t.Run("stop", s.stops)
	t.Run("steer", s.steers)
	t.Run("question", s.asks)
	t.Run("permission", func(t *testing.T) { s.permits(t, "allow_once") })
	t.Run("refused permission", func(t *testing.T) { s.permits(t, "reject_once") })
	t.Run("failed hook", s.holdsOnBadHook)
	t.Run("break", s.breaks)
	t.Run("context", s.tellsContext)
	t.Run("quotas", s.readsQuotas)
	t.Run("short text", s.writesText)
}

func (s Subject) can(a Ability) bool {
	_, no := s.Cannot[a]
	return !no
}

type running struct {
	harness.Conn
	t      *testing.T
	info   harness.Info
	events *events
	input  harness.OpenInput
}

func (s Subject) start(t *testing.T) *running {
	t.Helper()
	dir := t.TempDir()
	input := agent.LaunchInput{StateDir: dir, Root: dir, Command: s.Command, Env: append(os.Environ(), s.Env...)}
	if h, ok := s.Agent.(agent.CallHook); ok {
		input.CallHook = h.CallHook("tool-hook", dir)
	}
	launch, err := s.Agent.Launch(t.Context(), input)
	require.NoError(t, err)
	require.NotNil(t, launch.Connect, "an adapter names its protocol")
	cmd := exec.Command(launch.Argv[0], launch.Argv[1:]...)
	cmd.Dir, cmd.Env, cmd.Stderr = dir, launch.Env, os.Stderr
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	ev := &events{updates: make(chan harness.UpdateRecord, 100), permissions: make(chan harness.PermissionRequest, 1), questions: make(chan harness.Question, 1), option: make(chan string, 1), answer: make(chan harness.Answer, 1)}
	r := &running{t: t, events: ev}
	r.Conn = launch.Connect(harness.Stream{In: in, Out: out, BadLine: func(line []byte) { t.Logf("skipped: %s", line) }}, ev)
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Process.Kill()
		<-r.Done()
		_ = cmd.Wait()
	})
	r.info, err = r.Init(t.Context())
	require.NoError(t, err)
	params := s.Agent.Session(agent.SessionInput{RecordID: "record", Worktree: dir, SystemText: "Be short."})
	r.input = harness.OpenInput{Cwd: dir, Dirs: params.ExtraDirs, MCP: []harness.McpServer{}, Start: params.Start}
	return r
}

func (r *running) open() string {
	r.t.Helper()
	opened, err := r.Open(r.t.Context(), r.input)
	require.NoError(r.t, err)
	require.NotEmpty(r.t, opened.SessionID)
	return opened.SessionID
}

type outcome struct {
	harness.Ended
	err      error
	answered bool
}

func (r *running) prompt(thread, text string) <-chan outcome {
	done := make(chan outcome, 1)
	go func() {
		out := outcome{}
		out.Ended, out.err = r.Prompt(context.WithoutCancel(r.t.Context()), thread, harness.Prompt{ID: text, Blocks: words(text), Answered: func() { out.answered = true }})
		done <- out
	}()
	return done
}

func words(text string) []harness.ContentBlock {
	return []harness.ContentBlock{{Type: "text", Text: text}}
}

func (r *running) ends(done <-chan outcome, reason string) {
	r.t.Helper()
	out := receive(r.t, done, "the end of the turn")
	require.NoError(r.t, out.err)
	assert.Equal(r.t, harness.Ended{End: harness.TurnEnded, StopReason: reason}, out.Ended)
	assert.True(r.t, out.answered, "Answered comes before the end of the turn")
}

// update waits for an event of a kind and checks that the journal can keep it.
func (r *running) update(thread, kind string, body any) {
	r.t.Helper()
	for {
		n := receive(r.t, r.events.updates, kind)
		var head harness.UpdateHeader
		require.NoError(r.t, json.Unmarshal(n.Update, &head))
		if head.SessionUpdate != kind {
			continue
		}
		assert.Equal(r.t, thread, n.SessionID)
		require.NoError(r.t, json.Unmarshal(n.Update, body))
		return
	}
}

func receive[T any](t *testing.T, from <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-from:
		return v
	case <-time.After(waitLimit):
		require.Fail(t, "no "+what)
		panic("unreachable")
	}
}

func (s Subject) opens(t *testing.T) {
	r := s.start(t)
	opened, err := r.Open(t.Context(), r.input)
	require.NoError(t, err)
	var kept harness.Opened
	require.NoError(t, json.Unmarshal(opened.Record, &kept), "the journal reads the record again")
	assert.Equal(t, opened.SessionID, kept.SessionID)
	assert.Equal(t, opened.Modes, kept.Modes)
	assert.Equal(t, opened.ConfigOptions, kept.ConfigOptions)
	assert.NotEqual(t, opened.SessionID, r.open(), "each thread has its own id")
}

func (s Subject) resumes(t *testing.T) {
	first := s.start(t)
	thread := first.open()
	first.ends(first.prompt(thread, Say), harness.StopEndTurn)
	require.NoError(t, first.Close(t.Context(), thread, false), "an agent can have only one writer of a thread")
	r := s.start(t)
	require.Equal(t, s.can(Resume), r.info.Caps.Resume)
	r.input.Resume = thread
	opened, err := r.Open(t.Context(), r.input)
	if !s.can(Resume) {
		require.Error(t, err)
		return
	}
	require.NoError(t, err)
	assert.Equal(t, thread, opened.SessionID)
	r.ends(r.prompt(thread, Say), harness.StopEndTurn)
}

func (s Subject) forks(t *testing.T) {
	r := s.start(t)
	thread := r.open()
	r.ends(r.prompt(thread, Say), harness.StopEndTurn)
	require.Equal(t, s.can(Fork), r.info.Caps.Fork)
	r.input.Fork = thread
	opened, err := r.Open(t.Context(), r.input)
	if !s.can(Fork) {
		require.Error(t, err)
		return
	}
	require.NoError(t, err)
	assert.NotEqual(t, thread, opened.SessionID)
}

func (s Subject) runsTurn(t *testing.T) {
	r := s.start(t)
	thread := r.open()
	done := r.prompt(thread, Say)
	var chunk harness.ContentChunk
	r.update(thread, harness.UpdateAgentMessageChunk, &chunk)
	assert.NotEmpty(t, chunk.Content.Text)
	r.ends(done, harness.StopEndTurn)
}

// holds starts a turn that ends only with a stop.
func (r *running) holds() (string, <-chan outcome) {
	r.t.Helper()
	thread := r.open()
	done := r.prompt(thread, Hold)
	r.update(thread, harness.UpdateAgentMessageChunk, &harness.ContentChunk{})
	return thread, done
}

func (s Subject) stops(t *testing.T) {
	r := s.start(t)
	thread, done := r.holds()
	require.NoError(t, r.Cancel(t.Context(), thread))
	r.ends(done, harness.StopCancelled)
}

func (s Subject) steers(t *testing.T) {
	r := s.start(t)
	require.Equal(t, s.can(Steer), r.info.Caps.Steer)
	thread, done := r.holds()
	end, err := r.Steer(t.Context(), thread, harness.Prompt{ID: "steered", Blocks: words(Say)})
	if s.can(Steer) {
		require.NoError(t, err)
		assert.Equal(t, harness.SteerSent, end)
	} else {
		assert.Equal(t, harness.SteerRefused, end)
	}
	require.NoError(t, r.Cancel(t.Context(), thread))
	r.ends(done, harness.StopCancelled)
	end, _ = r.Steer(t.Context(), thread, harness.Prompt{Blocks: words(Say)})
	assert.Equal(t, harness.SteerRefused, end, "with no turn a steered prompt goes back to the queue")
}

func (s Subject) asks(t *testing.T) {
	if !s.can(Question) {
		return
	}
	r := s.start(t)
	thread := r.open()
	done := r.prompt(thread, Ask)
	q := receive(t, r.events.questions, "question")
	assert.NotEmpty(t, q.ID)
	assert.Equal(t, thread, q.SessionID)
	assert.Equal(t, harness.QuestionForm, q.Mode)
	assert.NotEmpty(t, q.Message)
	var kept harness.Question
	require.NoError(t, json.Unmarshal(q.Params(), &kept))
	assert.Equal(t, q.Message, kept.Message)
	assert.JSONEq(t, string(q.RequestedSchema), string(kept.RequestedSchema))
	r.waits(done, "answer")
	r.events.answer <- harness.Answer{Action: harness.AnswerDecline}
	r.ends(done, harness.StopEndTurn)
}

func (r *running) waits(done <-chan outcome, what string) {
	r.t.Helper()
	select {
	case <-done:
		assert.Fail(r.t, "the turn ended with no "+what)
	case <-time.After(100 * time.Millisecond):
	}
}

func (s Subject) permits(t *testing.T, kind string) {
	if !s.can(Permission) {
		return
	}
	r := s.start(t)
	r.chooses(Tool, kind)
}

// chooses takes the option of a kind and waits for the end of the turn.
func (r *running) chooses(text, kind string) {
	r.t.Helper()
	thread := r.open()
	done := r.prompt(thread, text)
	req := receive(r.t, r.events.permissions, "permission request")
	assert.NotEmpty(r.t, req.ID)
	assert.Equal(r.t, thread, req.SessionID)
	var call harness.ToolCallHeader
	require.NoError(r.t, json.Unmarshal(req.ToolCall, &call))
	assert.NotEmpty(r.t, call.ToolCallID)
	r.waits(done, "answer to the permission request")
	for _, o := range req.Options {
		if o.Kind == kind {
			r.events.option <- o.OptionID
			r.ends(done, harness.StopEndTurn)
			return
		}
	}
	assert.Fail(r.t, "no option of the kind "+kind)
}

// holdsOnBadHook checks that a failed hook asks the user. It never lets the call through. An agent with a call hook asks nobody: the call that ran with no check stops the turn.
func (s Subject) holdsOnBadHook(t *testing.T) {
	no := agent.May(agent.FactsOf(s.Agent), "callGates")
	require.Equal(t, s.can(Hooks), no.Code == "")
	if !s.can(Hooks) {
		assert.NotEmpty(t, no.Text)
		return
	}
	if _, ok := s.Agent.(agent.CallHook); !ok {
		s.start(t).chooses(BadHook, "reject_once")
		return
	}
	r := s.start(t)
	out := receive(t, r.prompt(r.open(), BadHook), "the end of the stopped turn")
	require.ErrorContains(t, out.err, "without the tool checks of Clubmate")
}

func (s Subject) breaks(t *testing.T) {
	r := s.start(t)
	thread := r.open()
	out := receive(t, r.prompt(thread, Die), "the end of the broken turn")
	require.Error(t, out.err)
	assert.Equal(t, harness.TurnInterrupted, out.End)
	assert.True(t, out.Cut())
	receive(t, r.Done(), "end of the connection")
	out = receive(t, r.prompt(thread, Say), "the refusal of a prompt with no process")
	require.Error(t, out.err)
	assert.Equal(t, harness.TurnNotSent, out.End)
	end, err := r.Steer(t.Context(), thread, harness.Prompt{Blocks: words(Say)})
	require.Error(t, err)
	assert.NotEqual(t, harness.SteerSent, end)
}

func (s Subject) tellsContext(t *testing.T) {
	if !s.can(Context) {
		return
	}
	r := s.start(t)
	thread := r.open()
	done := r.prompt(thread, Used)
	var used harness.UsageUpdate
	r.update(thread, harness.UpdateUsage, &used)
	assert.Positive(t, used.Size)
	assert.Positive(t, used.Used)
	r.ends(done, harness.StopEndTurn)
}

func (s Subject) readsQuotas(t *testing.T) {
	r, ok := s.start(t).Conn.(harness.QuotaReader)
	require.Equal(t, s.can(Quotas), ok)
	if !ok {
		return
	}
	quotas, err := r.Quotas(t.Context())
	require.NoError(t, err)
	require.NotEmpty(t, quotas)
	for _, q := range quotas {
		assert.NotEmpty(t, q.Account)
		assert.NotEmpty(t, q.Limit)
	}
}

func (s Subject) writesText(t *testing.T) {
	process := s.start(t)
	r, ok := process.Conn.(harness.TextRunner)
	require.Equal(t, s.can(Text), ok)
	if !ok {
		return
	}
	in := harness.TextInput{System: "Be short.", Input: Say}
	text, err := r.Text(t.Context(), in)
	require.NoError(t, err)
	assert.NotEmpty(t, text)
	require.NoError(t, r.Warm(t.Context(), in))
	text, err = r.Text(t.Context(), in)
	require.NoError(t, err)
	assert.NotEmpty(t, text)
	late, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	in.Input = Hold
	_, err = r.Text(late, in)
	require.ErrorIs(t, err, context.DeadlineExceeded, "a text keeps the deadline of its caller")
	select {
	case u := <-process.events.updates:
		assert.Fail(t, "a short text reached the journal", string(u.Update))
	default:
	}
}

type events struct {
	updates     chan harness.UpdateRecord
	permissions chan harness.PermissionRequest
	questions   chan harness.Question
	option      chan string
	answer      chan harness.Answer
}

func (e *events) Update(_ string, u harness.Update) {
	var n harness.UpdateRecord
	if json.Unmarshal(u.Record, &n) == nil {
		e.updates <- n
	}
}

func (e *events) Permission(ctx context.Context, _ string, r harness.PermissionRequest) harness.PermissionOutcome {
	e.permissions <- r
	select {
	case id := <-e.option:
		return harness.PermissionOutcome{Outcome: harness.OutcomeSelected, OptionID: id}
	case <-ctx.Done():
		return harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
	}
}

func (e *events) Ask(ctx context.Context, _ string, q harness.Question) harness.Answer {
	e.questions <- q
	select {
	case a := <-e.answer:
		return a
	case <-ctx.Done():
		return harness.Answer{Action: harness.AnswerCancel}
	}
}

func (e *events) Withdrawn(string) {}

func (e *events) Answered(string) {}

func (e *events) Quota([]harness.Quota) {}
