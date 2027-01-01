package sessionhost_test

import (
	"bytes"
	"context"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/sessionhost"
	"clubmate/internal/testutil"
	"clubmate/internal/wire"
)

const (
	waitTimeout  = 3 * time.Second
	slowReadRate = 512 << 10
)

type testClient struct {
	conn net.Conn
	mu   sync.Mutex
	out  bytes.Buffer
	exit chan int
}

func TestSessionHostStreamsAndReplays(t *testing.T) {
	cfg := testConfig(t, "sh", "-c", `printf "ready:$CLUBMATE_SESSION_ID"; exec cat`)
	startHost(t, cfg)
	a := dial(t, cfg.Socket)
	a.waitOutput(t, "ready:ses_test")
	b := dial(t, cfg.Socket)
	b.waitOutput(t, "ready:ses_test")
	b.send(t, "ping\n")
	a.waitOutput(t, "ping")
	m, err := sessionhost.ReadMeta(cfg.MetaPath)
	require.NoError(t, err)
	assert.Positive(t, m.ChildPID)
	assert.Equal(t, m.ChildPID, m.PGID)
}

// An nvim at "Press ENTER" draws nothing on a resize, so a new terminal gets the stored screen, without the old clipboard write.
func TestAQuietFullScreenProgramShowsItsScreenAgain(t *testing.T) {
	cfg := testConfig(t, "sh", "-c", `printf 'shell\n\033[?1049h\033]52;c;QQ==\007\033[c\033[>1u\033[31mPress ENTER'; exec cat`)
	startHost(t, cfg)
	testutil.Eventually(t, func() bool {
		m, err := sessionhost.ReadMeta(cfg.MetaPath)
		return err == nil && m.OutputAt != nil
	}, waitTimeout)
	again := dial(t, cfg.Socket)
	require.NoError(t, wire.WriteFrame(again.conn, wire.Frame{Type: wire.FrameResize, Payload: wire.ResizePayload(100, 30)}))
	again.waitOutput(t, "\x1b[31mPress ENTER")
	assert.Equal(t, "\x1b[?1049h\x1b[2J\x1b[H\x1b[>1u\x1b[c\x1b[r\x1b[m\x1b[2J\x1b[H\x1b[31mPress ENTER", again.output())
}

func testConfig(t *testing.T, command ...string) sessionhost.Config {
	t.Helper()
	d := testutil.ShortDirs(t)
	return sessionhost.Config{
		ID:          "ses_test",
		WorkspaceID: "prj_test",
		Command:     command,
		Socket:      d.SessionSocket("ses_test"),
		MetaPath:    d.SessionMeta("ses_test"),
	}
}

func startHost(t *testing.T, cfg sessionhost.Config) <-chan error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- sessionhost.Run(ctx, cfg)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			assert.NoError(t, err)
		case <-time.After(waitTimeout):
			t.Error("session host did not stop")
		}
	})
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(cfg.Socket)
		return err == nil
	}, waitTimeout)
	return done
}

func dial(t *testing.T, socket string) *testClient {
	t.Helper()
	conn, err := net.Dial("unix", socket)
	require.NoError(t, err)
	c := &testClient{conn: conn, exit: make(chan int, 1)}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		c.readLoop()
	}()
	t.Cleanup(func() {
		conn.Close()
		<-stopped
	})
	return c
}

func (c *testClient) waitOutput(t *testing.T, substr string) {
	t.Helper()
	testutil.Eventually(t, func() bool { return strings.Contains(c.output(), substr) }, waitTimeout)
}

func (c *testClient) output() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.String()
}

func (c *testClient) send(t *testing.T, s string) {
	t.Helper()
	require.NoError(t, wire.WriteFrame(c.conn, wire.Frame{Type: wire.FrameData, Payload: []byte(s)}))
}

func (c *testClient) readLoop() {
	for {
		f, err := wire.ReadFrame(c.conn)
		if err != nil {
			return
		}
		switch f.Type {
		case wire.FrameData:
			c.mu.Lock()
			c.out.Write(f.Payload)
			c.mu.Unlock()
		case wire.FrameExit:
			code, err := wire.ParseExit(f.Payload)
			if err != nil {
				return
			}
			c.exit <- code
		}
	}
}
