package pluginsdk

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

// The bus refuses an event over 64 KiB, and then a workspace with many tasks has no list at all.
func TestALongListOfActivitiesKeepsItsStart(t *testing.T) {
	list := make([]contract.Activity, 500)
	for i := range list {
		list[i] = contract.Activity{ID: "backlog:task/" + strconv.Itoa(i), Kind: contract.ActivityPage, Title: strings.Repeat("<ж>", 20), State: contract.StateDone, Word: "task"}
	}
	raw, err := activitiesEvent("prj_1", "backlog", list)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(raw), maxActivitiesSize)
	var sent contract.Activities
	require.NoError(t, json.Unmarshal(raw, &sent))
	require.NotEmpty(t, sent.List)
	assert.Equal(t, list[:len(sent.List)], sent.List)
	next, err := json.Marshal(list[len(sent.List)])
	require.NoError(t, err)
	assert.Greater(t, len(raw)+len(next)+1, maxActivitiesSize, "the list is as long as the event takes")
}
