package procgroups

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"clubmate/pkg/files"
	"clubmate/plugins/internal/hookrun"
)

const (
	fileName = "groups.json"
	reapPoll = 50 * time.Millisecond
)

var errNoProcess = errors.New("no such process")

type groupRecord struct {
	PGID    int    `json:"pgid"`
	Started string `json:"started"`
}

type Groups struct {
	mu    sync.Mutex
	path  string
	grace time.Duration
	recs  map[int]string
}

func Start(cmd *exec.Cmd) (func(), error) { return hookrun.StartAgent(cmd) }

func New(stateDir string, grace time.Duration) *Groups {
	return &Groups{path: filepath.Join(stateDir, fileName), grace: grace, recs: map[int]string{}}
}

func (g *Groups) Add(pgid int) {
	started, err := processField(pgid, "lstart")
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: record agent group:", err)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.recs[pgid] = started
	g.saveLocked()
}

func (g *Groups) Remove(pgid int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.recs[pgid]; !ok {
		return
	}
	delete(g.recs, pgid)
	g.saveLocked()
}

func (g *Groups) saveLocked() {
	if len(g.recs) == 0 {
		if err := os.Remove(g.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(os.Stderr, "agents: clear agent groups:", err)
		}
		return
	}
	list := make([]groupRecord, 0, len(g.recs))
	for pgid, started := range g.recs {
		list = append(list, groupRecord{PGID: pgid, Started: started})
	}
	slices.SortFunc(list, func(x, y groupRecord) int { return x.PGID - y.PGID })
	raw, err := json.Marshal(list)
	if err == nil {
		err = files.Save(g.path, raw)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: save agent groups:", err)
	}
}

func (g *Groups) Reap(markers []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var list []groupRecord
	if raw, err := os.ReadFile(g.path); err == nil {
		if err := json.Unmarshal(raw, &list); err != nil {
			fmt.Fprintln(os.Stderr, "agents: read agent groups:", err)
		}
	}
	var wg sync.WaitGroup
	for _, r := range list {
		wg.Go(func() { reapGroup(r, markers, g.grace) })
	}
	wg.Wait()
	clear(g.recs)
	g.saveLocked()
}

func reapGroup(r groupRecord, markers []string, grace time.Duration) {
	if r.PGID <= 1 || syscall.Kill(-r.PGID, 0) != nil {
		return
	}
	started, err := processField(r.PGID, "lstart")
	if err != nil || started != r.Started {
		return
	}
	command, err := processField(r.PGID, "command")
	if err != nil || !slices.ContainsFunc(markers, func(m string) bool { return m != "" && strings.Contains(command, m) }) {
		return
	}
	_ = syscall.Kill(-r.PGID, syscall.SIGTERM)
	for deadline := time.Now().Add(grace); time.Now().Before(deadline); time.Sleep(reapPoll) {
		if syscall.Kill(-r.PGID, 0) != nil {
			return
		}
	}
	_ = syscall.Kill(-r.PGID, syscall.SIGKILL)
}

func processField(pid int, field string) (string, error) {
	cmd := exec.Command("ps", "-ww", "-o", field+"=", "-p", strconv.Itoa(pid))
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	value := strings.TrimSpace(string(out))
	if err != nil || value == "" {
		return "", fmt.Errorf("%w: %d", errNoProcess, pid)
	}
	return value, nil
}

// Output runs a setup command before the session exists. Its subprocesses
// have no registered roots, so they cannot make owner calls on Linux.
func Output(cmd *exec.Cmd, combined bool) ([]byte, error) {
	var out bytes.Buffer
	cmd.Stdout = &out
	if combined {
		cmd.Stderr = &out
	}
	release, err := Start(cmd)
	if err != nil {
		return nil, err
	}
	err = cmd.Wait()
	go release()
	return out.Bytes(), err
}
