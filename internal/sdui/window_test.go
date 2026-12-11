package sdui_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

type windowClient struct {
	t    *testing.T
	sub  *internalsdui.ScreenSub
	tree *sdui.Keyed
}

func openWindow(t *testing.T, s *internalsdui.ScreenStore, opts internalsdui.OpenOpts) *windowClient {
	t.Helper()
	sub, _ := openList(t, s, opts)
	return &windowClient{t: t, sub: sub}
}

func (c *windowClient) next() internalsdui.Frame {
	c.t.Helper()
	frame := ackedFrame(c.t, c.sub)
	var err error
	if len(frame.Tree) > 0 {
		c.tree, err = sdui.IndexKeyed(frame.Tree)
	} else if len(frame.Ops) > 0 {
		c.tree, err = sdui.Apply(c.tree, frame.Ops)
	}
	require.NoError(c.t, err)
	return frame
}

func (c *windowClient) ask(r internalsdui.WindowRequest) bool {
	c.t.Helper()
	more, err := c.sub.Window(r)
	require.NoError(c.t, err)
	return more
}

func (c *windowClient) node() sdui.Node {
	c.t.Helper()
	var n sdui.Node
	require.NoError(c.t, json.Unmarshal(c.tree.JSON(), &n))
	return n
}

func (c *windowClient) assertRows(first, last string, count int) {
	c.t.Helper()
	n := c.node()
	var ids []string
	for _, ch := range n.Children {
		ids = append(ids, ch.ID)
	}
	for _, item := range anySlice(n.Props["items"]) {
		ids = append(ids, item.(map[string]any)["id"].(string))
	}
	require.Len(c.t, ids, count)
	assert.Equal(c.t, []string{first, last}, []string{ids[0], ids[count-1]})
}

func anySlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func messageIDs(from, to int) []int {
	ids := make([]int, 0, to-from)
	for i := from; i < to; i++ {
		ids = append(ids, i)
	}
	return ids
}

func windowedLog(ids []int) sdui.Node {
	children := make([]sdui.Node, len(ids))
	for i, n := range ids {
		children[i] = sdui.Message("agent", "line "+strconv.Itoa(n), nil)
		children[i].ID = "m" + strconv.Itoa(n)
	}
	log := sdui.Transcript("log", children...)
	log.Props = map[string]any{"windowed": true, "more": "showEarlier"}
	return log
}

func TestTwoSubscribersKeepTheirOwnWindows(t *testing.T) {
	s := internalsdui.NewScreenStore()
	one := openWindow(t, s, internalsdui.OpenOpts{})
	two := openWindow(t, s, internalsdui.OpenOpts{})
	renderList(t, s, windowedLog(messageIDs(0, 200)))
	one.next()
	two.next()
	one.ask(internalsdui.WindowRequest{Node: "log", Before: 40})
	one.next()
	noFrame(t, two.sub)
	one.assertRows("m100", "m199", 100)
	two.assertRows("m140", "m199", 60)
}

func TestWindowRefusesABadRequest(t *testing.T) {
	s := internalsdui.NewScreenStore()
	c := openWindow(t, s, internalsdui.OpenOpts{})
	renderList(t, s, windowedLog(messageIDs(0, 2)))
	c.next()
	for name, r := range map[string]internalsdui.WindowRequest{
		"unknown node":   {Node: "other", Before: 1},
		"nothing asked":  {Node: "log"},
		"two asked":      {Node: "log", Before: 1, After: 1},
		"negative count": {Node: "log", Before: -1},
		"empty trim":     {Node: "log", Trim: &internalsdui.Trim{}},
	} {
		_, err := c.sub.Window(r)
		assert.ErrorIs(t, err, internalsdui.ErrWindow, name)
	}
	renderList(t, s, sdui.VStack(sdui.Text("no log")))
	c.next()
	_, err := c.sub.Window(internalsdui.WindowRequest{Node: "log", Before: 1})
	assert.ErrorIs(t, err, internalsdui.ErrWindow, "node no longer on the screen")
}
