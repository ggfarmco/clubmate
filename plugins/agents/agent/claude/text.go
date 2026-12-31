package claude

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/internal/claudecli"
)

const (
	voiceModel  = "sonnet"
	reviewModel = "opus"
	effortFlag  = "--effort"
	replyLine   = 4 << 20
)

func (Agent) RoleModel(role roles.Role) (string, string) {
	switch {
	case role.Short():
		return claudecli.Haiku, ""
	case role == roles.Voice:
		return voiceModel, ""
	case role == roles.Review:
		return reviewModel, ""
	}
	return "", ""
}

// Texts runs `claude -p`: Claude has no process that could write a text with no session.
func (Agent) Texts(in agent.TextParts) harness.TextRunner {
	p := &printer{cli: in.CLI}
	p.spares = harness.NewSpares(p.start, (*waiting).end)
	return p
}

// TextsReady looks for the program: a computer can have `claude` and no adapter for sessions.
func (Agent) TextsReady(in agent.TextParts) bool {
	_, err := in.CLI.Find()
	return err == nil
}

type printer struct {
	cli    *claudecli.Finder
	spares *harness.Spares[*waiting]
}

// waiting is a started `claude -p` that has not got its text yet.
type waiting struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  io.Reader
	stop context.CancelFunc
}

type userLine struct {
	Type    string      `json:"type"`
	Message userMessage `json:"message"`
}

type userMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type replyEvent struct {
	Type    string `json:"type"`
	IsError bool   `json:"is_error"`
	Result  string `json:"result"`
}

func (p *printer) Warm(ctx context.Context, in harness.TextInput) error {
	return p.spares.Warm(ctx, in)
}

func (p *printer) Text(ctx context.Context, in harness.TextInput) (string, error) {
	return p.spares.Use(ctx, in, func(w *waiting) (string, error) { return w.reply(ctx, in.Input) })
}

// start begins the process for longer than the call that wants it.
func (p *printer) start(_ context.Context, in harness.TextInput) (*waiting, error) {
	cli, err := p.cli.Find()
	if errors.Is(err, claudecli.ErrMissing) {
		return nil, harness.ErrAbsent
	}
	if err != nil {
		return nil, err
	}
	extra := []string{"--input-format", "stream-json", "--output-format", "stream-json", "--verbose"}
	if in.Effort != "" {
		extra = append(extra, effortFlag, in.Effort)
	}
	ctx, stop := context.WithCancel(pluginsdk.Own("write a short text with Claude"))
	w := &waiting{cmd: cli.Command(ctx, in.Model, in.System, extra...), stop: stop}
	if w.in, err = w.cmd.StdinPipe(); err == nil {
		w.out, err = w.cmd.StdoutPipe()
	}
	if err == nil {
		err = w.cmd.Start()
	}
	if err != nil {
		stop()
		return nil, fmt.Errorf("claude: %w", err)
	}
	return w, nil
}

func (w *waiting) end() {
	w.stop()
	go func() { _ = w.cmd.Wait() }()
}

func (w *waiting) reply(ctx context.Context, text string) (string, error) {
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		var r result
		if r.err = w.send(text); r.err == nil {
			r.text, r.err = w.read()
		}
		done <- r
	}()
	select {
	case r := <-done:
		return r.text, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (w *waiting) send(text string) error {
	line, err := json.Marshal(userLine{Type: "user", Message: userMessage{Role: "user", Content: text}})
	if err != nil {
		return err
	}
	if _, err := w.in.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("claude: %w", err)
	}
	return w.in.Close()
}

func (w *waiting) read() (string, error) {
	lines := bufio.NewScanner(w.out)
	lines.Buffer(nil, replyLine)
	for lines.Scan() {
		var ev replyEvent
		if json.Unmarshal(lines.Bytes(), &ev) != nil || ev.Type != "result" {
			continue
		}
		if ev.IsError {
			return "", fmt.Errorf("claude: %s", ev.Result)
		}
		return strings.TrimSpace(ev.Result), nil
	}
	return "", fmt.Errorf("claude: %w", cmp.Or(lines.Err(), io.ErrUnexpectedEOF))
}
