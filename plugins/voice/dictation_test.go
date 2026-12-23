package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

const fakeClaudeEnv = "VOICE_FAKE_CLAUDE"

type fakeCleaner struct {
	mu     sync.Mutex
	text   string
	err    error
	got    string
	closed bool
}

func (c *fakeCleaner) Clean(_ context.Context, text string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = text
	return c.text, c.err
}

func (c *fakeCleaner) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
}

func fakeClaude(reply string) {
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() {
		os.Exit(1)
	}
	var msg streamUserMessage
	if err := json.Unmarshal(in.Bytes(), &msg); err != nil || msg.Message.Content != "<dictation>ну сделай мерж</dictation>" {
		os.Exit(2)
	}
	fmt.Println(`{"type":"system","subtype":"init"}`)
	fmt.Println(reply)
}
