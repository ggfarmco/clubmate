package macui_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/metrics"
)

type speed map[string]metrics.Hist

func (in *instance) post(keys ...string) {
	in.t.Helper()
	in.json(new(any), append([]string{"ui", "key", "--post"}, keys...)...)
}

func (in *instance) appPID() string {
	in.t.Helper()
	pid, err := os.ReadFile(filepath.Join(in.dir, "app.pid"))
	require.NoError(in.t, err)
	return strings.TrimSpace(string(pid))
}

func (in *instance) quit() {
	in.t.Helper()
	pid, err := strconv.Atoi(in.appPID())
	require.NoError(in.t, err)
	in.run("ui", "key", "cmd+q")
	in.eventually("the app quits", func() bool {
		process, err := os.FindProcess(pid)
		return err != nil || process.Signal(syscall.Signal(0)) != nil
	})
}

func (in *instance) speedDays() (speed, map[string]int) {
	in.t.Helper()
	files, err := filepath.Glob(filepath.Join(in.dir, "state", "speed", "*.json"))
	require.NoError(in.t, err)
	require.NotEmpty(in.t, files)
	times, counts := speed{}, map[string]int{}
	for _, file := range files {
		day, err := metrics.ReadDay(file)
		require.NoError(in.t, err)
		for _, row := range day.Rows {
			require.True(in.t, metrics.Known(row.Action), row.Action)
			h := times[row.Action]
			h.Add(row.Buckets)
			times[row.Action] = h
			counts[row.Action] += row.Count
		}
	}
	return times, counts
}

func (in *instance) closeSpeedDays() {
	in.t.Helper()
	files, err := filepath.Glob(filepath.Join(in.dir, "state", "speed", "*.json"))
	require.NoError(in.t, err)
	for _, file := range files {
		day, err := metrics.ReadDay(file)
		require.NoError(in.t, err)
		at, err := time.Parse(metrics.DayFormat, day.Day)
		require.NoError(in.t, err)
		day.Day = at.AddDate(0, 0, -2).Format(metrics.DayFormat)
		body, err := json.Marshal(day)
		require.NoError(in.t, err)
		require.NoError(in.t, os.WriteFile(filepath.Join(filepath.Dir(file), day.Day+".json"), body, 0o600))
		require.NoError(in.t, os.Remove(file))
	}
}

func (s speed) n(actions ...string) int {
	n := 0.0
	for _, action := range actions {
		h := s[action]
		n += h.N()
	}
	return int(n)
}

func opened(name string) []string {
	return []string{name + ".kept", name + ".local"}
}

func (in *instance) relaunchApp(env ...string) {
	in.t.Helper()
	out, err := in.script(append([]string{
		"CLUBMATE_AGENTS_COMMAND=" + filepath.Join(root, "build", "mac-ui", "fakeagent"),
		"FAKEAGENT_SCRIPT=" + filepath.Join(filepath.Dir(in.repo), "script.json"),
	}, env...), "relaunch", in.name)
	require.NoError(in.t, err, string(out))
}

func TestTheUsersOpensAndStartsAreInTheDayFile(t *testing.T) {
	in := start(t, "macui-speed", askScript)
	in.snapshotAt("1280x800")
	in.focusPlugin("agents", "agents.sidebar")
	first, second := in.spawnDone("Hello"), in.spawnDone("Hello again")
	in.cm("command", "run", "agents.reveal", "session="+first)
	in.eventually("the first session shows", func() bool { return in.shows("agents:session/" + first) })

	in.focusPlugin("agents", "agents.sidebar")
	in.eventually("the list has the keys", func() bool { return !in.snapshot().main().mainHasKeys() })
	in.post("j", "return")
	in.eventually("the session below opens", func() bool { return in.shows("agents:session/" + second) })

	sessions := len(in.sessions())
	in.post("cmd+n")
	in.eventually("the new session exists", func() bool { return len(in.sessions()) == sessions+1 })

	var asked struct {
		Session string `json:"session"`
	}
	in.json(&asked, "agent", "spawn", "Ask")
	in.eventually("a session waits", func() bool {
		return slices.ContainsFunc(in.sessions(), func(s session) bool { return s.ID == asked.Session && s.Status == "waiting" })
	})
	in.post("ctrl+cmd+j")
	in.eventually("the waiting session shows", func() bool { return in.shows("agents:session/" + asked.Session) })

	in.pointer("click", "dock#factory")
	in.eventually("Factory shows", func() bool { return strings.HasPrefix(in.snapshot().main().screen(), "factory") })
	in.post("cmd+k")
	in.eventually("the palette has the keys", func() bool { return in.snapshot().key().Responder == "NSTextView" })
	in.post(append(strings.Split("gotocron", ""), "return")...)
	in.eventually("Cron shows", func() bool { return strings.HasPrefix(in.snapshot().main().screen(), "cron") })
	in.quit()

	times, _ := in.speedDays()
	for _, name := range []string{"screen.factory", "screen.cron", "session.jump", "session.new"} {
		assert.Equal(t, 1, times.n(opened(name)...), name)
	}
	assert.Equal(t, 1, times.n(opened("session.switch")...))
	assert.Equal(t, 1, times.n("palette.open.local"))
	assert.Equal(t, 9, times.n("type"))
	assert.Equal(t, 1, times.n("start.window.first"))
	log, err := os.ReadFile(filepath.Join(in.dir, "state", "app.log"))
	require.NoError(t, err)
	launched := launchLine.FindSubmatch(log)
	require.NotNil(t, launched, "state/app.log has no launch line")
	ms, err := strconv.ParseFloat(string(launched[1]), 64)
	require.NoError(t, err)
	window := times["start.window.first"]
	assert.Greater(t, window.Quantile(1), ms)

	in.relaunchApp("CLUBMATE_TEST_START_HOLD=0")
	in.quit()

	times, _ = in.speedDays()
	assert.Equal(t, 1, times.n("start.window.first"))
	assert.Equal(t, 1, times.n("start.window.warm"))
	assert.Equal(t, 1, times.n("start.content.warm"))

	in.closeSpeedDays()
	in.cm("command", "run", "metrics.report.set", "path=speed.md", "workspace="+in.workspace)
	assert.Contains(t, in.cm("command", "run", "wiki.read", "page=speed.md"), "1 day of use so far.")
	out, err := in.run("command", "run", "wiki.write", "page=speed.md", "content=mine", "summary=mine")
	require.Error(t, err)
	assert.Contains(t, string(out), "Clubmate writes this page")

	in.relaunchApp()
	in.cm("ui", "present", "settings")
	in.eventually("Settings lists Privacy", func() bool { return in.setting("settings.sidebar.privacy") != "" })
	in.cm("ui", "click", "settings.sidebar.privacy")
	open := "settings.control.metrics.settings/open-report.Open"
	in.eventually("the report has a row", func() bool { return in.snapshot().kind("settings").has(open) })
	in.cm("ui", "click", open)
	in.eventually("the report shows", func() bool { return in.shows("wiki:page/repo/speed.md") })
}

var launchLine = regexp.MustCompile(`launched (\d+) ms after the process start`)
