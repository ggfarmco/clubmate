package mcp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/mcp"
	"clubmate/internal/testutil"
)

type reply struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result struct {
		ProtocolVersion string `json:"protocolVersion"`
		Instructions    string `json:"instructions"`
		Tools           []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			InputSchema struct {
				Properties map[string]any `json:"properties"`
			} `json:"inputSchema"`
			Annotations struct {
				ReadOnlyHint    bool `json:"readOnlyHint"`
				DestructiveHint bool `json:"destructiveHint"`
			} `json:"annotations"`
		} `json:"tools"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code int `json:"code"`
	} `json:"error"`
}

type peer struct {
	in  *io.PipeWriter
	out *bufio.Reader
}

func noCore(context.Context) (mcp.Core, error) {
	return nil, mcp.ErrNoCore
}

func startServer(t *testing.T, srv *mcp.Server) *peer {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ctx, inR, outW)
		outW.Close()
	}()
	t.Cleanup(func() {
		inW.Close()
		cancel()
		<-done
	})
	return &peer{in: inW, out: bufio.NewReader(outR)}
}

func (p *peer) send(t *testing.T, id any, method string, params any) {
	t.Helper()
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		msg["id"] = id
	}
	if params != nil {
		msg["params"] = params
	}
	raw, err := json.Marshal(msg)
	require.NoError(t, err)
	_, err = p.in.Write(append(raw, '\n'))
	require.NoError(t, err)
}

func (p *peer) recv(t *testing.T) reply {
	t.Helper()
	lines := make(chan []byte, 1)
	go func() {
		line, _ := p.out.ReadBytes('\n')
		lines <- line
	}()
	select {
	case line := <-lines:
		var r reply
		require.NoError(t, json.Unmarshal(line, &r), string(line))
		return r
	case <-time.After(testutil.Timeout(10 * time.Second)):
		t.Fatal("no reply")
		return reply{}
	}
}

func (p *peer) call(t *testing.T, id int, method string, params any) reply {
	t.Helper()
	p.send(t, id, method, params)
	r := p.recv(t)
	require.JSONEq(t, fmt.Sprint(id), string(r.ID))
	return r
}

func instructions(t *testing.T, guide string) string {
	t.Helper()
	p := startServer(t, &mcp.Server{Dial: noCore, Version: "test", Log: io.Discard, NvimGuide: guide})
	return p.call(t, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18"}).Result.Instructions
}

func TestInstructionsFitClaudeCodeCut(t *testing.T) {
	guide := filepath.Join(t.TempDir(), "SKILL.md")
	require.NoError(t, os.WriteFile(guide, []byte("# guide\n"), 0o644))
	installed := "/Applications/Clubmate.app/Contents/Resources/nvim-distro/skill/SKILL.md"
	text := strings.Replace(instructions(t, guide), guide, installed, 1)
	assert.LessOrEqual(t, utf8.RuneCountInString(text), 3800)
}
