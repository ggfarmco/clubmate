package metrics

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testID = "0123456789abcdef0123456789abcdef"

func TestBucket(t *testing.T) {
	for ms, want := range map[float64]int{0: 0, 1: 0, 100: 54, 200: 62, 1e9: 136} {
		assert.Equal(t, want, Bucket(ms), "%v ms", ms)
	}
}

func TestQuantile(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var before, after, one Hist
	for range 10_000 {
		ms := 80 * math.Exp(.4*r.NormFloat64())
		before.Add(map[int]int{Bucket(ms): 1})
		after.Add(map[int]int{Bucket(ms * 1.2): 1})
	}
	for _, p := range []float64{.5, .95} {
		assert.InDelta(t, 1.2, after.Quantile(p)/before.Quantile(p), .03)
	}
	one.Add(map[int]int{54: 1})
	assert.Equal(t, 54, Bucket(one.Quantile(.5)))
}

func TestReadDay(t *testing.T) {
	day, err := ReadDay("testdata/day.json")
	require.NoError(t, err)
	assert.Equal(t, "2026-12-20", day.Day)
	assert.Equal(t, Row{Version: "0.0.176", Action: "screen.backlog.left", Level: 1, Count: 2}, day.Rows[1])

	for name, body := range map[string]string{
		"damaged":      `{"v":1,"day":"2026-12-20","rows":[`,
		"newer format": `{"v":2,"day":"2026-12-20","rows":[]}`,
		"bad bucket":   `{"v":1,"day":"2026-12-20","rows":[{"version":"1.0.0","action":"input","level":1,"buckets":{"137":1}}]}`,
	} {
		path := filepath.Join(t.TempDir(), "day.json")
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		_, err := ReadDay(path)
		assert.Error(t, err, name)
	}
}

func TestDocumentLeavesOutUnknownNames(t *testing.T) {
	input := Row{Version: "0.0.176", Action: "input", Level: 1, Buckets: map[int]int{10: 4, 9: 1}}
	doc, unknown := NewDocument(testID, "27", "m5", DayFile{Rows: []Row{
		{Version: "0.0.176", Action: "screen.secret-project.kept", Level: 1, Count: 1},
		{Version: "0.0.0-dev", Action: "input", Level: 1, Count: 1},
		input,
	}})
	assert.Equal(t, []string{"screen.secret-project.kept"}, unknown)

	body, err := doc.Encode()
	require.NoError(t, err)
	assert.Equal(t, `{"v":1,"id":"`+testID+`","os":"27","chip":"m5","rows":[
{"version":"0.0.176","action":"input","level":1,"buckets":{"9":1,"10":4}}
]}`, string(body))
}

func TestCheckShape(t *testing.T) {
	const row = `{"version":"0.0.176","action":"input","level":1,"count":1}`
	with := func(rows ...string) string {
		return `{"v":1,"id":"` + testID + `","os":"27","chip":"m5","rows":[` + strings.Join(rows, ",") + `]}`
	}
	change := func(old, next string) string { return strings.Replace(with(row), old, next, 1) }

	for name, body := range map[string]string{
		"unknown field":     change(`"level":1`, `"level":1,"path":"/x"`),
		"second value":      with(row) + `{}`,
		"level 4":           change(`"level":1`, `"level":4`),
		"bucket 137":        change(`"count":1`, `"buckets":{"137":1}`),
		"negative count":    change(`"count":1`, `"count":-1`),
		"both":              change(`"count":1`, `"count":1,"buckets":{"1":1}`),
		"neither":           change(`,"count":1`, ``),
		"a dev version":     change(`0.0.176`, `0.0.0-dev`),
		"no version":        change(`0.0.176`, `0.0.0`),
		"a name with words": change(`"input"`, `"My Project"`),
		"a readable id":     change(testID, `my-mac`),
		"4001 rows":         with(strings.Split(strings.Repeat(row+"\n", 4000)+row, "\n")...),
	} {
		_, err := CheckShape(KindSpeed, []byte(body))
		assert.Error(t, err, name)
	}

	doc, err := CheckShape(KindSpeed, []byte(change(`"input"`, `"screen.later-plugin.kept"`)))
	require.NoError(t, err)
	assert.Equal(t, "screen.later-plugin.kept", doc.Rows[0].Action)
	_, err = CheckShape("usage", []byte(with(row)))
	assert.ErrorIs(t, err, ErrUnknownKind)
}

func TestFullDayFits(t *testing.T) {
	var names []string
	require.NoError(t, json.Unmarshal(actionsJSON, &names))
	buckets := map[int]int{}
	for i := range 25 {
		buckets[90+i] = 1000 + i
	}
	var day DayFile
	for version := range 3 {
		for _, name := range names {
			for level := range MaxLevel + 1 {
				day.Rows = append(day.Rows, Row{Version: fmt.Sprintf("0.0.%d", 1000+version), Action: name, Level: level, Buckets: buckets})
			}
		}
	}
	doc, unknown := NewDocument(testID, "27", "m5", day)
	require.Empty(t, unknown)
	body, err := doc.Encode()
	require.NoError(t, err)
	assert.Less(t, len(body), MaxBody)
	_, err = CheckShape(KindSpeed, body)
	assert.NoError(t, err)
}
