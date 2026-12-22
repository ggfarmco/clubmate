package fifoenv

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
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

func TestAProcessWithNoOpenFilesStopsNobody(t *testing.T) {
	t.Parallel()
	bare := exec.CommandContext(t.Context(), "/bin/sh", "-c", "exec 0<&- 2>&- 1>&-; exec /bin/sleep 600")
	out, err := bare.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, bare.Start())
	t.Cleanup(func() { _ = bare.Process.Kill(); _ = bare.Wait() })
	_, err = io.ReadAll(out)
	require.NoError(t, err)

	p := startProgram(t)
	stop := p.serve("API_KEY=dummy\n", readers, func(int) {})
	assert.Equal(t, "API_KEY=dummy\n", p.read())
	require.NoError(t, stop())
}

func TestLookupFailureRefusesAndSaysItOnce(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		look func(uint64, uint64) ([]proc, error)
		said int32
	}{
		"failed":    {func(uint64, uint64) ([]proc, error) { return nil, errLookup }, 1},
		"not found": {func(uint64, uint64) ([]proc, error) { return nil, nil }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := startProgram(t)
			stop := p.serve("API_KEY=dummy\n", tc.look, func(int) {})
			assert.Empty(t, p.read())
			assert.Empty(t, p.read())
			assert.NoError(t, stop())
			assert.Equal(t, tc.said, p.blind.Load())
		})
	}
}

func TestAReaderThatSlipsInIsReported(t *testing.T) {
	t.Parallel()
	p := startProgram(t)
	leaks := make(chan int, 1)
	calls := 0
	look := func(uint64, uint64) ([]proc, error) {
		switch calls++; calls {
		case 1:
			return []proc{{pid: p.pid}}, nil
		case 2:
			return []proc{{pid: p.pid}, {pid: 99, parents: []int{1}}}, nil
		}
		return nil, nil
	}
	stop := p.serve("API_KEY=dummy\n", look, func(pid int) { leaks <- pid })
	assert.Equal(t, "API_KEY=dummy\n", p.read())
	assert.Equal(t, 99, <-leaks)
	require.NoError(t, stop())
}

func TestRemoveLetsAWaitingReaderGo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".env")
	id, err := Make(path)
	require.NoError(t, err)
	got := make(chan string, 1)
	go func() { got <- outside(t, path) }()
	select {
	case <-got:
		t.Fatal("a FIFO with no writer gave an answer")
	case <-time.After(testutil.Timeout(300 * time.Millisecond)):
	}
	Remove(path, ID{Dev: id.Dev, Ino: id.Ino + 1})
	assert.FileExists(t, path)
	Remove(path, id)
	assert.Empty(t, <-got)
	assert.NoFileExists(t, path)
}
