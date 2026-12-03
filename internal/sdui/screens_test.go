package sdui_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const (
	screenRoute = "cron.list"
	screenOwner = "cron"
)

var (
	regularEnv = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	listKey    = internalsdui.NewScreenKey(ws, screenRoute, nil)
)

func openList(t *testing.T, s *internalsdui.ScreenStore, opts internalsdui.OpenOpts) (*internalsdui.ScreenSub, bool) {
	t.Helper()
	opts.Owner = screenOwner
	if opts.Env == (sdui.Env{}) {
		opts.Env = regularEnv
	}
	sub, first := s.Open(listKey, opts)
	t.Cleanup(sub.Close)
	return sub, first
}

func renderList(t *testing.T, s *internalsdui.ScreenStore, tree sdui.Node) internalsdui.Rev {
	t.Helper()
	compiled, err := internalsdui.CompileScreen(sdui.Screen{Tree: tree, Meta: sdui.ScreenMeta{Title: "Jobs"}}, nil, nil)
	require.NoError(t, err)
	rev, err := s.Render(t.Context(), listKey, screenOwner, compiled)
	require.NoError(t, err)
	return rev
}

func nextFrame(t *testing.T, sub *internalsdui.ScreenSub) internalsdui.Frame {
	t.Helper()
	deadline := time.After(testutil.Timeout(5 * time.Second))
	for {
		select {
		case <-sub.Ready():
		case <-deadline:
			require.FailNow(t, "no frame")
		}
		if frame, ok := sub.Take(); ok {
			return frame
		}
	}
}

func ackedFrame(t *testing.T, sub *internalsdui.ScreenSub) internalsdui.Frame {
	t.Helper()
	frame := nextFrame(t, sub)
	sub.Ack(frame.Rev)
	return frame
}

func noFrame(t *testing.T, sub *internalsdui.ScreenSub) {
	t.Helper()
	testutil.Never(t, func() bool {
		_, ok := sub.Take()
		return ok
	}, 100*time.Millisecond)
}

func jobs(text string) sdui.Node {
	return sdui.VStack(sdui.Text(text))
}

func TestRenderWithoutASubscriberIsRefused(t *testing.T) {
	s := internalsdui.NewScreenStore()
	sub, _ := openList(t, s, internalsdui.OpenOpts{})
	sub.Close()
	_, err := s.Render(t.Context(), listKey, screenOwner, json.RawMessage(`{"tree":{"type":"empty","props":{"text":""}}}`))
	require.ErrorIs(t, err, internalsdui.ErrNotOpen)
	assert.Empty(t, s.OpenKeys(screenOwner))
}

func TestSecondSubscriberSharesTheInstance(t *testing.T) {
	s := internalsdui.NewScreenStore()
	one, first := openList(t, s, internalsdui.OpenOpts{})
	assert.True(t, first)
	rev := renderList(t, s, jobs("nightly"))
	full := ackedFrame(t, one)
	two, first := openList(t, s, internalsdui.OpenOpts{})
	assert.False(t, first)
	shared := ackedFrame(t, two)
	assert.Equal(t, rev.N, shared.Rev)
	assert.JSONEq(t, string(full.Tree), string(shared.Tree))
	assert.Equal(t, []internalsdui.ScreenKey{listKey}, s.OpenKeys(screenOwner))
}

func TestHaveOfTheCurrentViewAnswersSame(t *testing.T) {
	s := internalsdui.NewScreenStore()
	one, _ := openList(t, s, internalsdui.OpenOpts{})
	renderList(t, s, jobs("nightly"))
	full := ackedFrame(t, one)
	two, _ := openList(t, s, internalsdui.OpenOpts{Have: full.Hash})
	same := ackedFrame(t, two)
	assert.True(t, same.Same)
	assert.Empty(t, same.Tree)
	rev := renderList(t, s, jobs("weekly"))
	patch := ackedFrame(t, two)
	assert.Equal(t, same.Rev, patch.Base)
	assert.Equal(t, rev.N, patch.Rev)
	assert.NotEmpty(t, patch.Ops)
}

func TestHaveWithAnotherWindowGetsAFullTree(t *testing.T) {
	s := internalsdui.NewScreenStore()
	one, _ := openList(t, s, internalsdui.OpenOpts{})
	renderList(t, s, windowedLog(messageIDs(0, 200)))
	full := ackedFrame(t, one)
	anchored := func(from string) internalsdui.OpenOpts {
		return internalsdui.OpenOpts{Have: full.Hash, Windows: map[string]internalsdui.Window{"log": {From: from, To: "m199", Tail: true}}}
	}
	two, _ := openList(t, s, anchored("m120"))
	wider := ackedFrame(t, two)
	assert.False(t, wider.Same)
	assert.NotEmpty(t, wider.Tree)
	three, _ := openList(t, s, anchored("m140"))
	assert.True(t, ackedFrame(t, three).Same)
}

func TestRevKeepsGrowingAfterTheInstanceIsReopened(t *testing.T) {
	s := internalsdui.NewScreenStore()
	one, _ := openList(t, s, internalsdui.OpenOpts{})
	before := renderList(t, s, jobs("nightly"))
	one.Close()
	_, first := openList(t, s, internalsdui.OpenOpts{})
	assert.True(t, first)
	after := renderList(t, s, jobs("nightly"))
	assert.Equal(t, before.Epoch, after.Epoch)
	assert.Greater(t, after.N, before.N)
}

