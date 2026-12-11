package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/pluginsdk"
)

func TestContextEventsRouteByNodeNotSidebar(t *testing.T) {
	t.Parallel()
	for node, want := range map[string]bool{"agt_1/context": true, "agt_1/context/toggle": true, "sessions": false, "agt_1/contextual": false} {
		_, ok := isContextEvent(pluginsdk.UIEvent{NodeID: node, Action: actExpand})
		assert.Equal(t, want, ok, node)
	}
}
