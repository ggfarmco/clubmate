package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

func TestAGoodTurnOfAnySessionEndsTheStoredLimitOfItsRuntime(t *testing.T) {
	now := time.Now()
	refused, until := now.Add(-time.Hour), now.Add(10*time.Hour)
	for name, tc := range map[string]struct {
		limit  string
		served agentsapi.Served
		free   bool
	}{
		"a turn after the refusal":             {agentsapi.LimitWeekly, agentsapi.Served{Runtime: runtimeClaude, Model: "Haiku 5.5", Since: now}, true},
		"a turn that began before the refusal": {agentsapi.LimitWeekly, agentsapi.Served{Runtime: runtimeClaude, Model: "Haiku 5.5", Since: refused.Add(-time.Minute)}, false},
		"another runtime":                      {agentsapi.LimitWeekly, agentsapi.Served{Runtime: runtimeCodex, Since: now}, false},
		"another model than the limit names":   {"Fable", agentsapi.Served{Runtime: runtimeClaude, Model: "Opus 5.6", Since: now}, false},
		"the model that the limit names":       {"Fable", agentsapi.Served{Runtime: runtimeClaude, Model: "Fable 5.2", Since: now}, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, e, _ := handedOff(t, "fc_1")
			waits := agentsapi.Session{ID: oldSession, Status: statusError, LimitWait: &agentsapi.LimitWait{At: until, Name: tc.limit, Since: refused}}
			h.shows(waits)
			e.update("fs_1", func(st *runState) { st.Runtime = runtimeClaude })
			e.refresh(t.Context(), oldSession)
			require.False(t, e.Capacity(runtimeClaude).Free)

			e.busEvent(t.Context(), bus(agentsapi.TopicTurn, agentsapi.Turn{Workspace: "other", Session: "agt_other", Status: statusDone, Served: &tc.served}))
			assert.Equal(t, tc.free, e.Capacity(runtimeClaude).Free)

			again := newLocalExecutor(h, time.Now)
			t.Cleanup(again.close)
			require.NoError(t, again.load(t.Context()))
			again.update("fs_1", func(st *runState) { st.Runtime = runtimeClaude })
			again.refresh(t.Context(), oldSession)
			assert.Equal(t, tc.free, again.Capacity(runtimeClaude).Free, "after a restart")

			waits.LimitWait = &agentsapi.LimitWait{At: until, Name: tc.limit, Since: now.Add(time.Minute)}
			h.shows(waits)
			again.refresh(t.Context(), oldSession)
			assert.False(t, again.Capacity(runtimeClaude).Free, "a new refusal")
		})
	}
}
