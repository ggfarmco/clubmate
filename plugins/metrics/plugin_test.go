package main

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/metrics"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

type fakeCore struct {
	mu       sync.Mutex
	noDrop   error
	macs     map[string][]metrics.MacDocument
	noMacs   error
	drawn    sdui.Node
	stored   map[string]json.RawMessage
	pages    []map[string]string
	ended    []string
	notices  []contract.Notification
	failPage error
}

func (c *fakeCore) StorageGet(_ context.Context, key string, out any) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, ok := c.stored[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (c *fakeCore) StorageSet(_ context.Context, key string, v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, err := json.Marshal(v)
	c.stored[key] = raw
	return err
}

func (c *fakeCore) StorageDelete(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.noDrop != nil {
		return c.noDrop
	}
	delete(c.stored, key)
	return nil
}

func (c *fakeCore) ListWorkspaces(context.Context) ([]pluginsdk.Workspace, error) {
	return []pluginsdk.Workspace{{ID: "ws_1", Name: "demo"}, {ID: "ws_2", Name: "twin"}, {ID: "ws_3", Name: "twin"}}, nil
}

func (c *fakeCore) RunCommand(_ context.Context, id, _ string, args any, out any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	var in map[string]string
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	switch {
	case id == cmdid.RemoteMetricsRead:
		return c.readMacs(in["day"], out)
	case id == cmdid.WikiEndReport:
		c.ended = append(c.ended, in["id"])
		return nil
	case c.failPage != nil:
		return c.failPage
	}
	c.pages = append(c.pages, in)
	return json.Unmarshal([]byte(`{"id":"app/`+in["path"]+`"}`), out)
}

func (c *fakeCore) readMacs(day string, out any) error {
	if c.noMacs != nil {
		return c.noMacs
	}
	reply := macsReply{Documents: c.macs[day]}
	if day == "" {
		for _, d := range slices.Sorted(maps.Keys(c.macs)) {
			reply.Days = append(reply.Days, metrics.StoredDay{Day: d, Installs: len(c.macs[d])})
		}
	}
	raw, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (c *fakeCore) Call(_ context.Context, _ string, params, _ any) error {
	c.notices = append(c.notices, params.(contract.Notification))
	return nil
}

func (c *fakeCore) Render(_ context.Context, _, _ string, n sdui.Node) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.drawn = n
	return 1, internalsdui.Validate(n)
}

type fixture struct {
	t     *testing.T
	core  *fakeCore
	dir   string
	clock time.Time
	*app
}

func newFixture(t *testing.T, s sample) *fixture {
	t.Helper()
	f := &fixture{t: t, core: &fakeCore{stored: map[string]json.RawMessage{}}, dir: t.TempDir()}
	for _, file := range s.files() {
		body, err := json.Marshal(file)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(f.dir, file.Day+".json"), body, 0o600))
	}
	f.restart()
	return f
}

func (f *fixture) restart() {
	f.t.Helper()
	f.app = newApp(f.dir, func() time.Time { return f.clock })
	f.build = build{version: "0.0.200", flavor: "release"}
	f.machine = machine{os: "27", chip: "m5"}
	require.NoError(f.t, f.load(f.t.Context(), f.core))
	require.NoError(f.t, f.loadSharing(f.t.Context()))
}
