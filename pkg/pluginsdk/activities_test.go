package pluginsdk_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func TestPublishActivitiesDedupesAndCaps(t *testing.T) {
	var mu sync.Mutex
	var published []contract.Activities
	core := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		if req.Method != "bus.publish" {
			return nil, nil
		}
		var p struct {
			Payload contract.Activities `json:"payload"`
		}
		if err := json.Unmarshal(*req.Params, &p); err != nil {
			return nil, err
		}
		mu.Lock()
		published = append(published, p.Payload)
		mu.Unlock()
		return map[string]any{"seq": 1}, nil
	})
	coreSide, pluginSide := net.Pipe()
	conn := jsonrpc2.NewConn(t.Context(), jsonrpc2.NewPlainObjectStream(coreSide), jsonrpc2.AsyncHandler(core))
	t.Cleanup(func() { conn.Close() })
	ready := make(chan *pluginsdk.Host, 1)
	go func() {
		_ = pluginsdk.RunConn(t.Context(), pluginSide, pluginsdk.Plugin{Init: func(_ context.Context, h *pluginsdk.Host) error {
			ready <- h
			return nil
		}})
	}()
	require.NoError(t, conn.Call(t.Context(), "plugin.initialize", map[string]any{"protocol": 1, "pluginId": "x"}, nil))
	h := <-ready
	list := []contract.Activity{{ID: "x:a"}, {ID: "x:a", Title: "again"}}
	for i := range contract.MaxActivities + 5 {
		list = append(list, contract.Activity{ID: fmt.Sprintf("x:%d", i)})
	}

	require.NoError(t, pluginsdk.PublishActivities(t.Context(), h, "prj_1", "x", list))
	require.NoError(t, pluginsdk.PublishActivities(t.Context(), h, "prj_1", "x", list))

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, published, 1)
	assert.Len(t, published[0].List, contract.MaxActivities)
	assert.Equal(t, contract.Activity{ID: "x:a"}, published[0].List[0])
	assert.Equal(t, "x:0", published[0].List[1].ID)
}
