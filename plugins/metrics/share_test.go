package main

import (
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/metrics"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/relayaddr"
)

type fakeRelay struct {
	*httptest.Server

	mu     sync.Mutex
	paths  []string
	bodies []string
	reply  func(day string, w http.ResponseWriter, req *http.Request)
}

func (r *fakeRelay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.paths, r.bodies = append(r.paths, req.Method+" "+req.URL.Path), append(r.bodies, string(body))
	reply := r.reply
	r.mu.Unlock()
	if reply != nil {
		reply(filepath.Base(req.URL.Path), w, req)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (r *fakeRelay) take() (paths, bodies []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	paths, bodies = r.paths, r.bodies
	r.paths, r.bodies = nil, nil
	return paths, bodies
}

func (r *fakeRelay) answer(reply func(day string, w http.ResponseWriter, req *http.Request)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reply = reply
}

func newShareFixture(t *testing.T) (*fixture, *fakeRelay) {
	t.Helper()
	r := &fakeRelay{}
	r.Server = httptest.NewServer(r)
	t.Cleanup(r.Close)
	t.Setenv(relayaddr.TestModeEnv, "1")
	t.Setenv(relayaddr.URLEnv, r.URL)
	f := newFixture(t, sample{days: 20})
	f.clock = sampleStart.AddDate(0, 0, 10).Add(12 * time.Hour)
	return f, r
}

func (f *fixture) share(on bool) error {
	args, err := json.Marshal(consentArgs{Kind: metrics.KindSpeed, On: on})
	require.NoError(f.t, err)
	_, err = f.command(f.t.Context(), pluginsdk.CommandRun{ID: "metrics.consent", Args: args})
	return err
}

func (f *fixture) round(day, hour int) error {
	f.clock = sampleStart.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour)
	return f.runSharing(f.t.Context())
}

func (f *fixture) previewOf(day string) string {
	out, err := f.command(f.t.Context(), pluginsdk.CommandRun{ID: "metrics.preview", Args: json.RawMessage(`{"day":"` + day + `"}`)})
	require.NoError(f.t, err)
	return out.(previewState).Document
}

func (f *fixture) storedID() string {
	var c consent
	_, err := f.core.StorageGet(f.t.Context(), consentKey, &c)
	require.NoError(f.t, err)
	return c.ID
}

func TestOnlyWholeDaysAfterTheConsentAreSent(t *testing.T) {
	f, r := newShareFixture(t)
	require.NoError(t, f.round(10, 12))
	assert.Contains(t, f.previewOf(""), `"id":"example"`)
	require.NoError(t, f.share(true))
	require.NoError(t, f.round(10, 14))
	require.NoError(t, f.round(11, 12))
	require.NoError(t, f.round(12, 0))
	paths, _ := r.take()
	assert.Empty(t, paths)

	require.NoError(t, f.round(12, 1))
	require.NoError(t, f.round(12, 2))
	f.restart()
	f.machine.os = "28"
	require.NoError(t, f.round(12, 3))
	f.machine.os = "27"

	paths, bodies := r.take()
	require.Equal(t, []string{"PUT /v1/metrics/speed/2027-01-03"}, paths)
	assert.Equal(t, f.previewOf("2027-01-03"), bodies[0])
	doc, err := metrics.CheckShape(metrics.KindSpeed, []byte(bodies[0]))
	require.NoError(t, err)
	assert.Equal(t, f.storedID(), doc.ID)
	assert.Equal(t, "27 m5", doc.OS+" "+doc.Chip)
}

func TestUnansweredDayIsSentAgainAsItWas(t *testing.T) {
	f, r := newShareFixture(t)
	require.NoError(t, f.share(true))
	r.answer(func(_ string, _ http.ResponseWriter, _ *http.Request) { panic(http.ErrAbortHandler) })
	require.ErrorIs(t, f.round(13, 1), errNoAnswer)
	since := f.clock
	require.NoError(t, f.runSharing(t.Context()))
	require.Error(t, f.round(13, 2))
	s := f.sharing()
	assert.Equal(t, 2, s.waiting)
	assert.Equal(t, since, s.last.FailedSince)
	assert.False(t, s.last.Answered)

	r.answer(nil)
	require.NoError(t, f.round(13, 3))

	paths, bodies := r.take()
	assert.Equal(t, []string{"PUT /v1/metrics/speed/2027-01-03", "PUT /v1/metrics/speed/2027-01-03", "PUT /v1/metrics/speed/2027-01-03", "PUT /v1/metrics/speed/2027-01-04"}, paths)
	assert.Equal(t, bodies[0], bodies[2])
	s = f.sharing()
	assert.Zero(t, s.waiting)
	assert.Equal(t, lastSent{Day: "2027-01-04", At: f.clock, Upto: "2027-01-04"}, s.last)
}

func TestOffStopsTheRequestAndForgetsTheID(t *testing.T) {
	f, r := newShareFixture(t)
	require.NoError(t, f.share(true))
	arrived, off := make(chan struct{}), make(chan struct{})
	r.answer(func(string, http.ResponseWriter, *http.Request) {
		close(arrived)
		<-off
	})
	f.clock = sampleStart.AddDate(0, 0, 14).Add(2 * time.Hour)
	ended := make(chan error, 1)
	go func() { ended <- f.runSharing(t.Context()) }()
	<-arrived

	require.NoError(t, f.share(false))
	close(off)

	require.ErrorIs(t, <-ended, errNoAnswer)
	assert.Empty(t, f.storedID())
	r.answer(nil)
	r.take()
	require.NoError(t, f.round(15, 2))
	paths, _ := r.take()
	assert.Empty(t, paths)
	assert.Equal(t, "2027-01-03", f.sharing().last.Upto)
}

func TestOffThatIsNotSavedPausesUntilARestart(t *testing.T) {
	f, r := newShareFixture(t)
	require.NoError(t, f.share(true))
	f.core.noDrop = errors.New("disk full")

	require.ErrorIs(t, f.share(false), errNotSaved)

	s := f.sharing()
	assert.True(t, s.consent != nil && s.paused && s.failed)
	require.NoError(t, f.share(true))
	require.NoError(t, f.round(12, 2))
	paths, _ := r.take()
	assert.Empty(t, paths)

	f.restart()
	require.NoError(t, f.runSharing(t.Context()))
	paths, _ = r.take()
	assert.Len(t, paths, 1)
}

func TestOnAgainIsANewMac(t *testing.T) {
	f, r := newShareFixture(t)
	require.NoError(t, f.share(true))
	first := f.storedID()
	require.NoError(t, f.round(12, 2))
	require.NoError(t, f.share(false))
	require.NoError(t, f.share(true))
	r.take()
	require.NoError(t, f.round(14, 2))

	paths, bodies := r.take()
	assert.Equal(t, []string{"PUT /v1/metrics/speed/2027-01-05"}, paths)
	assert.NotContains(t, bodies[0], first)
}

func TestRefusedDayWaitsForAnUpdate(t *testing.T) {
	f, r := newShareFixture(t)
	require.NoError(t, f.share(true))
	refusals := map[string]int{"2027-01-03": http.StatusBadRequest, "2027-01-04": http.StatusRequestEntityTooLarge}
	r.answer(func(day string, w http.ResponseWriter, _ *http.Request) {
		if code := refusals[day]; code != 0 {
			w.WriteHeader(code)
		}
	})
	require.NoError(t, f.round(13, 2))
	assert.Contains(t, words(f.core.drawn), "This is the exact data for Jan 4. The server refused it.")
	require.NoError(t, f.round(14, 3))
	f.restart()
	require.NoError(t, f.round(14, 4))
	paths, _ := r.take()
	assert.Len(t, paths, 3)

	f.build.version = "0.0.201"
	require.NoError(t, f.round(14, 5))
	paths, _ = r.take()
	assert.Equal(t, []string{"PUT /v1/metrics/speed/2027-01-03", "PUT /v1/metrics/speed/2027-01-04"}, paths)
}

func TestNothingIsSentFromOtherBuildsOrInTests(t *testing.T) {
	tests := []struct {
		name  string
		build build
		url   string
	}{
		{name: "development build", build: build{version: "0.0.200", flavor: "dev"}, url: "set"},
		{name: "no version", build: build{version: "0.0.0", flavor: "release"}, url: "set"},
		{name: "test mode without a relay", build: build{version: "0.0.200", flavor: "release"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, r := newShareFixture(t)
			require.NoError(t, f.share(true))
			f.build = tt.build
			if tt.url == "" {
				t.Setenv(relayaddr.URLEnv, "")
			}
			f.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
				t.Error("a request to " + req.URL.Host)
				return nil, errors.New("no network")
			})
			require.NoError(t, f.round(14, 2))
			paths, _ := r.take()
			assert.Empty(t, paths)
		})
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestUnknownNamesStayOnTheMac(t *testing.T) {
	f, r := newShareFixture(t)
	require.NoError(t, f.share(true))
	body := `{"v":1,"day":"2027-01-03","rows":[{"version":"0.0.200","action":"input","level":1,"buckets":{"20":5}},{"version":"0.0.200","action":"secret.project","level":1,"count":5}]}`
	require.NoError(t, os.WriteFile(filepath.Join(f.dir, "2027-01-03.json"), []byte(body), 0o600))

	require.NoError(t, f.round(12, 2))

	_, bodies := r.take()
	require.Len(t, bodies, 1)
	assert.NotContains(t, bodies[0], "secret")
}

func TestChipIsOnlyTheGeneration(t *testing.T) {
	for brand, want := range map[string]string{"Apple M5 Pro": "m5", "Apple M12": "m12", "Apple M": "other", "Intel(R) Core(TM) i7": "intel", "VirtualApple @ 2.50GHz": "other"} {
		assert.Equal(t, want, chip(brand), brand)
	}
}

func macDocuments(macs int, end time.Time) map[string][]metrics.MacDocument {
	out := map[string][]metrics.MacDocument{}
	for back := range macDays {
		day := end.AddDate(0, 0, -back).Format(metrics.DayFormat)
		for n := range macs {
			bucket := 40
			if back < macNowDays {
				bucket += n
			}
			out[day] = append(out[day], metrics.MacDocument{Mac: metrics.MacOf(string(rune('a' + n))), V: metrics.Version, Rows: []metrics.Row{
				{Version: "0.0.200", Action: inputs, Level: 1, Buckets: map[int]int{bucket: 100}},
				{Version: "0.0.200", Action: inputs, Level: 2, Buckets: map[int]int{40 + 8*(n%2): 40}},
			}})
		}
		rand.Shuffle(len(out[day]), func(i, j int) { out[day][i], out[day][j] = out[day][j], out[day][i] })
	}
	return out
}

func TestOtherMacsAreComparedWithThemselves(t *testing.T) {
	end := sampleStart.AddDate(0, 0, 19)

	documents := macDocuments(6, end)
	for day := range documents {
		documents[day] = append(documents[day], metrics.MacDocument{Mac: "false", V: metrics.Version, Rows: []metrics.Row{{Version: "0.0.200", Action: inputs, Level: 1, Buckets: map[int]int{40: 100}, Count: -1}}})
	}

	r := compareDocuments(documents, end, metrics.MacOf("f"))

	require.Len(t, r.Rows, 1)
	assert.Equal(t, "Click or key", r.Rows[0].Label)
	assert.Equal(t, 5, r.Rows[0].Macs)
	assert.InDelta(t, 1.1892, r.Rows[0].Ratio, 0.0001)
	assert.Equal(t, [2]string{"2027-01-09", "2027-01-11"}, r.Now)
	assert.Equal(t, [2]string{"2027-01-02", "2027-01-08"}, r.Before)
	assert.Empty(t, compareDocuments(macDocuments(5, end), end, metrics.MacOf("e")).Rows)
}

func TestReportShowsOtherMacsOrSaysThereAreTooFew(t *testing.T) {
	f := newFixture(t, sample{days: 20})
	f.reportOf(20)
	f.core.macs = macDocuments(5, sampleStart.AddDate(0, 0, 19))
	require.NoError(t, f.set())
	assert.Contains(t, f.core.pages[0]["text"], "| Click or key | 5 | 19% longer |")

	f.core.noMacs = errors.New("no report inbox set")
	f.reportOf(21)
	f.dayFile(20)
	require.NoError(t, f.runReport(t.Context()))
	assert.True(t, strings.Contains(f.core.pages[1]["text"], "Fewer than 5 Macs send enough data to compare."))
}

func (f *fixture) dayFile(day int) {
	name := sampleStart.AddDate(0, 0, day).Format(metrics.DayFormat)
	body := `{"v":1,"day":"` + name + `","rows":[{"version":"0.0.200","action":"input","level":1,"buckets":{"20":500}}]}`
	require.NoError(f.t, os.WriteFile(filepath.Join(f.dir, name+".json"), []byte(body), 0o600))
}
