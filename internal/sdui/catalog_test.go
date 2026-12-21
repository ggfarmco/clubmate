package sdui_test

import (
	"encoding/json"
	"flag"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

const sesID = "ses_0123456789abcdef"

func TestValidate(t *testing.T) {
	tests := []struct {
		name string
		node sdui.Node
		ok   bool
	}{
		{"list ok", sdui.List("t", []sdui.Item{{ID: "a", Label: "A"}}, "a"), true},
		{"list and tree pickLocal", sdui.VStack(sdui.WithPickLocal(sdui.List("l", []sdui.Item{{ID: "a", Label: "A"}}, "a")), sdui.WithPickLocal(sdui.Tree("t", nil, ""))), true},
		{"pickLocal not bool", sdui.Node{Type: "tree", ID: "t", Props: map[string]any{"items": []any{}, "pickLocal": "yes"}}, false},
		{"list with a marked row", sdui.WithPickLocal(sdui.List("l", []sdui.Item{{ID: "a", Label: "A"}}, "").WithMarked("a")), true},
		{"row with a lead but no older form", sdui.Node{Type: "list", ID: "l", Props: map[string]any{"items": []any{map[string]any{"id": "a", "label": "A", "lead": "23:45"}}}}, false},
		{"row with an excerpt but no older form", sdui.Node{Type: "list", ID: "l", Props: map[string]any{"items": []any{map[string]any{"id": "a", "label": "A", "excerpt": "text"}}}}, false},
		{"large header with a back control, a graph that fills", sdui.VStack(sdui.Header("#3", sdui.HeaderProps{Large: true, Back: &sdui.HeaderBack{ID: "back", Label: "Shop", Action: "back"}}), sdui.Graph("g", sdui.GraphProps{Fill: true, Full: true, FullBack: "Workflow"})), true},
		{"unknown type", sdui.Node{Type: "marquee"}, false},
		{"interactive without id", sdui.Button("", "New", "plus"), false},
		{"duplicate ids", sdui.VStack(sdui.Button("x", "A", ""), sdui.Button("x", "B", "")), false},
		{"bad surface id", sdui.Surface("../x"), false},
		{"good surface id", sdui.Surface(sesID), true},
		{"unknown prop", sdui.Node{Type: "text", Props: map[string]any{"text": "a", "color": "red"}}, false},
		{"missing prop", sdui.Node{Type: "list", ID: "l"}, false},
		{"bad enum", sdui.Badge("x", "pink"), false},
		{"split needs two children", sdui.Split("vertical", sdui.Text("a")), false},
		{"scroll needs one child", sdui.Node{Type: "scroll"}, false},
		{"unknown item field", sdui.Node{Type: "list", ID: "l", Props: map[string]any{"items": []any{map[string]any{"id": "a", "label": "A", "x": 1}}}}, false},
		{"tree nested", sdui.Tree("t", []sdui.TreeItem{{ID: "a", Label: "A", Children: []sdui.TreeItem{{ID: "b", Label: "B"}}}}, ""), true},
		{"tree bad nested", sdui.Node{Type: "tree", ID: "t", Props: map[string]any{"items": []any{map[string]any{"id": "a", "label": "A", "children": []any{map[string]any{"id": "b"}}}}}}, false},
		{"toggle false", sdui.Toggle("t", false), true},
		{"slot wait props", sdui.VStack(sdui.Header("S", sdui.HeaderProps{Status: "running", StatusTone: "neutral", Segments: []string{"waits for test slot", "3 min"}}), sdui.Node{Type: "toolCard", ID: "c", Props: map[string]any{"kind": "execute", "title": "make test", "statusWord": "waits for test slot", "statusIcon": "hourglass", "statusLine": "Waits for test slot", "slotWait": "Next in line · waited 3 min of 60", "slotHeld": map[string]any{"title": "One", "session": "agt_a", "rest": "make test · 6 min"}}}, sdui.WithTruncate(sdui.WithLines(sdui.MonoText("make test"), 1), sdui.TruncateMiddle), sdui.WithMono(sdui.TextField("f", "test", ""))), true},
		{"checkbox", sdui.Checkbox("t", "tests 3", true), true},
		{"radio", sdui.WithDisabled(sdui.WithAction(sdui.Radio("r", "hours", "For", true), "choice")), true},
		{"radio without on", sdui.Node{Type: "radio", ID: "r", Props: map[string]any{"value": "off"}}, false},
		{"choice ok", sdui.Choice("c", sdui.ChoiceProps{Style: "radio", Title: "Scope", Text: "Where?", Number: 1, Open: true, Options: []sdui.ChoiceOption{{Value: "a", Label: "A", Description: "first", Shortcut: "opt+1"}}, Other: &sdui.ChoiceOther{ID: "c/o", Label: "Other…"}}), true},
		{"choice with a quote, a server cursor and a kept Other", sdui.Choice("c", sdui.ChoiceProps{Style: "check", Title: "Next", Text: "Tick", Quote: "from the report", Note: "any", Summary: "3 offers", Cursor: "a", OpenAction: "move", Options: []sdui.ChoiceOption{{Value: "a", Label: "A", Hint: "1"}}, Other: &sdui.ChoiceOther{ID: "c/o", Label: "Other…", Hint: "o", On: true, Value: "x", Focus: 2}}), true},
		{"keys scope", sdui.WithPaneFocus(sdui.WithAction(sdui.Keys("k", []string{"j", "return"}, sdui.WithAccordion(sdui.Form("f", sdui.WithRows(sdui.Card("", "", sdui.WithHint(sdui.Button("b", "Later", ""), "l")))))), "key")), true},
		{"keys needs one child", sdui.Node{Type: "keys", ID: "k", Props: map[string]any{"keys": []any{"j"}}}, false},
		{"outlined badge and shortcut tab", sdui.VStack(sdui.WithOutline(sdui.Badge("3 open", "warning")), sdui.Tabs("t", []sdui.Item{{ID: "open", Label: "Open", Shortcut: "opt+o"}}, "open")), true},
		{"tree item with a faint detail", sdui.Tree("t", []sdui.TreeItem{{ID: "a", Label: "a", Detail: "b", DetailFaint: true, Badges: []sdui.HeaderBadge{{Text: "3 open", Tone: "warning", Outline: true}}}}, ""), true},
		{"fit scroll in a docked form", sdui.WithDock(sdui.Form("f", sdui.FitScroll(sdui.Text("a")))), true},
		{"form that needs an answer", sdui.WithNeedsAny(sdui.Form("f", sdui.Button("go", "Go", "")), []string{"a", "b"}), true},
		{"form needsAny with a non-string", sdui.Node{Type: "form", ID: "f", Props: map[string]any{"needsAny": []any{1}}}, false},
		{"choice bad style", sdui.Choice("c", sdui.ChoiceProps{Style: "dropdown"}), false},
		{"choice other without id", sdui.Node{Type: "choice", ID: "c", Props: map[string]any{"style": "check", "options": []any{}, "other": map[string]any{"label": "Other…"}}}, false},
		{"toggle bad style", sdui.Node{Type: "toggle", ID: "t", Props: map[string]any{"value": true, "style": "radio"}}, false},
		{"disabled checkbox", sdui.WithDisabled(sdui.Checkbox("t", "ads", true)), true},
		{"progress", sdui.Progress("p", 4, 15, "success"), true},
		{"progress negative", sdui.Progress("p", -1, 15, ""), false},
		{"tree item badges and changes", sdui.Tree("t", []sdui.TreeItem{{ID: "a", Label: "a.go", Badges: []sdui.HeaderBadge{{Text: "new", Tone: "success"}, {Text: "1", Tone: "warning"}}, Changes: &sdui.Changes{Added: 10}, Menu: []sdui.MenuEntry{{Action: "toggleReviewed", Label: "Mark reviewed", Key: "r"}}}}, ""), true},
		{"tree item changes without removed", sdui.Node{Type: "tree", ID: "t", Props: map[string]any{"items": []any{map[string]any{"id": "a", "label": "A", "changes": map[string]any{"added": 1}}}}}, false},
		{"menu key two letters", sdui.List("l", []sdui.Item{{ID: "a", Label: "A", Menu: []sdui.MenuEntry{{Action: "go", Label: "Go", Key: "rr"}}}}, ""), false},
		{"list nil items", sdui.List("l", nil, ""), true},
		{"json null items", sdui.Node{Type: "list", ID: "l", Props: map[string]any{"items": nil}}, true},
		{"empty item id", sdui.List("l", []sdui.Item{{ID: "", Label: "A"}}, ""), false},
		{"duplicate item ids", sdui.List("l", []sdui.Item{{ID: "a", Label: "A"}, {ID: "a", Label: "B"}}, ""), false},
		{"button with action", sdui.WithAction(sdui.Button("b", "Go", ""), "tab.open"), true},
		{"bad action", sdui.WithAction(sdui.Button("b", "Go", ""), "Bad Action"), false},
		{"action too long", sdui.WithAction(sdui.Button("b", "Go", ""), "a"+strings.Repeat("b", 64)), false},
		{"action on text", sdui.WithAction(sdui.Text("a"), "go"), false},
		{"tree muted", sdui.Tree("t", []sdui.TreeItem{{ID: "a", Label: "A", Muted: true}}, ""), true},
		{"tree item truncate", sdui.Tree("t", []sdui.TreeItem{{ID: "a", Label: "feat/a", Truncate: "middle"}}, ""), true},
		{"tabs item tone", sdui.Tabs("f", []sdui.Item{{ID: "a", Label: "Needs you", Badge: "3", Tone: "warning"}}, "a"), true},
		{"unknown item tone", sdui.Tabs("f", []sdui.Item{{ID: "a", Label: "A", Tone: "red"}}, "a"), false},
		{"unknown item truncate", sdui.List("l", []sdui.Item{{ID: "a", Label: "A", Truncate: "start"}}, ""), false},
		{"tree faint", sdui.Tree("t", []sdui.TreeItem{{ID: "a", Label: "detached · 03a9ff5f", Faint: true}}, ""), true},
		{"tree action", sdui.Tree("t", []sdui.TreeItem{{ID: "a", Label: "Show 25 more", Action: true}}, ""), true},
		{"text lines and tone", sdui.WithTone(sdui.WithLines(sdui.Text("a"), 3), "warning"), true},
		{"text one line", sdui.WithLines(sdui.Text("a"), 1), true},
		{"text lines zero", sdui.WithLines(sdui.Text("a"), 0), false},
		{"divider", sdui.Divider(), true},
		{"divider with children", sdui.Node{Type: "divider", Children: []sdui.Node{sdui.Text("a")}}, false},
		{"text bad tone", sdui.WithTone(sdui.Text("a"), "amber"), false},
		{"icon tone", sdui.WithTone(sdui.Icon("play.circle"), "accent"), true},
		{"icon bad tone", sdui.WithTone(sdui.Icon("play.circle"), "amber"), false},
		{"button overflow", sdui.WithOverflow(sdui.Button("b", "Delete", "")), true},
		{"button withForm", sdui.WithForm(sdui.Button("b", "Pick", "")), true},
		{"tree muted not bool", sdui.Node{Type: "tree", ID: "t", Props: map[string]any{"items": []any{map[string]any{"id": "a", "label": "A", "muted": "yes"}}}}, false},
		{"textField lines", sdui.WithLines(sdui.TextField("f", "", ""), 4), true},
		{"textField lines too small", sdui.WithLines(sdui.TextField("f", "", ""), 1), false},
		{"textField lines too large", sdui.WithLines(sdui.TextField("f", "", ""), 51), false},
		{"textField lines not a number", sdui.Node{Type: "textField", ID: "f", Props: map[string]any{"lines": "x"}}, false},
		{"select", sdui.Select("s", []sdui.Option{{Value: "a", Label: "A"}}, "a"), true},
		{"button variant, shortcut, disabled, icon only", sdui.WithIconOnly(sdui.WithDisabled(sdui.WithShortcut(sdui.WithVariant(sdui.Button("b", "Run", ""), sdui.VariantPrimary), "cmd+shift+r"))), true},
		{"button loading", sdui.WithLoading(sdui.Button("b", "Save", ""), "Saving…"), true},
		{"button with a popover form", sdui.WithPopover(sdui.Button("b", "Start", ""), sdui.Form("f", sdui.Button("go", "Go", ""))), true},
		{"button with a non-form child", sdui.Node{Type: "button", ID: "b", Props: map[string]any{"label": "Go"}, Children: []sdui.Node{sdui.Text("a")}}, false},
		{"text field drop", sdui.WithDrop(sdui.TextField("t", "", "Drop files")), true},
		{"field errors", sdui.Form("f", sdui.WithError(sdui.TextField("t", "", ""), "Title is empty"), sdui.WithError(sdui.Select("s", nil, ""), "Pick one")), true},
		{"button bad variant", sdui.WithVariant(sdui.Button("b", "Run", ""), "loud"), false},
		{"button bad shortcut", sdui.WithShortcut(sdui.Button("b", "Run", ""), "hyper+r"), false},
		{"header", sdui.Header("Nightly audit", sdui.HeaderProps{Icon: "clock", Meta: "every day", Badges: []sdui.HeaderBadge{{Text: "failed", Tone: "danger"}}}, sdui.Button("j/run", "Run now", "")), true},
		{"compact header of a column", sdui.Header("x", sdui.HeaderProps{Compact: true, Badges: []sdui.HeaderBadge{{Text: "needs you", Tone: "warning", Waits: true}}, Sessions: []sdui.HeaderSession{{ID: "s", Label: "Fix", Icon: "circle", Tone: "warning"}}, SessionsAction: "chatPick", SessionsNew: "chatNew"}, sdui.WithRest(sdui.Button("s/back", "Send back", ""))), true},
		{"header session without an id", sdui.Header("x", sdui.HeaderProps{Sessions: []sdui.HeaderSession{{Label: "Fix"}}}), false},
		{"list row with a dot", sdui.List("l", []sdui.Item{{ID: "a", Label: "a", Dot: "warning"}}, ""), true},
		{"list row with a bad dot", sdui.List("l", []sdui.Item{{ID: "a", Label: "a", Dot: "pink"}}, ""), false},
		{"header bad badge tone", sdui.Header("x", sdui.HeaderProps{Badges: []sdui.HeaderBadge{{Text: "a", Tone: "pink"}}}), false},
		{"header with a text child", sdui.Header("x", sdui.HeaderProps{}, sdui.Text("a")), false},
		{"header with a live filter field", sdui.Header("x", sdui.HeaderProps{}, sdui.WithLive(sdui.TextField("q", "", "Filter")), sdui.WithCopy(sdui.Button("c", "Copy", ""), "ls -la")), true},
		{"header editing its title in a form", sdui.Form("f", sdui.Header("Fix login", sdui.HeaderProps{Field: "title", Error: "Title is empty"})), true},
		{"header with an empty field", sdui.Node{Type: "header", Props: map[string]any{"title": "x", "field": ""}}, false},
		{"header with two text fields", sdui.Header("x", sdui.HeaderProps{}, sdui.TextField("a", "", ""), sdui.TextField("b", "", "")), false},
		{"button reserved shortcut", sdui.WithShortcut(sdui.Button("b", "Run", ""), "shift+return"), false},
		{"empty state with action", sdui.EmptyState("Nothing yet.", sdui.EmptyProps{Title: "No runs", Icon: "clock", Hint: "cm cron add", Action: &sdui.Node{Type: "button", ID: "run", Props: map[string]any{"label": "Run"}}}), true},
		{"document", sdui.Document("d", sdui.DocumentProps{HTML: "<p>a</p>", Path: "/r/a.md", Rev: 3, Size: sdui.SizeFit, Anchor: "intro"}), true},
		{"document without html", sdui.Node{Type: "document", ID: "d", Props: map[string]any{"path": "/r/a.md"}}, false},
		{"document bad size", sdui.Document("d", sdui.DocumentProps{HTML: "x", Size: "big"}), false},
		{"document artifact", sdui.Document("d", sdui.DocumentProps{HTML: "<html></html>", Kind: sdui.DocumentArtifact}), true},
		{"document artifact with a relative path", sdui.Document("d", sdui.DocumentProps{HTML: "<html></html>", Path: "out/report.html", Kind: sdui.DocumentArtifact}), false},
		{"document ask", sdui.Document("d", sdui.DocumentProps{HTML: "<p>a</p>", Kind: sdui.DocumentAsk, Ask: "{}", Action: "ask"}), true},
		{"document ask without its state", sdui.Document("d", sdui.DocumentProps{HTML: "<p>a</p>", Kind: sdui.DocumentAsk, Action: "ask"}), false},
		{"document ask state on a markdown document", sdui.Document("d", sdui.DocumentProps{HTML: "<p>a</p>", Ask: "{}", Action: "ask"}), false},
		{"document bad kind", sdui.Document("d", sdui.DocumentProps{HTML: "x", Kind: "x"}), false},
		{"document negative rev", sdui.Document("d", sdui.DocumentProps{HTML: "x", Rev: -1}), false},
		{"document without id", sdui.Document("", sdui.DocumentProps{HTML: "x"}), false},
		{"empty state with a non-button child", sdui.Node{Type: "empty", Props: map[string]any{"text": "x"}, Children: []sdui.Node{sdui.Text("a")}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := internalsdui.Validate(tt.node)
			if tt.ok {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, internalsdui.ErrInvalidTree)
		})
	}
}

func TestValidateLimits(t *testing.T) {
	deep := sdui.Text("x")
	for range 32 {
		deep = sdui.VStack(deep)
	}
	assert.ErrorIs(t, internalsdui.Validate(deep), internalsdui.ErrInvalidTree)

	wide := make([]sdui.Node, 5000)
	for i := range wide {
		wide[i] = sdui.Text("x")
	}
	assert.ErrorIs(t, internalsdui.Validate(sdui.VStack(wide...)), internalsdui.ErrInvalidTree)
}

func TestWebViewNode(t *testing.T) {
	const page = "http://127.0.0.1:5000/?tkn=a&folder=%2Fx"
	webview := func(props map[string]any) sdui.Node { return sdui.Node{Type: "webview", Props: props} }
	tests := []struct {
		name string
		node sdui.Node
		ok   bool
	}{
		{"loopback", sdui.WebView("code", page, 0), true},
		{"rev", sdui.WebView("code", page, 3), true},
		{"https", sdui.WebView("code", "https://127.0.0.1:5000/", 0), false},
		{"localhost", sdui.WebView("code", "http://localhost:5000/", 0), false},
		{"lan host", sdui.WebView("code", "http://10.0.0.1:5000/", 0), false},
		{"no port", sdui.WebView("code", "http://127.0.0.1/", 0), false},
		{"file", sdui.WebView("code", "file:///x", 0), false},
		{"missing key", webview(map[string]any{"url": page}), false},
		{"unknown prop", webview(map[string]any{"key": "code", "url": page, "zoom": 2}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := internalsdui.Validate(tt.node)
			if tt.ok {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, internalsdui.ErrInvalidTree)
		})
	}
	assert.NotContains(t, sdui.WebView("code", page, 0).Props, "rev")
}

func TestValidateItemLimits(t *testing.T) {
	items := make([]sdui.Item, 5001)
	for i := range items {
		items[i] = sdui.Item{ID: strconv.Itoa(i), Label: "x"}
	}
	assert.ErrorIs(t, internalsdui.Validate(sdui.List("l", items, "")), internalsdui.ErrInvalidTree)

	item := sdui.TreeItem{ID: "leaf", Label: "x"}
	for i := range 40 {
		item = sdui.TreeItem{ID: "n" + strconv.Itoa(i), Label: "x", Children: []sdui.TreeItem{item}}
	}
	assert.ErrorIs(t, internalsdui.Validate(sdui.Tree("t", []sdui.TreeItem{item}, "")), internalsdui.ErrInvalidTree)
}

func TestTableValidation(t *testing.T) {
	columns := []sdui.Column{{ID: "name", Title: "Name", Truncate: "middle"}, {ID: "cpu", Title: "CPU", Align: "right", Width: 60, Priority: 1}, {ID: "hist", Title: "History", Priority: 2}}
	half := 0.5
	over := 1.5
	row := func(id string, bar *float64, spark *sdui.Spark) sdui.TableRow {
		return sdui.TableRow{ID: id, Depth: 1, HasChildren: true, Expanded: true, Muted: true, Group: true, Cells: []sdui.Cell{{Text: id}, {Text: "50%", Bar: bar, Tone: "warn"}, {Spark: spark}}}
	}
	rows := func(n, sparks int) []sdui.TableRow {
		out := make([]sdui.TableRow, n)
		for i := range out {
			var spark *sdui.Spark
			if i < sparks {
				spark = &sdui.Spark{Values: make([]float64, 900), Max: 100}
			}
			out[i] = row(strconv.Itoa(i), &half, spark)
		}
		return out
	}
	wide := make([]sdui.Column, 33)
	for i := range wide {
		wide[i] = sdui.Column{ID: strconv.Itoa(i), Title: "c"}
	}
	cpu := sdui.Sort{Column: "cpu", Desc: true}
	tests := []struct {
		name string
		node sdui.Node
		ok   bool
	}{
		{"valid", sdui.Table("t", columns, rows(1000, 3), "0", cpu), true},
		{"mismatched cells", sdui.Table("t", columns, []sdui.TableRow{{ID: "a", Cells: []sdui.Cell{{Text: "a"}}}}, "", sdui.Sort{}), false},
		{"bar over 1", sdui.Table("t", columns, []sdui.TableRow{row("a", &over, nil)}, "", sdui.Sort{}), false},
		{"too many rows", sdui.Table("t", columns, rows(1001, 0), "", sdui.Sort{}), false},
		{"too many columns", sdui.Table("t", wide, nil, "", sdui.Sort{}), false},
		{"unknown truncate", sdui.Table("t", []sdui.Column{{ID: "a", Title: "A", Truncate: "start"}}, nil, "", sdui.Sort{}), false},
		{"negative priority", sdui.Table("t", []sdui.Column{{ID: "a", Title: "A", Priority: -1}}, nil, "", sdui.Sort{}), false},
		{"unknown sort column", sdui.Table("t", columns, nil, "", sdui.Sort{Column: "mem"}), false},
		{"spark too long", sdui.Table("t", columns, []sdui.TableRow{row("a", nil, &sdui.Spark{Values: make([]float64, 901), Max: 1})}, "", sdui.Sort{}), false},
		{"spark zero max", sdui.Table("t", columns, []sdui.TableRow{row("a", nil, &sdui.Spark{Values: []float64{1}})}, "", sdui.Sort{}), false},
		{"too many spark values", sdui.Table("t", columns, rows(112, 112), "", sdui.Sort{}), false},
		{"sparkline", sdui.Sparkline("", []float64{1, 2}, 4), true},
		{"sparkline height out of range", sdui.SparklineSized("", []float64{1, 2}, 4, 201), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := internalsdui.Validate(tt.node)
			if tt.ok {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, internalsdui.ErrInvalidTree)
		})
	}
}

