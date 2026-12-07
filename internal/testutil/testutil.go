package testutil

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"clubmate/internal/bus"
	"clubmate/internal/core"
	"clubmate/internal/paths"
	"clubmate/internal/proc"
	"clubmate/internal/rpc"
	"clubmate/internal/session"
	"clubmate/internal/sessionhost"
	"clubmate/internal/workspace"
)

const (
	testKillGrace = 300 * time.Millisecond
	binCacheTTL   = 24 * time.Hour
	binRootMarker = ".root"
	TestDirEnv    = "CLUBMATE_TEST_DIR"
)

type builtBinary struct {
	once sync.Once
	path string
	err  error
}

var (
	buildsMu sync.Mutex
	builds   = map[string]*builtBinary{}

	binCache, binCacheErr = binCacheDir()
	pruneOnce             sync.Once
)

func testDir() (string, error) {
	dir := os.Getenv(TestDirEnv)
	if dir == "" {
		return "", nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, paths.CheckPrivate(dir)
}

func binCacheDir() (string, error) {
	if dir, err := testDir(); dir != "" || err != nil {
		return filepath.Join(dir, "bin"), err
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "clubmate-test-bin"), nil
}

func ShortDirs(t *testing.T) paths.Dirs {
	t.Helper()
	root, err := testDir()
	require.NoError(t, err)
	runtime, err := os.MkdirTemp(cmp.Or(root, "/tmp"), "cmt")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(runtime) })
	d := paths.Dirs{State: t.TempDir(), Runtime: runtime}
	require.NoError(t, d.Ensure())
	return d
}

func NewService(t *testing.T) *core.Service {
	t.Helper()
	return newService(t)
}

func NewServiceWithBus(t *testing.T, opts ...core.Option) (*core.Service, *bus.Bus) {
	t.Helper()
	return NewServiceWithBusIn(t, ShortDirs(t), opts...)
}

func NewServiceWithBusIn(t *testing.T, dirs paths.Dirs, opts ...core.Option) (*core.Service, *bus.Bus) {
	t.Helper()
	b, err := bus.Open(filepath.Join(t.TempDir(), "bus.db"))
	require.NoError(t, err)
	t.Cleanup(func() { b.Close() })
	return newServiceIn(t, dirs, append(opts, core.WithBus(b))...), b
}

func NewRPCServer(t *testing.T) (*rpc.Server, *bus.Bus) {
	t.Helper()
	return NewRPCServerIn(t, ShortDirs(t))
}

func NewRPCServerIn(t *testing.T, dirs paths.Dirs) (*rpc.Server, *bus.Bus) {
	t.Helper()
	svc, b := NewServiceWithBusIn(t, dirs)
	return rpc.NewServer(svc, b, rpc.WithDirs(dirs)), b
}

func newService(t *testing.T, opts ...core.Option) *core.Service {
	t.Helper()
	return newServiceIn(t, ShortDirs(t), opts...)
}

func newServiceIn(t *testing.T, dirs paths.Dirs, opts ...core.Option) *core.Service {
	t.Helper()
	bin := BuildBinary(t, "clubmate/cmd/clubmate-session")
	store, err := workspace.Open(dirs.DB())
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	tracker := proc.NewTracker(proc.ReadEnv, os.Getpid())
	if os.Getenv("CLUBMATE_HOME_WORKSPACE_DIR") == "" {
		opts = append([]core.Option{core.WithHomeDir(filepath.Join(t.TempDir(), "home"))}, opts...)
	}
	svc := core.NewService(store, session.NewManager(dirs, bin), tracker, proc.Snapshot, append(opts, core.WithKillGrace(testKillGrace))...)
	t.Cleanup(func() { killLeftovers(t, svc, dirs) })
	return svc
}

func BuildBinary(t *testing.T, pkg string) string {
	t.Helper()
	pruneOnce.Do(func() {
		if binCacheErr == nil {
			pruneBinCache(binCache, time.Now().Add(-binCacheTTL))
		}
	})
	buildsMu.Lock()
	b, ok := builds[pkg]
	if !ok {
		b = &builtBinary{}
		builds[pkg] = b
	}
	buildsMu.Unlock()
	b.once.Do(func() { b.path, b.err = build(pkg) })
	require.NoError(t, b.err)
	return b.path
}

func EchoPluginDir(t *testing.T) string {
	t.Helper()
	bin := BuildBinary(t, "clubmate/internal/testutil/plugins/echo")
	_, self, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := t.TempDir()
	dir := filepath.Join(root, "echo")
	require.NoError(t, os.Mkdir(dir, 0o700))
	linkBinary(t, bin, filepath.Join(dir, "echo"))
	copyFile(t, filepath.Join(filepath.Dir(self), "plugins", "echo", "plugin.json"), filepath.Join(dir, "plugin.json"), 0o600)
	return root
}

func EchoPluginDirAs(t *testing.T, manifests ...string) string {
	t.Helper()
	bin := BuildBinary(t, "clubmate/internal/testutil/plugins/echo")
	root := t.TempDir()
	for _, manifest := range manifests {
		var m struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal([]byte(manifest), &m))
		dir := filepath.Join(root, m.ID)
		require.NoError(t, os.Mkdir(dir, 0o700))
		linkBinary(t, bin, filepath.Join(dir, "echo"))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o600))
	}
	return root
}

