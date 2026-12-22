package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/metrics"
)

const (
	metricsIP    = "203.0.113.5"
	metricsToday = "2027-01-15"
)

func installID(n int) string {
	return fmt.Sprintf("%032x", n)
}

func speedDay(id string, uses int) string {
	return fmt.Sprintf(`{"v":1,"id":"%s","os":"27","chip":"m5","rows":[{"version":"0.0.176","action":"input","level":1,"buckets":{"20":%d}}]}`, id, uses)
}

func wideDay(id string) string {
	rows := make([]string, 0, metrics.MaxRows)
	for i := range metrics.MaxRows {
		rows = append(rows, fmt.Sprintf(`{"version":"0.0.%d","action":"screen.backlog.content","level":1,"buckets":{"20":100000000,"21":100000000}}`, i+1))
	}
	return fmt.Sprintf(`{"v":1,"id":"%s","os":"27","chip":"m5","rows":[%s]}`, id, strings.Join(rows, ","))
}

func (f *reportFixture) putDay(day, ip, body string) int {
	req := httptest.NewRequest(http.MethodPut, "/v1/metrics/"+day, strings.NewReader(body))
	req.RemoteAddr = ip + ":4000"
	return f.serve(req).Code
}

func (f *reportFixture) storedDays(t *testing.T) []metrics.StoredDay {
	t.Helper()
	var days []metrics.StoredDay
	res := f.private(t, http.MethodGet, "/v1/metrics/speed")
	require.Equal(t, http.StatusOK, res.Code)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &days))
	return days
}

func (f *reportFixture) storedDay(t *testing.T, day string) []metrics.MacDocument {
	t.Helper()
	var docs []metrics.MacDocument
	res := f.private(t, http.MethodGet, "/v1/metrics/speed/"+day)
	require.Equal(t, http.StatusOK, res.Code)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &docs))
	return docs
}

func TestASpeedDaySentAgainReplacesTheFirst(t *testing.T) {
	f := newReportFixture(t)

	require.Equal(t, http.StatusNoContent, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(1), 5)))
	first := f.storedDays(t)
	require.Equal(t, http.StatusNoContent, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(1), 5000)))
	second := f.storedDays(t)

	docs := f.storedDay(t, metricsToday)
	require.Len(t, docs, 1)
	assert.Equal(t, 5000, docs[0].Rows[0].Buckets[20])
	assert.Equal(t, 1, second[0].Installs)
	assert.NotEqual(t, first[0].Mark, second[0].Mark)
}

func TestAStoredSpeedDayHoldsNoIDAndNoIP(t *testing.T) {
	f := newReportFixture(t)
	days := []string{"2027-01-14", metricsToday}
	for _, day := range days {
		for n := range 2 {
			require.Equal(t, http.StatusNoContent, f.putDay("speed/"+day, metricsIP, speedDay(installID(n), 5)))
		}
	}

	one, two := f.storedDay(t, days[0]), f.storedDay(t, days[1])

	require.Len(t, one, 2)
	assert.Equal(t, one, two)
	assert.NotEqual(t, one[0].Mac, one[1].Mac)
	seen := bytes.NewBufferString(f.logs.String() + f.private(t, http.MethodGet, "/v1/metrics/speed/"+metricsToday).Body.String())
	require.NoError(t, filepath.WalkDir(f.relay.metrics.dir, func(path string, d fs.DirEntry, err error) error {
		seen.WriteString(path)
		if err != nil || d.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		seen.Write(body)
		return err
	}))
	assert.NotContains(t, seen.String(), installID(1))
	assert.NotContains(t, seen.String(), metricsIP)
	assert.Contains(t, f.logs.String(), "metrics speed "+metricsToday+" ")
}

func TestSpeedDayRefusals(t *testing.T) {
	good := speedDay(installID(1), 5)
	tests := []struct {
		name string
		path string
		body string
		want int
	}{
		{name: "unknown kind", path: "usage/" + metricsToday, body: good, want: http.StatusNotFound},
		{name: "tomorrow", path: "speed/2027-01-16", body: good, want: http.StatusBadRequest},
		{name: "32 days old", path: "speed/2026-12-14", body: good, want: http.StatusBadRequest},
		{name: "31 days old", path: "speed/2026-12-15", body: good, want: http.StatusNoContent},
		{name: "not a day", path: "speed/2027-01-1x", body: good, want: http.StatusBadRequest},
		{name: "unknown field", path: "speed/" + metricsToday, body: strings.Replace(good, `"v":1`, `"v":1,"host":"x"`, 1), want: http.StatusBadRequest},
		{name: "development build", path: "speed/" + metricsToday, body: strings.Replace(good, "0.0.176", "0.0.0-dev", 1), want: http.StatusBadRequest},
		{name: "big body", path: "speed/" + metricsToday, body: good + strings.Repeat(" ", metrics.MaxBody), want: http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newReportFixture(t)
			assert.Equal(t, tt.want, f.putDay(tt.path, metricsIP, tt.body))
		})
	}
}