func TestSheetNode(t *testing.T) {
	sheet := func(cancel string) sdui.Node {
		return sdui.Sheet("trust", sdui.SheetProps{Title: "Trust Nightly?", Icon: "checkmark", Tone: "warning", Cancel: cancel},
			sdui.Text("Clubmate runs these commands as you."),
			sdui.HStack(sdui.WithAction(sdui.Button("trust/cancel", "Cancel", ""), "cancel"), sdui.WithAction(sdui.Button("trust/ok", "Trust", ""), "ok")),
		)
	}
	assert.NoError(t, internalsdui.Validate(sdui.VStack(sdui.Text("page"), sheet("cancel"))))
	assert.ErrorContains(t, internalsdui.Validate(sdui.VStack(sheet("close"))), `cancel "close" is not the action of a button`)
	assert.ErrorContains(t, internalsdui.Validate(sdui.VStack(sdui.VStack(sheet("cancel")))), "child of the slot's root")
}

func TestCatalogRejectsActionOnSectionItem(t *testing.T) {
	for name, item := range map[string]sdui.Item{
		"menu":     {ID: "s", Label: "Suggested", Section: true, Menu: []sdui.MenuEntry{{Action: "close", Label: "Close"}}},
		"shortcut": {ID: "s", Label: "Suggested", Section: true, Shortcut: "n"},
	} {
		assert.ErrorIs(t, internalsdui.Validate(sdui.List("l", []sdui.Item{item}, "")), internalsdui.ErrInvalidTree, name)
	}
}

