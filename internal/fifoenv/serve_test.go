package fifoenv

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type program struct {
	t    *testing.T
	pid  int
	in   io.Writer
	out  *bufio.Reader
	dir  string
	path string

	blind atomic.Int32
}

func startProgram(t *testing.T) *program {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `while read -r out; do /bin/cat "$0" > "$out"; echo; done`, path)
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = in.Close(); _ = cmd.Wait() })
	return &program{t: t, pid: cmd.Process.Pid, in: in, out: bufio.NewReader(out), dir: dir, path: path}
}

func (p *program) read() string {
	p.t.Helper()
	copied := filepath.Join(p.dir, "copy")
	_, err := fmt.Fprintln(p.in, copied)
	require.NoError(p.t, err)
	_, err = p.out.ReadString('\n')
	require.NoError(p.t, err)
	raw, err := os.ReadFile(copied)
	require.NoError(p.t, err)
	return string(raw)
}

func (p *program) serve(content string, look func(dev, ino uint64) ([]proc, error), leak func(int)) (stop func() error) {
	p.t.Helper()
	id, err := Make(p.path)
	require.NoError(p.t, err)
	ctx, cancel := context.WithCancel(p.t.Context())
	done := make(chan error, 1)
	go func() {
		done <- server{path: p.path, root: p.pid, content: []byte(content), leak: leak, blind: func() { p.blind.Add(1) }, look: look}.serve(ctx)
	}()
	return func() error {
		cancel()
		err := <-done
		Remove(p.path, id)
		return err
	}
}

func outside(t *testing.T, path string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/cat", path).Output()
	require.NoError(t, err)
	return string(out)
}

func TestChildReadsTheFIFOAndAnOutsiderGetsNothing(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "linux" {
		if _, err := readers(0, 0); os.IsPermission(err) {
			t.Skip("requires readable descriptor tables, see TestUnreadableReaderEvidence")
		}
	}
	p := startProgram(t)
	content := "API_KEY=dummy\n" + strings.Repeat("x", 200<<10)
	stop := p.serve(content, readers, func(pid int) { t.Errorf("leak to %d", pid) })
	for range 3 {
		assert.Empty(t, outside(t, p.path))
		assert.Equal(t, content, p.read())
	}
	require.NoError(t, stop())
	assert.NoFileExists(t, p.path)
}
