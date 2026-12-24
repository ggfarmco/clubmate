package reviews

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"clubmate/plugins/internal/editorapi"
)

const (
	nrevTimeout   = 2 * time.Second
	nrevSchema    = 1
	nrevWaitDelay = time.Second
)

type nrev string

type nrevComment struct {
	ID        int64          `json:"id"`
	File      string         `json:"file"`
	Side      string         `json:"side"`
	LineStart int            `json:"line_start"`
	LineEnd   int            `json:"line_end"`
	Type      string         `json:"type"`
	Text      string         `json:"text"`
	Status    string         `json:"status"`
	LineText  string         `json:"line_text"`
	Replies   []commentReply `json:"replies"`
	Rev       string         `json:"rev"`
	Scope     string         `json:"scope"`
	UpdatedAt string         `json:"updated_at"`
}

type commentReply struct {
	Author string `json:"author"`
	Text   string `json:"text"`
}

type fileList struct {
	Schema int       `json:"schema"`
	Files  []fileRow `json:"files"`
}

func (n nrev) Files(ctx context.Context, q query, timeout time.Duration) ([]fileRow, error) {
	call := []string{"files", "--json", "--base", q.Base, "--scope", q.Scope}
	if q.Head != "" {
		call = append(call, "--head", q.Head)
	}
	for _, glob := range q.Tests {
		call = append(call, "--tests", glob)
	}
	for _, glob := range q.Generated {
		call = append(call, "--generated", glob)
	}
	out, err := n.run(ctx, q.Worktree, timeout, call...)
	if err != nil {
		return nil, err
	}
	var list fileList
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("nrev files: %w", err)
	}
	if list.Schema != nrevSchema {
		return nil, fmt.Errorf("nrev files: this nrev writes schema %d, Clubmate reads schema %d", list.Schema, nrevSchema)
	}
	return list.Files, nil
}

func (n nrev) List(ctx context.Context, worktree string) ([]editorapi.ReviewComment, error) {
	out, err := n.run(ctx, worktree, nrevTimeout, "list", "--json", "--status", "all")
	if err != nil {
		return nil, err
	}
	var rows []nrevComment
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("nrev list: %w", err)
	}
	list := make([]editorapi.ReviewComment, len(rows))
	for i, c := range rows {
		list[i] = editorapi.ReviewComment{
			ID: c.ID, File: c.File, Side: c.Side, LineStart: c.LineStart, LineEnd: c.LineEnd, Type: c.Type, Text: c.Text, Status: c.Status, LineText: c.LineText,
			Rev: c.Rev, Scope: c.Scope, UpdatedAt: c.UpdatedAt,
		}
		for _, r := range c.Replies {
			list[i].Replies = append(list[i].Replies, r.Author+": "+r.Text)
		}
	}
	return list, nil
}

func (n nrev) MarkSent(ctx context.Context, worktree string, sent []sentComment, to string) error {
	call := []string{"sent"}
	for _, c := range sent {
		call = append(call, fmt.Sprintf("%d@%s", c.ID, c.UpdatedAt))
	}
	_, err := n.run(ctx, worktree, nrevTimeout, append(call, "--to", to)...)
	return err
}

func (n nrev) run(ctx context.Context, worktree string, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, string(n), args...)
	cmd.Dir = worktree
	cmd.WaitDelay = nrevWaitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && len(exit.Stderr) > 0 {
		return nil, fmt.Errorf("nrev %s: %w: %s", args[0], err, strings.TrimSpace(string(exit.Stderr)))
	}
	return nil, fmt.Errorf("nrev %s: %w", args[0], err)
}
