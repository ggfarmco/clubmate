package rpc

import (
	"clubmate/internal/access"
	"clubmate/pkg/contract"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPluginReceiptsAreSeparateAcrossDevices(t *testing.T) {
	r := request{by: contract.Subject{Kind: contract.KindApp, Person: contract.PersonOwner, Device: "phone"}, id: "rq_1"}
	first := r.pluginID()
	require.Regexp(t, requestIDPattern, first)
	require.Equal(t, first, r.pluginID())
	r.generation = "one"
	key, plugin := r.deviceKey(), r.pluginID()
	r.generation = "two"
	require.NotEqual(t, key, r.deviceKey())
	require.NotEqual(t, plugin, r.pluginID())
	r.generation = ""
	r.by.Device = "pad"
	require.NotEqual(t, first, r.pluginID())
	device := r.pluginID()
	r.by.Person = "visitor"
	require.NotEqual(t, device, r.pluginID(), "two people")
	r.by.Person = contract.PersonOwner
	r.by.Local = true
	require.Equal(t, r.id, r.pluginID())
	r.id = first
	require.NotEqual(t, first, r.pluginID())
	r.id = ""
	require.Empty(t, r.pluginID())
}

func TestEveryRemoteMethodAndTopicNamesARight(t *testing.T) {
	for _, entries := range []map[string]string{farMethods, farTopics} {
		require.NotEmpty(t, entries)
		for name, right := range entries {
			require.NotEmpty(t, right, name)
			require.True(t, access.KnownRight(right), name)
		}
	}
}
