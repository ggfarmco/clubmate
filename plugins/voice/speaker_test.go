package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const (
	fakeTTSEnv        = "VOICE_FAKE_TTS"
	fakeTTSLoadingEnv = "VOICE_FAKE_TTS_LOADING"
)

func TestSpeakerStreamsAndEnds(t *testing.T) {
	s := newTestSpeaker(t, fakeTTSCommand)

	b := s.Speak("sp_1", "abcd")

	pcm := readAll(t, b)
	assert.Len(t, pcm, 4*100)
	done, err := b.result()
	assert.True(t, done)
	assert.NoError(t, err)
}

func TestSpeakerRespawnsAfterItDies(t *testing.T) {
	s := newTestSpeaker(t, fakeTTSCommand)
	require.NoError(t, s.warm())
	testutil.Eventually(t, s.Ready, 10*time.Second)

	dying := s.Speak("sp_1", "die")
	readAll(t, dying)
	_, err := dying.result()
	assert.ErrorIs(t, err, errSpeakerStopped)

	testutil.Eventually(t, s.Ready, 10*time.Second)
	assert.Len(t, readAll(t, s.Speak("sp_2", "ab")), 200)
}

func TestSpeakerReportsTheModelDownload(t *testing.T) {
	s := newTestSpeaker(t, func() (*exec.Cmd, error) {
		cmd, err := fakeTTSCommand()
		cmd.Env = append(cmd.Env, fakeTTSLoadingEnv+"=1")
		return cmd, err
	})
	require.NoError(t, s.warm())

	testutil.Eventually(t, func() bool { return s.Loading() != nil }, 10*time.Second)
	assert.Equal(t, &loadProgress{Got: 10, Total: 40, Left: 3}, s.Loading())
	assert.False(t, s.Ready())
}

func TestSpeakerWithoutUVFails(t *testing.T) {
	s := newTestSpeaker(t, func() (*exec.Cmd, error) { return nil, errUVMissing })

	assert.ErrorIs(t, s.warm(), errUVMissing)
	_, err := s.Speak("sp_1", "ab").result()
	assert.ErrorIs(t, err, errUVMissing)
	assert.ErrorIs(t, s.Failed(), errUVMissing)
}

func newTestSpeaker(t *testing.T, command func() (*exec.Cmd, error)) *procSpeaker {
	t.Helper()
	s := newProcSpeaker(command, func() {})
	t.Cleanup(s.stop)
	return s
}

func readAll(t *testing.T, b *speechBuf) []byte {
	t.Helper()
	var out []byte
	offset := 0
	deadline := time.Now().Add(testutil.Timeout(10 * time.Second))
	for time.Now().Before(deadline) {
		pcm, next, done := b.read(t.Context(), offset, maxChunkBytes, time.Second)
		out, offset = append(out, pcm...), next
		if done {
			return out
		}
	}
	t.Fatalf("speech did not end; got %d bytes", len(out))
	return nil
}

func fakeTTSCommand() (*exec.Cmd, error) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), fakeTTSEnv+"=1")
	return cmd, nil
}

func fakeTTS() {
	out := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	if os.Getenv(fakeTTSLoadingEnv) != "" {
		_ = out.Encode(map[string]any{"ev": "loading", "got": 10, "total": 40, "left": 3})
		for sc.Scan() {
		}
		return
	}
	_ = out.Encode(map[string]any{"ev": "ready", "engine": "fake", "rate": speechRate})
	for sc.Scan() {
		var msg speakRequest
		if json.Unmarshal(sc.Bytes(), &msg) != nil || msg.Op != "speak" {
			continue
		}
		if msg.Text == "die" {
			os.Exit(3)
		}
		for range len(msg.Text) {
			_ = out.Encode(map[string]any{"ev": "audio", "id": msg.ID, "pcm": make([]byte, 100)})
		}
		_ = out.Encode(map[string]any{"ev": "end", "id": msg.ID})
	}
}
