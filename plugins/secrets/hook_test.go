package main

import (
	"encoding/json"
	"sync"

	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/secretsapi"
)

type hookFake struct {
	mu     sync.Mutex
	inputs []hookInput
	raw    []string
	reply  secretsapi.HookRan
	err    error
	during func()
}

func (e *testEnv) hook(output string) *hookFake {
	e.t.Helper()
	f := &hookFake{}
	f.says(output)
	e.h.on("hooks.run-secret", func(workspace string, raw json.RawMessage) (any, error) {
		var args secretsapi.HookRun
		require.NoError(e.t, json.Unmarshal(raw, &args))
		var in hookInput
		require.NoError(e.t, json.Unmarshal([]byte(args.Input), &in))
		f.mu.Lock()
		during := f.during
		if in.Event == secretsapi.HookRequested && during != nil {
			f.during = nil
			f.mu.Unlock()
			during()
			f.mu.Lock()
		}
		defer f.mu.Unlock()
		f.inputs, f.raw = append(f.inputs, in), append(f.raw, string(raw))
		if in.Event != secretsapi.HookRequested {
			return secretsapi.HookRan{}, nil
		}
		return f.reply, f.err
	})
	return f
}

func (f *hookFake) says(output string) {
	f.sets(secretsapi.HookRan{Ran: true, Output: output, Hash: "abc"}, nil)
}

func (f *hookFake) sets(reply secretsapi.HookRan, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply, f.err = reply, err
}

func (f *hookFake) got(event string) []hookInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []hookInput
	for _, in := range f.inputs {
		if in.Event == event {
			out = append(out, in)
		}
	}
	return out
}
