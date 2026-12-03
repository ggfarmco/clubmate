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

func windowedList(ids []int) sdui.Node {
	items := make([]sdui.Item, len(ids))
	for i, n := range ids {
		items[i] = sdui.Item{ID: "i" + strconv.Itoa(n), Label: "item"}
	}
	list := sdui.List("jobs", items, "")
	list.Props["windowed"] = true
	list.Props["more"] = "showMore"
	return list
}

func TestWindowSendsOnlyTheTailOfATranscript(t *testing.T) {
	s := internalsdui.NewScreenStore()
	c := openWindow(t, s, internalsdui.OpenOpts{})
	renderList(t, s, windowedLog(messageIDs(0, 200)))
	c.next()
	c.assertRows("m140", "m199", 60)
	assert.Equal(t, map[string]any{"windowed": true, "total": 200.0, "hasBefore": true, "hasAfter": false}, c.node().Props)
}

func TestTrimShrinksTheWindow(t *testing.T) {
	s := internalsdui.NewScreenStore()
	c := openWindow(t, s, internalsdui.OpenOpts{})
	renderList(t, s, windowedLog(messageIDs(0, 200)))
	c.next()
	c.ask(internalsdui.WindowRequest{Node: "log", Trim: &internalsdui.Trim{Before: 20}})
	c.next()
	c.assertRows("m160", "m199", 40)
	c.ask(internalsdui.WindowRequest{Node: "log", Trim: &internalsdui.Trim{After: 10}})
	c.next()
	c.assertRows("m160", "m189", 30)
	renderList(t, s, windowedLog(messageIDs(0, 205)))
	c.next()
	c.assertRows("m160", "m189", 30)
	c.ask(internalsdui.WindowRequest{Node: "log", Tail: true})
	c.next()
	c.assertRows("m145", "m204", 60)
}

func TestTailWindowFollowsNewRows(t *testing.T) {
	s := internalsdui.NewScreenStore()
	sliding := openWindow(t, s, internalsdui.OpenOpts{})
	extended := openWindow(t, s, internalsdui.OpenOpts{})
	renderList(t, s, windowedLog(messageIDs(0, 200)))
	sliding.next()
	extended.next()
	extended.ask(internalsdui.WindowRequest{Node: "log", Before: 10})
	extended.next()
	renderList(t, s, windowedLog(messageIDs(0, 205)))
	sliding.next()
	extended.next()
	sliding.assertRows("m145", "m204", 60)
	extended.assertRows("m130", "m204", 75)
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

func TestChangeOutsideTheWindowSendsOnlyTotal(t *testing.T) {
	s := internalsdui.NewScreenStore()
	c := openWindow(t, s, internalsdui.OpenOpts{})
	renderList(t, s, windowedList(messageIDs(0, 150)))
	full := c.next()
	rev := renderList(t, s, windowedList(messageIDs(0, 151)))
	patch := c.next()
	assert.Equal(t, []int64{full.Rev, rev.N}, []int64{patch.Base, patch.Rev})
	assert.Equal(t, []sdui.Op{{Op: "set", ID: "jobs", Props: map[string]json.RawMessage{"total": json.RawMessage("151")}}}, patch.Ops)
}

func TestListWindowAtTheTopKeepsItsSize(t *testing.T) {
	s := internalsdui.NewScreenStore()
	c := openWindow(t, s, internalsdui.OpenOpts{})
	renderList(t, s, windowedList(messageIDs(0, 150)))
	c.next()
	c.assertRows("i0", "i99", 100)
	assert.NotContains(t, c.node().Props, "more")
	assert.True(t, c.ask(internalsdui.WindowRequest{Node: "jobs", After: 80}))
	c.next()
	assert.Equal(t, "showMore", c.node().Props["more"])
	c.ask(internalsdui.WindowRequest{Node: "jobs", Trim: &internalsdui.Trim{After: 30}})
	c.next()
	renderList(t, s, windowedList(append([]int{500}, messageIDs(0, 150)...)))
	c.next()
	c.assertRows("i500", "i118", 120)
}

func TestTreeWindowKeepsWholeBranches(t *testing.T) {
	s := internalsdui.NewScreenStore()
	c := openWindow(t, s, internalsdui.OpenOpts{})
	items := make([]sdui.TreeItem, 101)
	for i := range items {
		id := strconv.Itoa(i)
		items[i] = sdui.TreeItem{ID: "dir" + id, Label: "dir", Expanded: true, Children: []sdui.TreeItem{{ID: "file" + id, Label: "file"}}}
	}
	tree := sdui.Tree("files", items, "")
	tree.Props["windowed"] = true
	renderList(t, s, tree)
	c.next()
	c.assertRows("dir0", "dir99", 100)
	assert.Contains(t, string(c.tree.JSON()), `"file99"`)
	assert.Equal(t, 101.0, c.node().Props["total"])
}

func TestRemovedAnchorMovesToTheNearestRow(t *testing.T) {
	s := internalsdui.NewScreenStore()
	held := openWindow(t, s, internalsdui.OpenOpts{Windows: map[string]internalsdui.Window{"log": {From: "m50", To: "m59"}}})
	unknown := openWindow(t, s, internalsdui.OpenOpts{Windows: map[string]internalsdui.Window{"log": {From: "gone", To: "lost"}}})
	renderList(t, s, windowedLog(messageIDs(0, 200)))
	held.next()
	unknown.next()
	held.assertRows("m50", "m59", 10)
	unknown.assertRows("m140", "m199", 60)
	renderList(t, s, windowedLog(append(messageIDs(0, 50), append(messageIDs(51, 59), messageIDs(60, 200)...)...)))
	held.next()
	held.assertRows("m51", "m58", 8)
	renderList(t, s, sdui.VStack(sdui.Text("no log")))
	held.next()
	renderList(t, s, windowedLog(append(messageIDs(0, 50), append(messageIDs(52, 59), messageIDs(60, 200)...)...)))
	held.next()
	held.assertRows("m52", "m58", 7)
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

func TestTranscriptWindowWidensToItsAnchor(t *testing.T) {
	s := internalsdui.NewScreenStore()
	c := openWindow(t, s, internalsdui.OpenOpts{})
	log := windowedLog(messageIDs(0, 200))
	log.Props["anchor"] = "m100"
	renderList(t, s, log)
	c.next()
	c.assertRows("m100", "m199", 100)
	c.ask(internalsdui.WindowRequest{Node: "log", Trim: &internalsdui.Trim{Before: 10}})
	c.next()
	log = windowedLog(messageIDs(0, 201))
	log.Props["anchor"] = "m100"
	renderList(t, s, log)
	c.next()
	c.assertRows("m110", "m200", 91)
	log.Props["anchorRev"] = 1
	renderList(t, s, log)
	c.next()
	c.assertRows("m100", "m200", 101)
}

func TestWindowedScreenWithoutRowIDsIsRefused(t *testing.T) {
	log := windowedLog(messageIDs(0, 2))
	log.Children[1].ID = ""
	_, err := internalsdui.CompileScreen(sdui.Screen{Tree: log}, nil, nil)
	require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
	assert.ErrorContains(t, err, "child 1 (message)")
	delete(log.Props, "windowed")
	_, err = internalsdui.CompileScreen(sdui.Screen{Tree: log}, nil, nil)
	assert.NoError(t, err)
	log = windowedLog(messageIDs(0, 2))
	log.ID = ""
	_, err = internalsdui.CompileScreen(sdui.Screen{Tree: log}, nil, nil)
	assert.ErrorContains(t, err, "a windowed transcript needs an id")
}
