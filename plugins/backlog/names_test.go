package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

func TestNamesGiveEachStatusOnce(t *testing.T) {
	b := newBacklog()
	b.store.h = &countingKV{data: map[string][]byte{}}
	for _, status := range []string{statusIdea, statusTodo, statusNotNow, statusTodo, statusTodo} {
		_, _, err := b.store.add(t.Context(), "w", Task{Title: "T", Description: "secret words", Status: status, Priority: priorityNormal})
		require.NoError(t, err)
	}
	for id, status := range map[int]string{4: statusDone, 5: statusWontDo} {
		_, _, err := b.store.mutate(t.Context(), "w", id, "", func(t *Task) error { t.Status = status; return nil })
		require.NoError(t, err)
	}

	got, err := b.namesCmd(t.Context(), "w")

	require.NoError(t, err)
	for i := range got.Items {
		assert.Positive(t, got.Items[i].At)
		got.Items[i].At = 0
	}
	assert.ElementsMatch(t, []contract.Name{
		{Activity: "backlog:task/1", Number: 1, Title: "T", State: "Idea"},
		{Activity: "backlog:task/2", Number: 2, Title: "T"},
		{Activity: "backlog:task/3", Number: 3, Title: "T", State: "Not now", Ended: true, Parked: true},
		{Activity: "backlog:task/4", Number: 4, Title: "T", State: "Done", Ended: true},
		{Activity: "backlog:task/5", Number: 5, Title: "T", State: "Won't do", Ended: true, Parked: true},
	}, got.Items)
}
