package storecontract

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	Dir         = "../../client/StoreContract/Fixtures"
	Time        = "2026-10-30T09:41:00Z"
	driftFormat = "%s drifted from what the Mac sends; run: go test %s -update"
)

var timeRe = regexp.MustCompile(`"\d{4}-\d{2}-\d{2}T[0-9:.]+(Z|[+-]\d{2}:\d{2})"`)

func Scrub(t *testing.T, raw []byte, patterns map[*regexp.Regexp]string) []byte {
	t.Helper()
	text := timeRe.ReplaceAllString(string(raw), `"`+Time+`"`)
	for re, with := range patterns {
		text = re.ReplaceAllString(text, with)
	}
	return Indent(t, []byte(text))
}

func Indent(t *testing.T, raw []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, json.Indent(&out, raw, "", "  "))
	out.WriteByte('\n')
	return out.Bytes()
}

func Marshal(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return Indent(t, raw)
}

func Updating() bool {
	f := flag.Lookup("update")
	return f != nil && f.Value.String() == "true"
}

func CheckSlots(t *testing.T, pkg, name, section string, got []byte) {
	t.Helper()
	slot := func(view json.RawMessage) string {
		var v struct {
			Slot string `json:"slot"`
		}
		require.NoError(t, json.Unmarshal(view, &v))
		return v.Slot
	}
	mine := func(view json.RawMessage) bool { return strings.HasPrefix(slot(view), section+".") }
	var views []json.RawMessage
	require.NoError(t, json.Unmarshal(got, &views))
	for _, view := range views {
		require.True(t, mine(view), "slot view %s is not of section %q", slot(view), section)
	}
	if raw, err := os.ReadFile(filepath.Join(Dir, name)); err == nil {
		var kept []json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &kept))
		views = append(views, slices.DeleteFunc(kept, mine)...)
	}
	slices.SortStableFunc(views, func(a, b json.RawMessage) int { return strings.Compare(slot(a), slot(b)) })
	Check(t, pkg, name, Marshal(t, views))
}

func Check(t *testing.T, pkg, name string, got []byte) {
	t.Helper()
	path := filepath.Join(Dir, name)
	if Updating() {
		require.NoError(t, os.MkdirAll(Dir, 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o600))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got), driftFormat, name, pkg)
}
