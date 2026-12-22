package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const dummySecret = "dummy-value-0123456789"

func (ta *testApp) secrets(values string, answer func(text string) (string, error)) {
	ta.h.mu.Lock()
	ta.h.mask = answer
	ta.h.mu.Unlock()
	ta.busEvent(ta.t.Context(), nil, "", pluginsdk.Event{Topic: secretsapi.TopicChanged, Payload: []byte(`{"values":` + values + `}`)})
}

func maskDummy(text string) (string, error) {
	return strings.ReplaceAll(text, dummySecret, "‹GH_TOKEN›"), nil
}

func TestAFactIsStoredMasked(t *testing.T) {
	a := newTestApp(t)
	a.secrets("1", maskDummy)

	out := a.write("", map[string]any{"key": "token", "scope": "user", "type": "project", "title": "T " + dummySecret, "description": "D " + dummySecret, "body": "B " + dummySecret})
	applied, err := a.apply(applyArgs{Ops: []noteOp{putOp("fa_dev", Note{ID: "fn_a", Text: "N " + dummySecret, Prev: "P " + dummySecret})}, Meta: "M " + dummySecret})

	require.NoError(t, err)
	assert.Equal(t, []string{"T ‹GH_TOKEN›", "D ‹GH_TOKEN›", "B ‹GH_TOKEN›"}, []string{out.Fact.Title, out.Fact.Description, out.Fact.Body})
	note := applied.Notes["fa_dev"][0]
	assert.Equal(t, []string{"N ‹GH_TOKEN›", "P ‹GH_TOKEN›", "M ‹GH_TOKEN›"}, []string{note.Text, note.Prev, applied.Meta})
}

func TestAWriteNeedsNoSecretsPluginWithNoValues(t *testing.T) {
	a := newTestApp(t)
	asked := 0
	failed := func(err error) func(string) (string, error) {
		return func(text string) (string, error) {
			if text != "" {
				asked++
			}
			return "", err
		}
	}
	a.secrets("0", failed(errors.New("no answer")))
	a.write("", writeArgsFor("one", "user", "Alpha words"))
	assert.Zero(t, asked)

	a.secrets("1", failed(&jsonrpc2.Error{Code: -32004}))
	a.write("", writeArgsFor("two", "user", "Beta sentence"))
	assert.Equal(t, 1, asked)

	for _, err := range []error{errors.New("no answer"), &jsonrpc2.Error{Code: contract.CodePluginUnavailable}} {
		a.secrets("1", failed(err))
		require.ErrorIs(t, a.run(cmdid.MemoryWrite, "", writeArgsFor("three", "user", "Gamma phrase"), nil), errNoMask)
	}
}
