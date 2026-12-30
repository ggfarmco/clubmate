package pluginsdk

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

// A plugin keeps state for an open screen in its draw and drops it in its closer. A close before the first draw is ready must not
// leave that state for ever.
func TestAScreenClosedDuringItsFirstDrawIsDroppedAfterTheDraw(t *testing.T) {
	const route = "test.screen"
	rt := &runtime{}
	rt.screens = screens{ctx: t.Context(), live: newLive()}
	h := &Host{screens: &rt.screens}
	drawing, draw, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	rt.screens.funcs = map[string]ScreenFunc{route: func(context.Context, ScreenRequest) (sdui.Screen, error) {
		close(drawing)
		<-draw
		return sdui.Screen{Tree: sdui.Text("ready")}, nil
	}}
	h.OnClose(route, func(context.Context, ScreenRequest) { close(closed) })

	open := sdui.ViewOpen{View: "v1", ScreenAt: sdui.ScreenAt{Workspace: "w1", Route: route}}
	rt.screens.live.join(open, nil)
	go func() { _, _ = h.openView(t.Context(), open) }()
	<-drawing
	raw, err := json.Marshal(sdui.ViewRef{View: open.View})
	if err != nil {
		t.Fatal(err)
	}
	msg := json.RawMessage(raw)
	rt.leaveView(t.Context(), &jsonrpc2.Request{Params: &msg})
	select {
	case <-closed:
		t.Fatal("the closer ran before the draw that keeps the state")
	case <-time.After(testutil.Timeout(50 * time.Millisecond)):
	}
	close(draw)
	select {
	case <-closed:
	case <-time.After(testutil.Timeout(10 * time.Second)):
		t.Fatal("the closer did not run after the draw")
	}
}