func BuildPluginDir(t *testing.T, pkg, manifestPath string) string {
	t.Helper()
	bin := BuildBinary(t, pkg)
	manifest := filepath.Join(moduleRoot(t), manifestPath)
	var m struct {
		ID string `json:"id"`
	}
	data, err := os.ReadFile(manifest)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &m))
	root := t.TempDir()
	dir := filepath.Join(root, m.ID)
	require.NoError(t, os.Mkdir(dir, 0o700))
	linkBinary(t, bin, filepath.Join(dir, filepath.Base(pkg)))
	copyFile(t, manifest, filepath.Join(dir, "plugin.json"), 0o600)
	return root
}

var findModuleRoot = sync.OnceValues(func() (string, error) {
	gomod, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return "", err
	}
	return filepath.Dir(strings.TrimSpace(string(gomod))), nil
})

func moduleRoot(t *testing.T) string {
	t.Helper()
	root, err := findModuleRoot()
	require.NoError(t, err)
	return root
}

func Alive(pid int) bool {
	return unix.Kill(pid, 0) == nil
}

func linkBinary(t *testing.T, src, dst string) {
	t.Helper()
	if os.Link(src, dst) == nil {
		return
	}
	copyFile(t, src, dst, 0o755)
}

func copyFile(t *testing.T, src, dst string, perm os.FileMode) {
	t.Helper()
	data, err := os.ReadFile(src)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(dst, data, perm))
}

func StartOrphanSession(t *testing.T, svc *core.Service, workspaceID string) int {
	t.Helper()
	sess, err := svc.CreateSession(t.Context(), session.CreateRequest{WorkspaceID: workspaceID, Command: []string{"/bin/sh", "-c", "(sleep 60 &); sleep 300"}})
	require.NoError(t, err)
	orphan := 0
	Eventually(t, func() bool {
		nodes, err := svc.ProcessTree(t.Context(), core.TreeFilter{SessionID: sess.ID})
		if err != nil {
			return false
		}
		for _, n := range nodes {
			if n.Orphan && n.Process.Comm == "sleep" {
				orphan = n.Process.PID
				return true
			}
		}
		return false
	}, 5*time.Second)
	return orphan
}

func killLeftovers(t testing.TB, svc *core.Service, dirs paths.Dirs) {
	ctx := context.Background()
	sessions, _ := svc.ListSessions(ctx, session.ListFilter{})
	nodes, _ := svc.ProcessTree(ctx, core.TreeFilter{})
	var hosts []int
	for _, s := range sessions {
		if hostLeft(dirs, s) {
			hosts = append(hosts, s.HostPID)
			_ = unix.Kill(s.HostPID, unix.SIGKILL)
		}
	}
	for _, n := range nodes {
		_ = unix.Kill(n.Process.PID, unix.SIGKILL)
	}
	for _, s := range sessions {
		if s.State == session.StateRunning && s.PGID > 1 {
			_ = unix.Kill(-s.PGID, unix.SIGKILL)
		}
	}
	dead := Poll(func() bool {
		for _, pid := range hosts {
			if Alive(pid) {
				return false
			}
		}
		return true
	}, 5*time.Second)
	if !dead {
		t.Logf("session hosts %v still alive after SIGKILL", hosts)
	}
}

func hostLeft(dirs paths.Dirs, s session.Session) bool {
	if s.HostPID <= 1 || !Alive(s.HostPID) {
		return false
	}
	meta, err := sessionhost.ReadMeta(dirs.SessionMeta(s.ID))
	if err != nil || meta.HostStart.IsZero() {
		return s.State == session.StateRunning
	}
	start, err := proc.StartTime(s.HostPID)
	return err == nil && start.Equal(meta.HostStart)
}

func build(pkg string) (string, error) {
	root, err := findModuleRoot()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(root + "\x00" + pkg))
	if binCacheErr != nil {
		return "", binCacheErr
	}
	dir := filepath.Join(binCache, hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := writeRootMarker(dir, root); err != nil {
		return "", err
	}
	out := filepath.Join(dir, filepath.Base(pkg))
	tmp, err := os.CreateTemp(dir, filepath.Base(pkg)+".*")
	if err != nil {
		return "", err
	}
	tmp.Close()
	cmd := exec.Command("go", "build", "-o", tmp.Name(), pkg)
	cmd.Dir = root
	if msg, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp.Name())
		return "", &buildError{pkg: pkg, output: string(msg), err: err}
	}
	if err := os.Rename(tmp.Name(), out); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return out, nil
}

func pruneBinCache(dir string, before time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		entry := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err == nil && info.ModTime().Before(before) || rootGone(entry) {
			os.RemoveAll(entry)
		}
	}
}

func writeRootMarker(dir, root string) error {
	marker := filepath.Join(dir, binRootMarker)
	if cur, err := os.ReadFile(marker); err == nil && string(cur) == root {
		return nil
	}
	tmp, err := os.CreateTemp(dir, binRootMarker+".*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(root)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), marker)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func rootGone(entry string) bool {
	root, err := os.ReadFile(filepath.Join(entry, binRootMarker))
	if err != nil || strings.TrimSpace(string(root)) == "" {
		return false
	}
	_, err = os.Stat(string(root))
	return errors.Is(err, fs.ErrNotExist)
}

type buildError struct {
	pkg    string
	output string
	err    error
}

func (e *buildError) Error() string {
	return "build " + e.pkg + ": " + e.err.Error() + "\n" + e.output
}

func (e *buildError) Unwrap() error { return e.err }
