package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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

func (c *fakeCore) config(t *testing.T) reportConfig {
	t.Helper()
	var cfg reportConfig
	require.NoError(t, json.Unmarshal(c.stored[reportKey], &cfg))
	return cfg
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

func (f *fixture) reportOf(day int) {
	f.clock = sampleStart.AddDate(0, 0, day).Add(closedAfter)
}

func (f *fixture) set() error {
	_, err := f.command(f.t.Context(), pluginsdk.CommandRun{ID: "metrics.report.set", Args: json.RawMessage(`{"path":"speed.md","workspace":"demo"}`)})
	return err
}

func (f *fixture) summaries() []string {
	var out []string
	for _, p := range f.core.pages {
		out = append(out, p["summary"])
	}
	return out
}

func TestOneNoticeForOneSlowdown(t *testing.T) {
	f := newFixture(t, sample{days: 60, changes: map[string]change{loaded: {from: slowFrom, by: 2.05}}})
	f.reportOf(38)
	require.NoError(t, f.set())
	f.core.pages = nil
	for day := 39; day <= 44; day++ {
		f.reportOf(day)
		f.clock = f.clock.Add(-time.Minute)
		require.NoError(t, f.runReport(t.Context()))
		f.clock = f.clock.Add(time.Minute)
		require.NoError(t, f.runReport(t.Context()))
		f.restart()
		require.NoError(t, f.runReport(t.Context()))
	}

	assert.Equal(t, []string{"No clear change", "Slower: session switch", "Still slow: sessions", "Still slow: sessions", "Still slow: sessions", "Still slow: sessions"}, f.summaries())
	assert.Equal(t, []contract.Notification{{
		WorkspaceID: "ws_1", Title: "Switching sessions is slower", Message: "Loaded session: 84\u00a0ms → 185\u00a0ms, since 0.0.223", Kind: "info", Quiet: true,
		Open: &contract.NotificationOpen{Section: "wiki", Page: "app/speed.md"},
	}}, f.core.notices)
}

func TestWeekOffIsReadInOrder(t *testing.T) {
	slow := sample{days: 60, changes: map[string]change{loaded: {from: slowFrom, by: 2.05}}}
	daily, late := newFixture(t, slow), newFixture(t, slow)
	for _, f := range []*fixture{daily, late} {
		f.reportOf(38)
		require.NoError(t, f.set())
		f.core.pages = nil
	}
	for day := 39; day <= 46; day++ {
		daily.reportOf(day)
		require.NoError(t, daily.runReport(t.Context()))
	}
	late.reportOf(46)
	require.NoError(t, late.runReport(t.Context()))

	require.Len(t, late.core.pages, 1)
	assert.Equal(t, daily.core.pages[7]["text"], late.core.pages[0]["text"])
	assert.Len(t, late.core.notices, 1)
	assert.Equal(t, daily.core.config(t).Actions, late.core.config(t).Actions)
}

func TestFailedPageIsTriedAgainInAnHour(t *testing.T) {
	f := newFixture(t, sample{days: 60, changes: map[string]change{loaded: {from: slowFrom, by: 2.05}}})
	f.reportOf(38)
	require.NoError(t, f.set())
	f.core.pages = nil
	f.reportOf(50)
	f.core.failPage = errors.New("no such workspace")
	require.ErrorContains(t, f.runReport(t.Context()), "no such workspace")
	assert.Equal(t, "write the page: no such workspace", f.core.config(t).Error)
	assert.Equal(t, closedDay(sampleStart.AddDate(0, 0, 38).Add(closedAfter)), f.core.config(t).Through)

	f.core.failPage = nil
	f.clock = f.clock.Add(retryAfter - time.Second)
	require.NoError(t, f.runReport(t.Context()))
	assert.Empty(t, f.core.pages)
	assert.Empty(t, f.core.notices)

	f.clock = f.clock.Add(time.Second)
	require.NoError(t, f.runReport(t.Context()))
	assert.Len(t, f.core.pages, 1)
	assert.Len(t, f.core.notices, 1)
	assert.Empty(t, f.core.config(t).Error)
}

func TestADayWithoutUseWritesNoPage(t *testing.T) {
	f := newFixture(t, sample{days: 12})
	f.reportOf(12)
	require.NoError(t, f.set())
	f.reportOf(14)

	require.NoError(t, f.runReport(t.Context()))

	assert.Len(t, f.core.pages, 1)
	assert.Equal(t, closedDay(f.clock), f.core.config(t).Through)
}

func TestRefusedPageKeepsTheReportAsItWas(t *testing.T) {
	f := newFixture(t, sample{days: 12})
	f.reportOf(12)
	other := pluginsdk.CommandRun{ID: "metrics.report.set", Args: json.RawMessage(`{"path":"notes.md","workspace":"demo"}`)}
	f.core.failPage = errors.New("another page is already there")
	_, err := f.command(t.Context(), other)
	require.ErrorContains(t, err, "another page is already there")
	assert.Empty(t, f.core.stored)

	f.core.failPage = nil
	require.NoError(t, f.set())
	before := f.core.config(t)
	f.core.failPage = errors.New("another page is already there")
	_, err = f.command(t.Context(), other)
	require.Error(t, err)
	assert.Equal(t, before, f.core.config(t))
	assert.Empty(t, f.core.ended)

	f.core.failPage = nil
	_, err = f.command(t.Context(), other)
	require.NoError(t, err)
	assert.Equal(t, []string{"app/speed.md"}, f.core.ended)
	assert.Equal(t, "app/notes.md", f.core.config(t).PageID)
}

func TestUnreadableDaysAreSkipped(t *testing.T) {
	f := newFixture(t, sample{days: 12})
	write := func(day int, body string) {
		name := sampleStart.AddDate(0, 0, day).Format(metrics.DayFormat) + ".json"
		require.NoError(t, os.WriteFile(filepath.Join(f.dir, name), []byte(body), 0o600))
	}
	write(3, `{"v":1,"day":`)
	write(4, `{"v":2,"day":"2026-12-27","rows":[]}`)
	write(5, `{"v":1,"day":"2026-12-20","rows":[{"version":"0.0.1","action":"input","level":1,"buckets":{"3":5}}]}`)
	f.reportOf(12)

	require.NoError(t, f.set())

	assert.Contains(t, f.core.pages[0]["text"], "**9 days of use so far.**")
}

func TestOnlyTheUserChangesTheReport(t *testing.T) {
	f := newFixture(t, sample{days: 3})
	f.reportOf(3)
	args := json.RawMessage(`{"path":"speed.md","workspace":"demo"}`)
	for _, id := range []string{"metrics.report.set", "metrics.report.off", "metrics.consent", "metrics.preview"} {
		for _, by := range []pluginsdk.CommandRun{{Agent: true}, {Caller: "agt_1"}, {Via: "cron"}} {
			by.ID, by.Args = id, args
			_, err := f.command(t.Context(), by)
			require.ErrorIs(t, err, errUserOnly, id)
		}
	}
	for _, args := range []string{`{"path":"../speed.md","workspace":"demo"}`, `{"path":"speed.txt","workspace":"demo"}`, `{"path":"speed.md","workspace":"gone"}`, `{"path":"speed.md","workspace":"twin"}`, `{"path":"speed.md"}`} {
		_, err := f.command(t.Context(), pluginsdk.CommandRun{ID: "metrics.report.set", Args: json.RawMessage(args)})
		require.Error(t, err, args)
	}
	assert.Empty(t, f.core.stored)

	require.NoError(t, f.set())
	_, err := f.command(t.Context(), pluginsdk.CommandRun{ID: "metrics.report.off", Via: pluginsdk.ViaCore})
	require.NoError(t, err)
	f.reportOf(4)
	f.restart()
	require.NoError(t, f.runReport(t.Context()))
	assert.Len(t, f.core.pages, 1)
	assert.Equal(t, []string{"app/speed.md"}, f.core.ended)
}

func TestClockInTheFutureDoesNotStopTheReport(t *testing.T) {
	f := newFixture(t, sample{days: 20})
	f.reportOf(400)
	require.NoError(t, f.set())
	f.reportOf(12)
	require.NoError(t, f.runReport(t.Context()))
	assert.Len(t, f.core.pages, 1)

	f.reportOf(13)
	require.NoError(t, f.runReport(t.Context()))
	require.Len(t, f.core.pages, 2)
	assert.Contains(t, f.core.pages[1]["text"], "**13 days of use so far.**")
}
