package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func TestListCapped(t *testing.T) {
	e := newEnv(t)
	for i := range maxListed + 1 {
		e.doc(fmt.Sprintf("d%04d.md", i), "")
	}
	e.core.agentDocs = map[string][]string{"": {filepath.Join(e.dir, "d1999.md")}}

	got := e.list("")
	assert.Len(t, got.Docs, maxListed)
	assert.True(t, got.Truncated)
	assert.Equal(t, []string{"d1999.md", "d0000.md"}, rels(got)[:2])
}

func TestListIfNoneMatch(t *testing.T) {
	e := newEnv(t)
	a := e.doc("a.md", "")
	first := e.list("")
	require.NotEmpty(t, first.Etag)
	again := func() any {
		res, err := e.run(pluginsdk.CommandRun{ID: "docs.list", Args: e.args(map[string]any{"ifNoneMatch": first.Etag})})
		require.NoError(t, err)
		return res
	}

	assert.Equal(t, unchangedResult{Unchanged: true, Etag: first.Etag}, again())

	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(a, later, later))
	got, ok := again().(listResult)
	require.True(t, ok)
	assert.NotEqual(t, first.Etag, got.Etag)
	assert.Equal(t, []string{"a.md"}, rels(got))
}

func TestDocsSinceReturnsOnlyChanged(t *testing.T) {
	e := newEnv(t)
	a := e.doc("a.md", "")
	b := e.doc("b.md", "")
	since := func(cursor string) sinceResult {
		res, err := e.run(pluginsdk.CommandRun{ID: "docs.list", Args: e.args(map[string]any{"since": cursor})})
		require.NoError(t, err)
		got, ok := res.(sinceResult)
		require.True(t, ok)
		return got
	}
	full := since("")
	assert.Equal(t, []any{false, []string{"a.md", "b.md"}}, []any{full.Delta, rels(listResult{Docs: full.Docs})})

	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(a, later, later))
	touched := since(full.Cursor)
	assert.Equal(t, []any{true, []string{"a.md"}, []string{}, []string(nil)}, []any{touched.Delta, rels(listResult{Docs: touched.Docs}), touched.Removed, touched.Order})

	require.NoError(t, os.Remove(b))
	gone := since(touched.Cursor)
	assert.Equal(t, []any{[]listItem{}, []string{b}, []string{a}}, []any{gone.Docs, gone.Removed, gone.Order})
}

func (e *env) list(session string) listResult {
	e.t.Helper()
	args := map[string]any{}
	if session != "" {
		args["session"] = session
	}
	res, err := e.run(pluginsdk.CommandRun{ID: "docs.list", Args: e.args(args)})
	require.NoError(e.t, err)
	got, ok := res.(listResult)
	require.True(e.t, ok)
	return got
}

func (c *fakeCore) runAgentDocs(raw json.RawMessage) (any, error) {
	var args map[string]string
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}
	c.docsArgs = append(c.docsArgs, args)
	docs := []map[string]string{}
	for _, path := range c.agentDocs[args["session"]] {
		docs = append(docs, map[string]string{"path": path, "session": "s1", "at": "2026-11-01T09:00:00Z"})
	}
	return map[string]any{"docs": docs}, nil
}

func rels(r listResult) []string {
	out := make([]string, len(r.Docs))
	for i, d := range r.Docs {
		out[i] = d.Rel
	}
	return out
}
