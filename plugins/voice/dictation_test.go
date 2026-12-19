package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func (c *fakeCleaner) state() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.got, c.closed
}

func TestCancelledDictationStopsCleaner(t *testing.T) {
	v, _, _ := newTestVoice(t)
	c := &fakeCleaner{}
	v.cleaner = func(dictionary) cleaner { return c }

	uid := dictate(t, v)
	require.NoError(t, v.cancel(testWorkspace, uid))

	_, closed := c.state()
	assert.True(t, closed)
}

func TestDictationSendsUntilTheUserTurnsItOff(t *testing.T) {
	v, h, _ := newTestVoice(t)
	on, err := v.state(testWorkspace, dictate(t, v))
	require.NoError(t, err)
	off := false
	_, err = v.setSettings(t.Context(), settingsArgs{DictationSend: &off}, false)
	require.NoError(t, err)
	restarted, _, _ := newTestVoice(t)
	restarted.h = h

	st, err := restarted.state(testWorkspace, dictate(t, restarted))

	require.NoError(t, err)
	assert.True(t, on.Send)
	assert.False(t, st.Send)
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

func dictate(t *testing.T, v *voice) string {
	t.Helper()
	res, err := v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "mac", Section: "agents"}, Mode: modeDictation})
	require.NoError(t, err)
	feed(t, v, res.Utterance, minAudioBytes)
	return res.Utterance
}