func TestGridItemNeedsWhatOlderClientsRead(t *testing.T) {
	now := []sdui.GridNow{{Text: "Working on #3"}}
	for name, item := range map[string]sdui.Item{
		"now without caption": {ID: "a", Label: "Dev-1", Grid: &sdui.ItemGrid{Column: 1, Now: now}},
		"still with change":   {ID: "a", Label: "Developer", Grid: &sdui.ItemGrid{Change: "Change", Still: true}},
		"fourth column":       {ID: "a", Label: "Dev-1", Grid: &sdui.ItemGrid{Column: 3}},
	} {
		assert.ErrorIs(t, internalsdui.Validate(sdui.List("l", []sdui.Item{item}, "")), internalsdui.ErrInvalidTree, name)
	}
}

func BenchmarkValidate(b *testing.B) {
	rows := make([]sdui.Node, 600)
	for i := range rows {
		id := strconv.Itoa(i)
		items := []sdui.Item{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}, {ID: "c", Label: "C"}}
		rows[i] = sdui.HStack(sdui.Text("row "+id), sdui.Button("b"+id, "Open", "play"), sdui.Badge("3", "accent"), sdui.List("l"+id, items, "a"))
	}
	raw, err := json.Marshal(sdui.VStack(rows...))
	require.NoError(b, err)
	var n sdui.Node
	require.NoError(b, json.Unmarshal(raw, &n))
	b.ReportAllocs()
	for b.Loop() {
		if err := internalsdui.Validate(n); err != nil {
			b.Fatal(err)
		}
	}
}

