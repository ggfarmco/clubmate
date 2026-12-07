package macui_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type latencyMark struct {
	Name string  `json:"name"`
	At   float64 `json:"at"`
}

type latencySample struct {
	Input string        `json:"input"`
	Marks []latencyMark `json:"marks"`
}

func (in *instance) latency() []latencySample {
	in.t.Helper()
	var samples []latencySample
	in.json(&samples, "ui", "latency")
	return samples
}

func localStateFirst(samples []latencySample) bool {
	for _, s := range samples {
		local := slices.IndexFunc(s.Marks, func(m latencyMark) bool { return m.Name == "container" })
		if local < 0 {
			continue
		}
		return !slices.ContainsFunc(s.Marks[:local], func(m latencyMark) bool { return strings.HasPrefix(m.Name, "slot ") })
	}
	return false
}

func TestAPickedSessionAndANewSessionShowBeforeThePluginAnswers(t *testing.T) {
	in := start(t, "macui-latency", permissionScript)
	in.focusPlugin("agents", "agents.sidebar")
	spawn := func(prompt string) string {
		var spawned struct {
			Session string `json:"session"`
		}
		in.json(&spawned, "agent", "spawn", prompt)
		require.NotEmpty(t, spawned.Session)
		in.eventually(prompt+" is done", func() bool {
			return slices.ContainsFunc(in.sessions(), func(s session) bool { return s.ID == spawned.Session && s.Status == "done" })
		})
		return spawned.Session
	}
	first, second := spawn("Hello"), spawn("Hello again")
	in.pointer("click", "sessions#"+first)
	in.eventually("the first session shows", func() bool { return in.snapshot().main().partOf("agents:session/"+first) != nil })
	in.latency()

	in.pointer("click", "sessions#"+second)

	in.eventually("the second session shows", func() bool { return in.snapshot().main().partOf("agents:session/"+second) != nil })
	require.True(t, localStateFirst(in.latency()), "the part changed only after a plugin tree arrived")

	in.pointer("click", "sessions#"+first)

	in.eventually("the first session shows again with its transcript", func() bool {
		w := in.snapshot().main()
		return w.partOf("agents:session/"+first) != nil && w.has(first+"/composer/0") && !w.has(second+"/composer/0")
	})
	in.latency()
	before := len(in.sessions())

	in.key("cmd+n")

	in.eventually("the new session exists", func() bool { return len(in.sessions()) == before+1 })
	require.True(t, localStateFirst(in.latency()), "the new session's part opened only after a plugin tree arrived")
}
