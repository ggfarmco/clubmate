package main

import (
	"cmp"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRecordKeepsItsJSON(t *testing.T) {
	t.Parallel()
	golden := filepath.Join("testdata", "record_flat.json")
	var filled record
	n := 0
	fill(t, reflect.ValueOf(&filled).Elem(), "record", &n)
	raw, err := json.MarshalIndent(filled, "", "  ")
	require.NoError(t, err)
	if flag.Lookup("update").Value.String() == "true" {
		require.NoError(t, os.WriteFile(golden, append(raw, '\n'), 0o644))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(raw))
	var loaded record
	require.NoError(t, json.Unmarshal(want, &loaded))
	assert.Equal(t, filled, loaded)
}

func TestSessionInfoOuterFieldsWin(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(sessionInfo{
		record: &record{Calls: []*callHold{{Tool: "stored"}}},
		Calls:  []callView{{Tool: "shown"}},
	})
	require.NoError(t, err)
	var got struct {
		Calls []map[string]any `json:"calls"`
	}
	require.NoError(t, json.Unmarshal(raw, &got))
	require.Len(t, got.Calls, 1)
	assert.Equal(t, "shown", got.Calls[0]["tool"])
}

func fill(t *testing.T, v reflect.Value, name string, n *int) {
	t.Helper()
	switch v.Interface().(type) {
	case time.Time:
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
		return
	case json.RawMessage:
		v.SetBytes([]byte(`"` + name + `"`))
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(name)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		*n++
		v.SetInt(int64(*n))
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(t, v.Elem(), name, n)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(t, v.Index(0), name, n)
	case reflect.Map:
		key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(t, key, name, n)
		fill(t, value, name, n)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, value)
	case reflect.Struct:
		fields := slices.DeleteFunc(reflect.VisibleFields(v.Type()), func(f reflect.StructField) bool {
			return f.Anonymous || !f.IsExported() || f.Tag.Get("json") == "-"
		})
		slices.SortFunc(fields, func(a, b reflect.StructField) int { return cmp.Compare(a.Name, b.Name) })
		for _, f := range fields {
			fill(t, v.FieldByIndex(f.Index), f.Name, n)
		}
	default:
		t.Fatalf("no value for %s of kind %s", name, v.Kind())
	}
}
