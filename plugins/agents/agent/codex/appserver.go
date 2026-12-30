package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/procgroups"
)

const (
	clientName    = "clubmate"
	clientTitle   = "Clubmate"
	clientVersion = "0.1.0"

	coldLimit = 15 * time.Second
	turnsRead = 5
)

// server is one App Server, which Clubmate starts for one session.
type server struct {
	rpc    *acp.Conn
	events harness.Events
	// env goes to the commands that the agent runs: Codex hides some names from them.
	env  map[string]string
	cold process
	// ctx ends with the connection.
	ctx context.Context

	mu      sync.Mutex
	journal *journal
	later   map[string]*later
	threads map[string]*thread
	// active has the running turn of each thread, also of the subagents.
	active map[string]string
	// waking has a channel for each thread whose tools of Clubmate still start.
	waking map[string]chan struct{}
	models []model
	// account is the one of the last look at the limits.
	account string
	logins  logins
	guard   guard
	short   shortTexts
	spares  *harness.Spares[*textThread]
}

var (
	_ harness.Compacter    = (*server)(nil)
	_ harness.SignIner     = (*server)(nil)
	_ harness.QuotaReader  = (*server)(nil)
	_ harness.AccountAsker = (*server)(nil)
	_ harness.ModelLister  = (*server)(nil)
	_ harness.HookChecker  = (*server)(nil)
	_ harness.TextRunner   = (*server)(nil)
)

func newServer(s harness.Stream, ev harness.Events, env map[string]string, cold process, g guard) *server {
	c := &server{guard: g, events: ev, env: env, cold: cold, journal: newJournal(), later: map[string]*later{}, threads: map[string]*thread{}, active: map[string]string{}, waking: map[string]chan struct{}{}}
	c.spares = harness.NewSpares(c.openText, func(t *textThread) { go c.leaveText(t) })
	c.rpc = acp.NewConn(s.Out, s.In, c, s.BadLine)
	var end context.CancelFunc
	c.ctx, end = context.WithCancel(pluginsdk.Own("follow the questions of Codex"))
	c.rpc.Start()
	go func() {
		<-c.rpc.Done()
		end()
	}()
	return c
}

func (c *server) Done() <-chan struct{} { return c.rpc.Done() }

func (c *server) Init(ctx context.Context) (harness.Info, error) {
	if err := greet(ctx, c.rpc); err != nil {
		return harness.Info{}, err
	}
	return harness.Info{Auth: signIns, Caps: harness.Caps{Resume: true, Fork: true, Steer: true, ExtraDirs: true, Prompt: harness.PromptCaps{Image: true, EmbeddedContext: true}}}, nil
}

func greet(ctx context.Context, rpc *acp.Conn) error {
	hello := initializeParams{ClientInfo: clientInfo{Name: clientName, Title: clientTitle, Version: clientVersion}, Capabilities: clientCapabilities{ExperimentalAPI: true}}
	if err := rpc.Call(ctx, methodInitialize, hello, nil); err != nil {
		return fmt.Errorf("%s: %w", methodInitialize, err)
	}
	return rpc.Notify(methodInitialized, nil)
}

// Notify gets each notification of the process, in order.
func (c *server) Notify(method string, params json.RawMessage) {
	if c.textNote(method, params) {
		return
	}
	var n notification
	if method == "turn/started" && json.Unmarshal(params, &n) == nil {
		c.turnStarted(n.ThreadID, n.Turn.ID)
	}
	c.mu.Lock()
	unseen := c.guard.note(method, params)
	events := c.journal.translate(method, params)
	c.mu.Unlock()
	if unseen != "" {
		c.breach(unseen)
	}
	for _, e := range events {
		raw, err := json.Marshal(e.body)
		if err != nil {
			fmt.Fprintf(os.Stderr, "agents: codex: %s: %v\n", method, err)
			continue
		}
		c.events.Update(e.thread, harness.NewUpdate(e.thread, raw))
	}
	switch method {
	case "turn/completed":
		if json.Unmarshal(params, &n) == nil {
			c.turnEnded(n.ThreadID, n.Turn)
		}
	case "item/completed":
		var it item
		if json.Unmarshal(params, &n) == nil && json.Unmarshal(n.Item, &it) == nil && isLater(it) {
			c.askLater(n.ThreadID, it)
		}
	case noteResolved:
		var r struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(params, &r) == nil {
			c.events.Withdrawn(acp.RequestKey(r.RequestID))
		}
	case noteServer:
		if json.Unmarshal(params, &n) == nil {
			c.toolsNote(n)
		}
	case noteLimits, noteLogin, noteAccount:
		c.accountNote(method, params)
	}
}

// process starts one more App Server like the one of the session.
type process struct {
	argv []string
	env  []string
	dir  string
}

type deaf struct{}

func (deaf) Notify(string, json.RawMessage) {}

func (deaf) Request(_ context.Context, _, method string, _ json.RawMessage) (any, error) {
	return nil, acp.MethodNotFound(method)
}

// lastTurns reads the last turns of a thread from the disk, after the process of the thread is gone. It does not open the thread.
func (p process) lastTurns(ctx context.Context, thread string) ([]turn, error) {
	ctx, cancel := context.WithTimeout(ctx, coldLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.argv[0], p.argv[1:]...)
	cmd.Dir, cmd.Env = p.dir, p.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killDelay
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	release, err := procgroups.Start(cmd)
	if err != nil {
		return nil, err
	}
	defer release()
	rpc := acp.NewConn(out, in, deaf{}, nil)
	rpc.Start()
	var res struct {
		Data []turn `json:"data"`
	}
	err = greet(ctx, rpc)
	if err == nil {
		err = rpc.Call(ctx, methodThreadTurns, turnsListParams{ThreadID: thread, Limit: turnsRead, ItemsView: "full"}, &res)
	}
	_ = in.Close()
	select {
	case <-rpc.Done():
	case <-ctx.Done():
	}
	cancel()
	_ = cmd.Wait()
	return res.Data, err
}