var update = flag.Bool("update", false, "rewrite docs/sdui-catalog.json")

func TestCatalogExportMatchesDoc(t *testing.T) {
	want, err := json.MarshalIndent(internalsdui.Export(), "", "  ")
	require.NoError(t, err)
	want = append(want, '\n')
	const path = "../../docs/sdui-catalog.json"
	if *update {
		require.NoError(t, os.WriteFile(path, want, 0o644))
	}
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got), "run go test ./internal/sdui -run TestCatalogExportMatchesDoc -update")
}

func TestSlotRenderRefusesV2Fields(t *testing.T) {
	for name, tree := range map[string]string{
		"when":     `{"type":"text","props":{"text":"a"},"when":{"width":"compact"}}`,
		"fallback": `{"type":"text","props":{"text":"a"},"fallback":{"type":"text","props":{"text":"b"}}}`,
		"on":       `{"type":"button","id":"b","props":{"label":"B"},"on":{"tap":{"do":"pop"}}}`,
		"bind":     `{"type":"text","props":{"text":"a"},"bind":{"text":"x"}}`,
		"showIf":   `{"type":"text","props":{"text":"a"},"showIf":"x"}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := internalsdui.NewStore()

			_, err := s.RenderJSON(t.Context(), ws, "a.main", "a", json.RawMessage(tree))

			require.ErrorIs(t, err, internalsdui.ErrInvalidTree)
			assert.ErrorContains(t, err, "v2 field in a slot tree")
		})
	}
}