func TestEveryNewRevSendsAFrame(t *testing.T) {
	s := internalsdui.NewScreenStore()
	sub, _ := openList(t, s, internalsdui.OpenOpts{})
	compact := func(text string) sdui.Node {
		narrow := sdui.Text(text)
		narrow.When = &sdui.When{Width: "compact"}
		return sdui.VStack(sdui.Text("jobs"), narrow)
	}
	renderList(t, s, compact("one"))
	full := ackedFrame(t, sub)
	assert.NotContains(t, string(full.Tree), "one")
	rev := renderList(t, s, compact("two"))
	patch := ackedFrame(t, sub)
	assert.Equal(t, full.Rev, patch.Base)
	assert.Equal(t, rev.N, patch.Rev)
	assert.Equal(t, full.Hash, patch.Hash)
	encoded, err := patch.AppendJSON(nil)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"ops":[]`)
}

func TestNextFrameWaitsForTheAck(t *testing.T) {
	s := internalsdui.NewScreenStore()
	sub, _ := openList(t, s, internalsdui.OpenOpts{})
	renderList(t, s, jobs("one"))
	full := nextFrame(t, sub)
	renderList(t, s, jobs("two"))
	last := renderList(t, s, jobs("three"))
	noFrame(t, sub)
	sub.Ack(full.Rev)
	patch := nextFrame(t, sub)
	assert.Equal(t, full.Rev, patch.Base)
	assert.Equal(t, last.N, patch.Rev)
}

func TestNextFrameWaitsForTheMinInterval(t *testing.T) {
	s := internalsdui.NewScreenStore()
	interval := 200 * time.Millisecond
	sub, _ := openList(t, s, internalsdui.OpenOpts{MinInterval: interval})
	renderList(t, s, jobs("one"))
	started := time.Now()
	ackedFrame(t, sub)
	renderList(t, s, jobs("two"))
	ackedFrame(t, sub)
	assert.GreaterOrEqual(t, time.Since(started), interval)
}

func TestOwnerStopMarksTheScreenStale(t *testing.T) {
	s := internalsdui.NewScreenStore()
	sub, _ := openList(t, s, internalsdui.OpenOpts{})
	renderList(t, s, jobs("nightly"))
	full := ackedFrame(t, sub)
	s.ClearOwner(screenOwner)
	stale := ackedFrame(t, sub)
	require.NotNil(t, stale.Stale)
	assert.True(t, *stale.Stale)
	assert.Equal(t, full.Rev, stale.Rev)
	assert.False(t, stale.Gone)
	s.MarkRunning(screenOwner)
	noFrame(t, sub)
	renderList(t, s, jobs("nightly"))
	fresh := ackedFrame(t, sub)
	require.NotNil(t, fresh.Stale)
	assert.False(t, *fresh.Stale)
	assert.Equal(t, full.Rev, fresh.Base)
}

func TestDroppedWorkspaceSendsGone(t *testing.T) {
	s := internalsdui.NewScreenStore()
	sub, _ := openList(t, s, internalsdui.OpenOpts{})
	renderList(t, s, jobs("nightly"))
	ackedFrame(t, sub)
	s.DropWorkspace(ws)
	assert.True(t, ackedFrame(t, sub).Gone)
	_, err := s.Render(t.Context(), listKey, screenOwner, json.RawMessage(`{"tree":{"type":"empty","props":{"text":""}}}`))
	require.ErrorIs(t, err, internalsdui.ErrUnknownWorkspace)
}

func TestUndeclaredParamIsRefused(t *testing.T) {
	def := internalsdui.ScreenDef{ID: "cron.job", Params: []string{"id"}}
	require.NoError(t, def.CheckParams(sdui.Params{"id": strings.Repeat("x", 256)}))
	assert.ErrorIs(t, def.CheckParams(sdui.Params{"name": "x"}), internalsdui.ErrScreenParams)
	assert.ErrorIs(t, def.CheckParams(sdui.Params{"id": strings.Repeat("x", 257)}), internalsdui.ErrScreenParams)
}

func TestOwnerThatRunsAgainGetsItsOpenScreensWithANewGen(t *testing.T) {
	s := internalsdui.NewScreenStore()
	events := make(chan internalsdui.ScreenEvent, 8)
	s.OnLifecycle(func(ev internalsdui.ScreenEvent) { events <- ev })
	gen := func() int64 {
		select {
		case ev := <-events:
			return ev.Gen
		case <-time.After(testutil.Timeout(3 * time.Second)):
			require.FailNow(t, "no lifecycle event")
			return 0
		}
	}
	openList(t, s, internalsdui.OpenOpts{})
	assert.Equal(t, int64(1), gen())
	s.MarkRunning(screenOwner)
	assert.Equal(t, int64(1), gen())
	s.ClearOwner(screenOwner)
	s.MarkRunning(screenOwner)
	assert.Equal(t, int64(2), gen())
}

func TestOpenedAndClosedGoInOrderWithAGenPerOpening(t *testing.T) {
	s := internalsdui.NewScreenStore()
	events := make(chan internalsdui.ScreenEvent, 8)
	s.OnLifecycle(func(ev internalsdui.ScreenEvent) { events <- ev })
	first, _ := openList(t, s, internalsdui.OpenOpts{})
	second, _ := openList(t, s, internalsdui.OpenOpts{})
	first.Close()
	second.Close()
	openList(t, s, internalsdui.OpenOpts{})
	want := []internalsdui.ScreenEvent{
		{Key: listKey, Owner: screenOwner, Gen: 1, Open: true},
		{Key: listKey, Owner: screenOwner, Gen: 1},
		{Key: listKey, Owner: screenOwner, Gen: 2, Open: true},
	}
	for _, w := range want {
		select {
		case got := <-events:
			assert.Equal(t, w, got)
		case <-time.After(testutil.Timeout(3 * time.Second)):
			require.FailNow(t, "no lifecycle event", "want %+v", w)
		}
	}
}