func TestABannedIPSendsNoSpeedDay(t *testing.T) {
	f := newReportFixture(t)
	f.writeBans(t, "ip "+metricsIP+"\n")

	assert.Equal(t, http.StatusForbidden, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(1), 5)))
	assert.Empty(t, f.storedDays(t))
}

func TestSpeedDayLimitsOfOneIP(t *testing.T) {
	f := newReportFixture(t)
	for n := range metricsNewIDs {
		require.Equal(t, http.StatusNoContent, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(n), 5)))
	}
	assert.Equal(t, http.StatusTooManyRequests, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(99), 5)))
	assert.Equal(t, http.StatusNoContent, f.putDay("speed/2027-01-14", metricsIP, speedDay(installID(3), 5)))
	assert.Equal(t, http.StatusNoContent, f.putDay("speed/"+metricsToday, "203.0.113.6", speedDay(installID(99), 5)))

	big := wideDay(installID(3))
	fits := metricsDailySize / len(big)
	for range fits - 1 {
		require.Equal(t, http.StatusNoContent, f.putDay("speed/"+metricsToday, metricsIP, big))
	}
	f.putDay("speed/"+metricsToday, metricsIP, big)
	assert.Equal(t, http.StatusTooManyRequests, f.putDay("speed/"+metricsToday, metricsIP, big))
	assert.Equal(t, http.StatusNoContent, f.putDay("speed/"+metricsToday, "203.0.113.6", big))

	for range metricsHourly {
		f.putDay("speed/"+metricsToday, metricsIP, "{}")
	}
	assert.Equal(t, http.StatusTooManyRequests, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(3), 5)))
}

func TestFullMetricsStorageTakesOnlyReplacements(t *testing.T) {
	f := newReportFixture(t)
	f.relay.metrics.quota = 2 * metricsBlock
	for n := range 2 {
		require.Equal(t, http.StatusNoContent, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(n), 5)))
	}

	assert.Equal(t, http.StatusInsufficientStorage, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(2), 5)))
	assert.Equal(t, http.StatusNoContent, f.putDay("speed/"+metricsToday, metricsIP, speedDay(installID(1), 6)))
}

func TestSpeedDaysNeedAnAdminToRead(t *testing.T) {
	f := newReportFixture(t)
	for _, path := range []string{"/v1/metrics/speed", "/v1/metrics/speed/" + metricsToday} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+f.studio)
		assert.Equal(t, http.StatusUnauthorized, f.serve(req).Code, path)
	}
	assert.Empty(t, f.storedDay(t, metricsToday))
}

func TestSpeedDaysAreReadAgainAtStartAndGoAfter90Days(t *testing.T) {
	f := newReportFixture(t)
	for _, day := range []string{"2027-01-14", metricsToday} {
		require.Equal(t, http.StatusNoContent, f.putDay("speed/"+day, metricsIP, speedDay(installID(1), 5)))
	}
	before := f.storedDays(t)
	var err error
	f.relay.metrics, err = openMetrics(f.relay.metrics.dir, metricsQuotaMiB<<20)
	require.NoError(t, err)
	assert.Equal(t, before, f.storedDays(t))
	assert.Equal(t, int64(2*metricsBlock), f.relay.metrics.used)

	f.now = f.now.AddDate(0, 0, 89)
	f.relay.housekeep(f.now)
	assert.Equal(t, before[1:], f.storedDays(t))
	assert.NoDirExists(t, filepath.Join(f.relay.metrics.dir, "speed", "2027-01-14"))
	assert.Equal(t, int64(metricsBlock), f.relay.metrics.used)
}

func TestStatsCountInstallsThatSentSpeedDays(t *testing.T) {
	f := newReportFixture(t)
	require.Equal(t, http.StatusNoContent, f.putDay("speed/2027-01-14", metricsIP, speedDay(installID(1), 5)))
	require.Equal(t, http.StatusNoContent, f.putDay("speed/2027-01-10", metricsIP, speedDay(installID(1), 5)))
	require.Equal(t, http.StatusNoContent, f.putDay("speed/2027-01-10", metricsIP, speedDay(installID(2), 5)))
	var out bytes.Buffer

	require.NoError(t, statsCommand([]string{"-tokens", f.relay.tokens.path, "-metrics", f.relay.metrics.dir}, f.now.Add(time.Hour), &out))

	assert.Contains(t, out.String(), "speed days in 1 / 7 / 30 days 1 / 2 / 2 installs, 0.0 MiB\n")
}
