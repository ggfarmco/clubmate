package sdui

import (
	"encoding/json"
	"time"

	"clubmate/pkg/lists"
)

type Node struct {
	Type     string            `json:"type"`
	ID       string            `json:"id,omitempty"`
	Props    map[string]any    `json:"props,omitempty"`
	Children []Node            `json:"children,omitempty"`
	When     *When             `json:"when,omitempty"`
	Fallback *Node             `json:"fallback,omitempty"`
	On       map[string]Action `json:"on,omitempty"`
	Bind     map[string]Expr   `json:"bind,omitempty"`
	ShowIf   Expr              `json:"showIf,omitempty"`
	Right    string            `json:"right,omitempty"`
}

const InputPointer = "pointer"

type When struct {
	Width string `json:"width,omitempty"`
	Input string `json:"input,omitempty"`
}

type Item struct {
	ID          string      `json:"id"`
	Label       string      `json:"label"`
	Detail      string      `json:"detail,omitempty"`
	Icon        string      `json:"icon,omitempty"`
	Badge       string      `json:"badge,omitempty"`
	Tone        string      `json:"tone,omitempty"`
	Menu        []MenuEntry `json:"menu,omitempty"`
	Truncate    string      `json:"truncate,omitempty"`
	Shortcut    string      `json:"shortcut,omitempty"`
	Hint        string      `json:"hint,omitempty"`
	Caption     string      `json:"caption,omitempty"`
	Section     bool        `json:"section,omitempty"`
	Disabled    bool        `json:"disabled,omitempty"`
	Faint       bool        `json:"faint,omitempty"`
	Footer      string      `json:"footer,omitempty"`
	Activity    string      `json:"activity,omitempty"`
	HiddenOn    string      `json:"hiddenOn,omitempty"`
	PhoneOnly   bool        `json:"phoneOnly,omitempty"`
	Dot         string      `json:"dot,omitempty"`
	DotHelp     string      `json:"dotHelp,omitempty"`
	Help        string      `json:"help,omitempty"`
	Lead        string      `json:"lead,omitempty"`
	Excerpt     string      `json:"excerpt,omitempty"`
	Preview     string      `json:"preview,omitempty"`
	ExcerptTone string      `json:"excerptTone,omitempty"`
	Strong      bool        `json:"strong,omitempty"`
	Cells       []ItemCell  `json:"cells,omitempty"`
	Under       bool        `json:"under,omitempty"`
	Grid        *ItemGrid   `json:"grid,omitempty"`
	Avatar      *Avatar     `json:"avatar,omitempty"`

	Devices []ItemDevice `json:"devices,omitempty"`
}

// ItemDevice is a device of the person of a row, drawn on its own line under the row.
type ItemDevice struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	Icon      string     `json:"icon,omitempty"`
	Connected bool       `json:"connected,omitempty"`
	LastSeen  *time.Time `json:"lastSeen,omitempty"`
	// Host says what this line is when it is the computer itself, which takes the connections.
	Host  string `json:"host,omitempty"`
	Opens string `json:"opens,omitempty"`
}

// OpensConnections is for a device that its owner manages on the page Connections.
const OpensConnections = "connections"

type Avatar struct {
	Text   string `json:"text"`
	Colour string `json:"colour,omitempty"`
}

type PhoneItem struct {
	ID       string         `json:"id"`
	Label    string         `json:"label"`
	Detail   string         `json:"detail,omitempty"`
	Icon     string         `json:"icon,omitempty"`
	Section  bool           `json:"section,omitempty"`
	Faint    bool           `json:"faint,omitempty"`
	Since    *time.Time     `json:"since,omitempty"`
	Deadline *PhoneDeadline `json:"deadline,omitempty"`
}

type PhoneDeadline struct {
	At time.Time `json:"at"`
	By string    `json:"by"`
}

type ItemGrid struct {
	Column int       `json:"column"`
	Label  string    `json:"label,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Lead   string    `json:"lead,omitempty"`
	Change string    `json:"change,omitempty"`
	Still  bool      `json:"still,omitempty"`
	Wide   bool      `json:"wide,omitempty"`
	Apart  bool      `json:"apart,omitempty"`
	Plain  bool      `json:"plain,omitempty"`
	Now    []GridNow `json:"now,omitempty"`
}

type GridNow struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	Icon   string `json:"icon,omitempty"`
	Tone   string `json:"tone,omitempty"`
}

type ItemCell struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	Tone   string `json:"tone,omitempty"`
}

type ListCreate struct {
	Action string `json:"action"`
	Label  string `json:"label"`
	Empty  string `json:"empty"`
	Hint   string `json:"hint,omitempty"`
	Footer string `json:"footer,omitempty"`
}

type ListFilter struct {
	Placeholder string `json:"placeholder,omitempty"`
	MinRows     int    `json:"minRows,omitempty"`
	Action      string `json:"action,omitempty"`
}

type MenuEntry struct {
	Action       string      `json:"action"`
	Label        string      `json:"label"`
	Confirm      string      `json:"confirm,omitempty"`
	Key          string      `json:"key,omitempty"`
	Disabled     bool        `json:"disabled,omitempty"`
	Divider      bool        `json:"divider,omitempty"`
	Destructive  bool        `json:"destructive,omitempty"`
	ClientAction string      `json:"clientAction,omitempty"`
	Item         string      `json:"item,omitempty"`
	Plain        bool        `json:"plain,omitempty"`
	Children     []MenuEntry `json:"children,omitempty"`
	Now          string      `json:"now,omitempty"`
	Help         string      `json:"help,omitempty"`
	Offline      string      `json:"offline,omitempty"`
	Swipe        *Swipe      `json:"swipe,omitempty"`
	When         *When       `json:"when,omitempty"`
	// Detail is a second line, for example why the entry is off.
	Detail string `json:"detail,omitempty"`
	Icon   string `json:"icon,omitempty"`
	// Place moves the entry on a phone or an iPad: after the settings of the client (MenuEnd), or to the last place (MenuLast).
	Place string `json:"place,omitempty"`
}

const (
	MenuEnd  = "end"
	MenuLast = "last"
)

type Swipe struct {
	Edge string `json:"edge"`
	Icon string `json:"icon,omitempty"`
	Tone string `json:"tone,omitempty"`
	// Tap says that a full swipe does nothing: the button needs its own tap.
	Tap bool `json:"tap,omitempty"`
}

const (
	SwipeLeading  = "leading"
	SwipeTrailing = "trailing"
)

type Changes struct {
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

type TreeItem struct {
	ID          string        `json:"id"`
	Label       string        `json:"label"`
	Detail      string        `json:"detail,omitempty"`
	Icon        string        `json:"icon,omitempty"`
	Tone        string        `json:"tone,omitempty"`
	DetailTone  string        `json:"detailTone,omitempty"`
	DetailFaint bool          `json:"detailFaint,omitempty"`
	Badge       string        `json:"badge,omitempty"`
	Menu        []MenuEntry   `json:"menu,omitempty"`
	Muted       bool          `json:"muted,omitempty"`
	Faint       bool          `json:"faint,omitempty"`
	Action      bool          `json:"action,omitempty"`
	HasChildren bool          `json:"hasChildren,omitempty"`
	Expanded    bool          `json:"expanded,omitempty"`
	Children    []TreeItem    `json:"children,omitempty"`
	Truncate    string        `json:"truncate,omitempty"`
	Badges      []HeaderBadge `json:"badges,omitempty"`
	Changes     *Changes      `json:"changes,omitempty"`
	LabelIcon   string        `json:"labelIcon,omitempty"`
	Pinned      bool          `json:"pinned,omitempty"`
	Open        string        `json:"open,omitempty"`
	MirrorOf    string        `json:"mirrorOf,omitempty"`
	KeepFolded  bool          `json:"keepFolded,omitempty"`
	Fixed       bool          `json:"fixed,omitempty"`
	Help        string        `json:"help,omitempty"`
	Number      int           `json:"number,omitempty"`
	Mark        *TreeMark     `json:"mark,omitempty"`
	Trail       string        `json:"trail,omitempty"`
	Place       string        `json:"place,omitempty"`
	Add         *TreeAdd      `json:"add,omitempty"`
	Caption     string        `json:"caption,omitempty"`
	Block       *TreeBlock    `json:"block,omitempty"`
	Part        string        `json:"part,omitempty"`
	Left        int           `json:"left,omitempty"`
	Offer       string        `json:"offer,omitempty"`
	Thin        bool          `json:"thin,omitempty"`
	Activity    string        `json:"activity,omitempty"`
	Waits       *TreeWaits    `json:"waits,omitempty"`
	Second      string        `json:"second,omitempty"`
	Count       int           `json:"count,omitempty"`
	OpensList   bool          `json:"opensList,omitempty"`
	Lines       int           `json:"lines,omitempty"`
	Wrap        bool          `json:"wrap,omitempty"`
	Keep        string        `json:"keep,omitempty"`
	MenuOff     []string      `json:"menuOff,omitempty"`
	PhoneTone   bool          `json:"phoneTone,omitempty"`
	Tags        []string      `json:"tags,omitempty"`
	Seen        string        `json:"seen,omitempty"`
	TouchIcon   string        `json:"touchIcon,omitempty"`
	TouchDetail string        `json:"touchDetail,omitempty"`
	// Edge is the tone of the gradient at the right edge of the row.
	Edge   string `json:"edge,omitempty"`
	Unread bool   `json:"unread,omitempty"`
}

type TreeRoot struct {
	Path   string   `json:"path"`
	Name   string   `json:"name"`
	Asides []string `json:"asides,omitempty"`
}

type TreeWaits struct {
	Count int    `json:"count"`
	Text  string `json:"text"`
}

type TreeBlock struct {
	Tone string `json:"tone"`
	Fill bool   `json:"fill,omitempty"`
}

type TreeDock struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	Icon      string     `json:"icon,omitempty"`
	Detail    string     `json:"detail,omitempty"`
	State     string     `json:"state,omitempty"`
	Attention bool       `json:"attention,omitempty"`
	Expanded  bool       `json:"expanded,omitempty"`
	Rows      []TreeItem `json:"rows,omitempty"`
	Add       *TreeAdd   `json:"add,omitempty"`
	Cap       int        `json:"cap,omitempty"`
	Open      string     `json:"open,omitempty"`
	Activity  string     `json:"activity,omitempty"`
}

type TreeAdd struct {
	Action string `json:"action"`
	Label  string `json:"label"`
	Help   string `json:"help,omitempty"`
	Icon   string `json:"icon,omitempty"`
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Column struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Align    string  `json:"align,omitempty"`
	Width    float64 `json:"width,omitempty"`
	Truncate string  `json:"truncate,omitempty"`
	Priority int     `json:"priority,omitempty"`
	Under    string  `json:"under,omitempty"`
}

type TableRow struct {
	ID          string `json:"id"`
	Depth       int    `json:"depth,omitempty"`
	HasChildren bool   `json:"hasChildren,omitempty"`
	Expanded    bool   `json:"expanded,omitempty"`
	Muted       bool   `json:"muted,omitempty"`
	Group       bool   `json:"group,omitempty"`
	Cells       []Cell `json:"cells"`
	Was         []Cell `json:"was,omitempty"`
	Closed      []Cell `json:"closed,omitempty"`
}

type Cell struct {
	Text   string   `json:"text,omitempty"`
	Detail string   `json:"detail,omitempty"`
	Bar    *float64 `json:"bar,omitempty"`
	Tone   string   `json:"tone,omitempty"`
	Spark  *Spark   `json:"spark,omitempty"`
	Since  int64    `json:"since,omitempty"`
	Action string   `json:"action,omitempty"`
	Label  string   `json:"label,omitempty"`
	Link   bool     `json:"link,omitempty"`
	Wrap   bool     `json:"wrap,omitempty"`
}

type Spark struct {
	Values []float64 `json:"values"`
	Max    float64   `json:"max"`
}

type Sort struct {
	Column string `json:"column"`
	Desc   bool   `json:"desc,omitempty"`
}

type Attachment struct {
	ID        string `json:"id,omitempty"`
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	StartLine int    `json:"startLine,omitempty"`
	EndLine   int    `json:"endLine,omitempty"`
	Context   bool   `json:"context,omitempty"`
	Removable bool   `json:"removable,omitempty"`
}

type DocCard struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Rel       string `json:"rel"`
	Presented bool   `json:"presented,omitempty"`
}

type ImageRef struct {
	Path   string `json:"path"`
	Rel    string `json:"rel"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

type PlanEntry struct {
	Content string `json:"content"`
	Status  string `json:"status"`
}

type ToolBody struct {
	Format string `json:"format"`
	Text   string `json:"text"`
}

type CardAction struct {
	Action string `json:"action"`
	Label  string `json:"label"`
	Help   string `json:"help,omitempty"`
	Icon   string `json:"icon,omitempty"`
	Value  any    `json:"value,omitempty"`
}

type ToolCardProps struct {
	Kind       string
	Title      string
	Status     string
	Body       *ToolBody
	Truncated  bool
	Standalone bool
	StatusWord string
	StatusIcon string
	StatusLine string
	Actions    []CardAction
}

type GateMessage struct {
	Groups    []GateGroup `json:"groups"`
	Tail      string      `json:"tail,omitempty"`
	TitleTone string      `json:"titleTone,omitempty"`
}

type GateGroup struct {
	Title    string   `json:"title"`
	Findings []string `json:"findings,omitempty"`
	Deferred []string `json:"deferred,omitempty"`
}

type PermissionOption struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Kind      string `json:"kind,omitempty"`
	Shortcut  string `json:"shortcut,omitempty"`
	Short     string `json:"short,omitempty"`
	Help      string `json:"help,omitempty"`
	Tone      string `json:"tone,omitempty"`
	Menu      bool   `json:"menu,omitempty"`
	Rule      string `json:"rule,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	// Right leaves the option out for a person without it.
	Right string `json:"right,omitempty"`

	ConfirmTitle string `json:"confirmTitle,omitempty"`
	ConfirmText  string `json:"confirmText,omitempty"`
}

type PermissionCardProps struct {
	Text    string
	Title   string
	Command string
	Caption string
	Options []PermissionOption
	Outcome string
	Note    string
	Session string
}

type ConnectRepoRow struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	Remote  string `json:"remote,omitempty"`
	State   string `json:"state,omitempty"`
	Warn    bool   `json:"warn,omitempty"`
	Clone   bool   `json:"clone,omitempty"`
	Reason  string `json:"reason,omitempty"`
	LandsBy string `json:"landsBy,omitempty"`
	Source  string `json:"source,omitempty"`
	Brings  string `json:"brings,omitempty"`
	Trust   string `json:"trust,omitempty"`
	Folded  bool   `json:"folded,omitempty"`
}

type ConnectEffect struct {
	Text string `json:"text"`
	Note string `json:"note,omitempty"`
}

type ConnectRepoProps struct {
	Title    string
	Caption  string
	Connect  string
	Effect   string
	Effects  []ConnectEffect
	Hint     string
	Declined string
	More     string
	Seen     string
	Repos    []ConnectRepoRow
}

type LandRequestProps struct {
	Title    string
	Caption  string
	Name     string
	Detail   string
	Rule     string
	Hint     string
	Confirm  string
	Question string
	Gate     bool
	Options  []PermissionOption
}

type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Hint        string `json:"hint,omitempty"`
}

type Picker struct {
	ID      string   `json:"id"`
	Title   string   `json:"title,omitempty"`
	Help    string   `json:"help,omitempty"`
	Value   string   `json:"value"`
	Options []Option `json:"options"`
	Toggle  bool     `json:"toggle,omitempty"`
	Section string   `json:"section,omitempty"`
}

type TreeMark struct {
	Monogram string `json:"monogram"`
	Label    string `json:"label"`
}

const (
	ChipMenuMode    = "mode"
	ChipMenuModel   = "model"
	ChipMenuOptions = "options"
	ChipMenuFinish  = "finish"
)

var ChipMenus = []string{ChipMenuMode, ChipMenuModel, ChipMenuOptions, ChipMenuFinish}

type ComposerChipPart struct {
	Text       string `json:"text"`
	Title      string `json:"title,omitempty"`
	Menu       string `json:"menu,omitempty"`
	Help       string `json:"help,omitempty"`
	NonDefault bool   `json:"nonDefault,omitempty"`
}

type ComposerProps struct {
	Placeholder string
	Agent       string
	Modes       []Option
	ModesRight  string
	Mode        string
	Pickers     []Picker
	Chip        []ComposerChipPart
	Commands    []Command
	Attach      []string
	Attachments []Attachment
	Running     bool
	Stops       bool
	Steers      bool
	Docked      bool
	Disabled    bool
	Context     string
	Draft       *ComposerDraft
	Suggestion  string
	Continue    string
	SendLabel   string
	Caption     string
	Lead        *ComposerLead
}

type ComposerLead struct {
	Text   string `json:"text"`
	Action string `json:"action"`
	Help   string `json:"help,omitempty"`
}

type ComposerDraft struct {
	Text string `json:"text"`
	Rev  int64  `json:"rev"`
}

func VStack(children ...Node) Node {
	return Node{Type: "stack", Props: map[string]any{"direction": "vertical"}, Children: children}
}

const AlignCenter = "center"

// WithColumns puts the toggles of a vertical stack in columns, filled from the top. The phone shows them as one card of rows.
func WithColumns(stack Node, columns int) Node {
	return withProp(stack, "columns", columns)
}

// FoldRow is a row that opens its body. Closed it says in words which toggles of the body are on, or none.
func FoldRow(row, body Node, none string) Node {
	return withProp(VStack(row, body), "folds", StackFolds{None: none})
}

type StackFolds struct {
	None string `json:"none"`
}

func StackWideFrom(width int, children ...Node) Node {
	return withProp(VStack(children...), "wideFrom", width)
}

func WithAlign(n Node, align string) Node {
	return withProp(n, "align", align)
}

func WithID(n Node, id string) Node {
	n.ID = id
	return n
}

// WithOn adds the action of an event and keeps the ones that the node has.
func WithOn(n Node, event string, a Action) Node {
	on := map[string]Action{event: a}
	for name, other := range n.On {
		on[name] = other
	}
	n.On = on
	return n
}

func WithGap(n Node, gap int) Node {
	return withProp(n, "gap", gap)
}

const (
	InsetBar     = "bar"
	InsetFoot    = "foot"
	InsetPage    = "page"
	InsetHang    = "hang"
	InsetReading = "reading"
	InsetSheet   = "sheet"
	InsetFolds   = "folds"
	InsetColumn  = "column"
	InsetEvent   = "event"
)

func WithInset(n Node, inset string) Node {
	return withProp(n, "inset", inset)
}

// WithAskPerson offers to put a question to a person about this session, this document or both. The client opens the form itself.
func WithAskPerson(n Node, session, doc string) Node {
	about := map[string]string{}
	if session != "" {
		about["session"] = session
	}
	if doc != "" {
		about["doc"] = doc
	}
	return withProp(n, "askPerson", about)
}

func WithNotes(n Node) Node {
	return withProp(n, "notes", true)
}

func HStack(children ...Node) Node {
	return Node{Type: "stack", Props: map[string]any{"direction": "horizontal"}, Children: children}
}

func Spacer() Node {
	return Node{Type: "spacer"}
}

func Divider() Node {
	return Node{Type: "divider"}
}

func Split(direction string, children ...Node) Node {
	return Node{Type: "split", Props: map[string]any{"direction": direction}, Children: children}
}

func WithAside(n Node) Node {
	return withProp(n, "aside", true)
}

func WithAsideColumn(split Node) Node {
	return withProp(WithAside(split), "asideColumn", true)
}

func AsideFold(id, label, value, note string) Node {
	return Node{Type: "asideFold", ID: id, Props: withOptional(withOptional(map[string]any{"label": label}, "value", value), "note", note)}
}

func Scroll(child Node) Node {
	return Node{Type: "scroll", Children: []Node{child}}
}

func FitScroll(child Node) Node {
	return withProp(Scroll(child), "fit", true)
}

func WithTallest(scroll Node, share float64) Node {
	return withProp(scroll, "tallest", share)
}

func Tabs(id string, items []Item, selected string) Node {
	return Node{Type: "tabs", ID: id, Props: map[string]any{"items": lists.NonNil(items), "selected": selected}}
}

func List(id string, items []Item, selected string) Node {
	return Node{Type: "list", ID: id, Props: withOptional(map[string]any{"items": lists.NonNil(storeRows(items))}, "selected", selected)}
}

func (n Node) WithFocus(id string) Node {
	if id == "" {
		return n
	}
	return withProp(n, "focus", id)
}

func (n Node) WithKeyCursor() Node {
	return withProp(n, "keyCursor", true)
}

func (n Node) WithIdleCursor() Node {
	return withProp(n, "cursorIdle", true)
}

func (n Node) WithMarked(id string) Node {
	if id == "" {
		return n
	}
	return withProp(n, "marked", id)
}

func (n Node) WithPhoneItems(items []PhoneItem) Node {
	if len(items) == 0 {
		return n
	}
	return withProp(n, "phoneItems", items)
}

func (n Node) WithFilter(placeholder string, minRows int) Node {
	return withProp(n, "filter", ListFilter{Placeholder: placeholder, MinRows: minRows})
}

func (n Node) WithSearch(placeholder, action, query string) Node {
	return withProp(n, "filter", ListFilter{Placeholder: placeholder, Action: action}).WithQuery(query)
}

func (n Node) WithQuery(text string) Node {
	if text == "" {
		return n
	}
	return withProp(n, "query", text)
}

func (n Node) WithCreate(c ListCreate) Node {
	return withProp(n, "create", c)
}

const (
	KeyTab      = "tab"
	KeyShiftTab = "shift+tab"
	KeyEsc      = "esc"
	KeyCmdEnter = "cmd+return"
)

func WithKeys(form Node, keys ...string) Node {
	return withProp(form, "keys", keys)
}

func WithFooterKey(stack Node, key string) Node {
	return withProp(stack, "footer", key)
}

func WithOpen(button Node, open bool) Node {
	return withProp(button, "open", open)
}

func WithCursorOf(button Node, list string) Node {
	return withProp(button, "cursorOf", list)
}

func Tree(id string, items []TreeItem, selected string) Node {
	return Node{Type: "tree", ID: id, Props: withOptional(map[string]any{"items": lists.NonNil(items)}, "selected", selected)}
}

func WithTreeHold(n Node, key string) Node {
	n.Props["hold"] = key
	return n
}

func WithSelectedIn(n Node, row string) Node {
	n.Props = withOptional(n.Props, "selectedIn", row)
	return n
}

func WithRowMenu(n Node, entries ...MenuEntry) Node {
	n.Props["rowMenu"] = entries
	return n
}

func WithSubmenus(n Node, entries ...MenuEntry) Node {
	n.Props["submenus"] = entries
	return n
}

func WithPickLocal(n Node) Node {
	n.Props["pickLocal"] = true
	return n
}

func WithLead(n Node, widest string) Node {
	n.Props["lead"] = widest
	return n
}

func WithPageKeys(n Node) Node {
	n.Props["pageKeys"] = true
	return n
}

func WithInboxCap(n Node, cap int) Node {
	n.Props["inboxCap"] = cap
	return n
}

func WithTreeDock(n Node, dock []TreeDock) Node {
	if len(dock) > 0 {
		n.Props["dock"] = dock
	}
	return n
}

func WithTreeRoots(n Node, roots []TreeRoot) Node {
	if len(roots) > 0 {
		n.Props["roots"] = roots
	}
	return n
}

func Table(id string, columns []Column, rows []TableRow, selected string, sort Sort) Node {
	props := withOptional(map[string]any{"columns": lists.NonNil(columns), "rows": lists.NonNil(rows)}, "selected", selected)
	if sort.Column != "" {
		props["sort"] = sort
	}
	return Node{Type: "table", ID: id, Props: props}
}

func WithColumnLayout(table Node, heads ...string) Node {
	table = withProp(table, "layout", "columns")
	if len(heads) == 0 {
		return table
	}
	return withProp(table, "heads", heads)
}

func Sparkline(id string, values []float64, maxValue float64) Node {
	return Node{Type: "sparkline", ID: id, Props: map[string]any{"values": clamp(values, maxValue), "max": maxValue}}
}

func NewSpark(values []float64, maxValue float64) *Spark {
	return &Spark{Values: clamp(values, maxValue), Max: maxValue}
}

func SparklineSized(id string, values []float64, maxValue, height float64) Node {
	n := Sparkline(id, values, maxValue)
	n.Props["height"] = height
	return n
}

const (
	SectionMain  = "main"
	SectionGroup = "group"
)

func SettingRow(label, hint string, control Node) Node {
	if hint == "" {
		return SettingRowUnder(label, control)
	}
	return SettingRowUnder(label, control, MutedText(hint))
}

func SettingRowUnder(label string, control Node, under ...Node) Node {
	return HStack(VStack(append([]Node{Text(label)}, under...)...), control)
}

func SettingsMain(rows ...Node) Node {
	return withProp(VStack(rows...), "section", SectionMain)
}

func SettingsGroup(id, title, summary string, rows ...Node) Node {
	n := withProp(withProp(WithID(VStack(rows...), id), "section", SectionGroup), "title", title)
	if summary == "" {
		return n
	}
	return withProp(n, "summary", summary)
}

func WithKeywords(n Node, words string) Node {
	return withProp(n, "keywords", words)
}

func Text(text string) Node {
	return Node{Type: "text", Props: map[string]any{"text": text}}
}

func MutedText(text string) Node {
	return Node{Type: "text", Props: map[string]any{"text": text, "style": "muted"}}
}

func MonoText(text string) Node {
	return Node{Type: "text", Props: map[string]any{"text": text, "style": "mono"}}
}

func TitleText(text string) Node {
	return Node{Type: "text", Props: map[string]any{"text": text, "style": "title"}}
}

func StrongText(text string) Node {
	return Node{Type: "text", Props: map[string]any{"text": text, "style": "strong"}}
}

// WithTally makes a text say how many of the fields are ticked. Some has {0} for the number.
func WithTally(text Node, t TextTally) Node {
	return withProp(text, "tally", t)
}

type TextTally struct {
	Fields []string `json:"fields"`
	Some   string   `json:"some"`
	None   string   `json:"none"`
}

// WithChange makes a sentence about a change a part of the list of changes, which has one entry for each place.
func WithChange(text Node, c TextChange) Node {
	return withProp(text, "change", c)
}

// TextChange with no Turn keeps the sentence as it is.
type TextChange struct {
	Place string `json:"place"`
	Turn  string `json:"turn,omitempty"`
	Right string `json:"right,omitempty"`
}

const (
	TurnOn  = "on"
	TurnOff = "off"
)

func BlockText(text string) Node {
	return Node{Type: "text", Props: map[string]any{"text": text, "style": "block"}}
}

func Badge(text, tone string) Node {
	return Node{Type: "badge", Props: withOptional(map[string]any{"text": text}, "tone", tone)}
}

func Icon(name string) Node {
	return Node{Type: "icon", Props: map[string]any{"name": name}}
}

func Markdown(text string) Node {
	return Node{Type: "markdown", Props: map[string]any{"text": text}}
}

func WithNumberLinks[T any](n Node, tasks map[string]string, cards map[string]T) Node {
	if len(tasks) > 0 {
		n.Props["taskLinks"] = tasks
	}
	if len(cards) > 0 {
		n.Props["cardLinks"] = cards
	}
	return n
}

const (
	SizeFill = "fill"
	SizeFit  = "fit"
)

const (
	DocumentMarkdown = "markdown"
	DocumentArtifact = "artifact"
	DocumentAsk      = "ask"
	DocumentReview   = "review"
)

// ReviewOf is where the threads of a document are: those on a Path, or the one Thread that a guest reads. Sum is the SHA-256 of the text that the page was drawn from.
type ReviewOf struct {
	Route  string
	Path   string
	Thread string
	Sum    string
}

// PageColumn is the width of the text of a document that is read as a page (DocumentProps.Column).
const PageColumn = 680

type DocumentProps struct {
	HTML      string
	Path      string
	Rev       int
	Size      string
	Anchor    string
	AnchorRev int
	Kind      string
	Ask       string
	Action    string
	Offline   bool
	Column    int
	Review    *ReviewOf
}

// ReviewNode is one thread of a document, or the author of the document, as JSON. live is the part of an answer that still comes: it
// stands apart from data so that a frame carries only the new words.
func ReviewNode(id, data, live string, acts ...string) Node {
	props := withOptional(map[string]any{"kind": DocumentReview, "data": data}, "live", live)
	if len(acts) > 0 {
		list := make([]any, 0, len(acts))
		for _, act := range acts {
			list = append(list, map[string]any{"action": act})
		}
		props["acts"] = list
	}
	return Node{Type: "document", ID: id, Props: props}
}

func Document(id string, p DocumentProps) Node {
	props := withOptional(withOptional(withOptional(withOptional(map[string]any{"html": p.HTML}, "path", p.Path), "size", p.Size), "anchor", p.Anchor), "kind", p.Kind)
	props = withOptional(withOptional(props, "ask", p.Ask), "action", p.Action)
	if p.Rev != 0 {
		props["rev"] = p.Rev
	}
	if p.AnchorRev != 0 {
		props["anchorRev"] = p.AnchorRev
	}
	if p.Offline {
		props["offline"] = true
	}
	if p.Column != 0 {
		props["column"] = p.Column
	}
	if r := p.Review; r != nil {
		params := map[string]any{"path": r.Path}
		if r.Thread != "" {
			params = map[string]any{"thread": r.Thread}
		}
		props["review"] = map[string]any{"route": r.Route, "params": params, "sum": r.Sum}
	}
	return Node{Type: "document", ID: id, Props: props}
}

type GraphNode struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	State     string     `json:"state"`
	Tone      string     `json:"tone,omitempty"`
	Icon      string     `json:"icon,omitempty"`
	Attention bool       `json:"attention,omitempty"`
	Pending   bool       `json:"pending,omitempty"`
	Start     bool       `json:"start,omitempty"`
	Tooltip   string     `json:"tooltip,omitempty"`
	Kind      string     `json:"kind,omitempty"`
	KindLabel string     `json:"kindLabel,omitempty"`
	Detail    string     `json:"detail,omitempty"`
	Command   string     `json:"command,omitempty"`
	Since     string     `json:"since,omitempty"`
	Timeout   int        `json:"timeout,omitempty"`
	Tag       string     `json:"tag,omitempty"`
	Outs      []GraphOut `json:"outs"`
	StepMarks
}

type GraphOut struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Count int    `json:"count,omitempty"`
	State string `json:"state"`
	End   bool   `json:"end,omitempty"`
}

type GraphEdge struct {
	From    string `json:"from"`
	Out     string `json:"out"`
	To      string `json:"to"`
	State   string `json:"state"`
	Ref     string `json:"ref,omitempty"`
	Tooltip string `json:"tooltip,omitempty"`
	Label   string `json:"label,omitempty"`
}

type GraphMove struct {
	Node    string `json:"node"`
	Cause   int    `json:"cause"`
	Label   string `json:"label,omitempty"`
	Tooltip string `json:"tooltip"`
	Out     string `json:"out,omitempty"`
	Current bool   `json:"current,omitempty"`
	User    bool   `json:"user,omitempty"`
	Last    bool   `json:"last,omitempty"`
	End     string `json:"end,omitempty"`
	Bar     string `json:"bar,omitempty"`
	Tone    string `json:"tone,omitempty"`
	Round   int    `json:"round,omitempty"`
	Pending bool   `json:"pending,omitempty"`
}

type GraphProps struct {
	Nodes    []GraphNode
	Edges    []GraphEdge
	Moves    []GraphMove
	Reached  bool
	Static   bool
	Fill     bool
	Full     bool
	FullBack string
	Path     *GraphPath
	Overview []StepGroup
	Foot     []string
}

func Graph(id string, p GraphProps, children ...Node) Node {
	nodes := make([]GraphNode, len(p.Nodes))
	for i, n := range p.Nodes {
		n.Outs = lists.NonNil(n.Outs)
		nodes[i] = n
	}
	props := map[string]any{"nodes": nodes, "edges": lists.NonNil(p.Edges)}
	if len(p.Moves) > 0 {
		props["moves"] = p.Moves
	}
	if p.Reached {
		props["reached"] = true
	}
	if p.Path != nil {
		props["path"] = *p.Path
	}
	if len(p.Overview) > 0 {
		props["overview"] = p.Overview
	}
	if len(p.Foot) > 0 {
		props["foot"] = p.Foot
	}
	for name, on := range map[string]bool{"static": p.Static, "fill": p.Fill, "full": p.Full} {
		if on {
			props[name] = true
		}
	}
	return Node{Type: "graph", ID: id, Props: withOptional(props, "fullBack", p.FullBack), Children: children}
}

const (
	EdgeTaken    = "taken"
	EdgeLast     = "last"
	EdgeNever    = "never"
	EdgePlain    = "plain"
	EdgeSelected = "selected"
	EdgeDim      = "dim"
	EdgeGhost    = "ghost"
	EdgeHeld     = "held"
)

const (
	KindAgent  = "agent"
	KindCheck  = "check"
	KindAction = "action"
)

const (
	MarkerStart    = "start"
	MarkerEnd      = "end"
	MarkerSchedule = "schedule"
	MarkerInbox    = "inbox"
	MarkerSession  = "session"
	MarkerRuns     = "runs"
)

type FlowCard struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	State     string    `json:"state,omitempty"`
	Tone      string    `json:"tone,omitempty"`
	Icon      string    `json:"icon,omitempty"`
	Attention bool      `json:"attention,omitempty"`
	Pending   bool      `json:"pending,omitempty"`
	Ghost     bool      `json:"ghost,omitempty"`
	Tooltip   string    `json:"tooltip,omitempty"`
	Outs      []FlowOut `json:"outs"`
}

type FlowOut struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Count int    `json:"count,omitempty"`
	State string `json:"state"`
}

type FlowMarker struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Label   string `json:"label,omitempty"`
	Reached bool   `json:"reached,omitempty"`
}

type FlowEdge struct {
	From    string `json:"from"`
	Out     string `json:"out,omitempty"`
	To      string `json:"to"`
	State   string `json:"state"`
	Ref     string `json:"ref,omitempty"`
	Tooltip string `json:"tooltip,omitempty"`
	Label   string `json:"label,omitempty"`
}

type FlowProps struct {
	Cards   []FlowCard
	Markers []FlowMarker
	Edges   []FlowEdge
}

func Flow(id string, p FlowProps) Node {
	cards := make([]FlowCard, len(p.Cards))
	for i, c := range p.Cards {
		c.Outs = lists.NonNil(c.Outs)
		cards[i] = c
	}
	props := map[string]any{"cards": cards, "edges": lists.NonNil(p.Edges)}
	if len(p.Markers) > 0 {
		props["markers"] = p.Markers
	}
	return Node{Type: "flow", ID: id, Props: props}
}

type LaneActor struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Icon  string `json:"icon,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

type LaneMove struct {
	Actor   string `json:"actor"`
	Cause   int    `json:"cause"`
	Label   string `json:"label,omitempty"`
	Tooltip string `json:"tooltip"`
	Current bool   `json:"current,omitempty"`
	Last    bool   `json:"last,omitempty"`
	User    bool   `json:"user,omitempty"`
	Tone    string `json:"tone,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Time    string `json:"time,omitempty"`
}

type LanesProps struct {
	Actors    []LaneActor
	Moves     []LaneMove
	Title     string
	Collapsed bool
	Count     int
}

func Lanes(id string, p LanesProps) Node {
	props := withOptional(map[string]any{"actors": lists.NonNil(p.Actors), "moves": lists.NonNil(p.Moves)}, "title", p.Title)
	if p.Collapsed {
		props["collapsed"] = true
	}
	if p.Count > 0 {
		props["count"] = p.Count
	}
	return Node{Type: "lanes", ID: id, Props: props}
}

const (
	RunOK      = "ok"
	RunFailed  = "failed"
	RunMissed  = "missed"
	RunRunning = "running"
	RunIgnored = "ignored"
)

type StripRun struct {
	At      time.Time `json:"at"`
	Status  string    `json:"status"`
	Tooltip string    `json:"tooltip,omitempty"`
	Ref     string    `json:"ref,omitempty"`
}

type PausedSpan struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to,omitzero"`
}

type RunstripProps struct {
	Runs      []StripRun
	Now       time.Time
	Next      time.Time
	Paused    []PausedSpan
	Selected  string
	Title     string
	Collapsed bool
	Count     int
}

func Runstrip(id string, p RunstripProps) Node {
	props := withOptional(map[string]any{"runs": lists.NonNil(p.Runs)}, "selected", p.Selected)
	for key, t := range map[string]time.Time{"now": p.Now, "next": p.Next} {
		if !t.IsZero() {
			props[key] = t.UTC().Format(time.RFC3339)
		}
	}
	if len(p.Paused) > 0 {
		props["paused"] = p.Paused
	}
	props = withOptional(props, "title", p.Title)
	if p.Collapsed {
		props["collapsed"] = true
	}
	if p.Count > 0 {
		props["count"] = p.Count
	}
	return Node{Type: "runstrip", ID: id, Props: props}
}

type BoardFallback struct {
	Who           string    `json:"who"`
	Deadline      time.Time `json:"deadline,omitzero"`
	Paused        bool      `json:"paused,omitempty"`
	Left          int       `json:"left,omitempty"`
	WaitsForLimit time.Time `json:"waitsForLimit,omitzero"`
}

type BoardCard struct {
	ID       string         `json:"id"`
	Number   int            `json:"number,omitempty"`
	Title    string         `json:"title"`
	State    string         `json:"state"`
	Who      string         `json:"who,omitempty"`
	Doing    string         `json:"doing,omitempty"`
	Place    string         `json:"place,omitempty"`
	Help     string         `json:"help,omitempty"`
	Tone     string         `json:"tone,omitempty"`
	Fallback *BoardFallback `json:"fallback,omitempty"`
	Marks    []string       `json:"marks,omitempty"`
	Dots     []string       `json:"dots,omitempty"`
	Group    string         `json:"group,omitempty"`
	Activity string         `json:"activity,omitempty"`
	Note     string         `json:"note,omitempty"`
	Live     bool           `json:"live,omitempty"`
	Ask      string         `json:"ask,omitempty"`
	By       string         `json:"by,omitempty"`
	Rule     string         `json:"rule,omitempty"`
	Act      string         `json:"act,omitempty"`
	Stuck    string         `json:"stuck,omitempty"`
	Waits    string         `json:"waits,omitempty"`
	Stage    string         `json:"stage,omitempty"`
	Agent    *BoardAgent    `json:"agent,omitempty"`
	Epic     *EpicLink      `json:"epic,omitempty"`
	Into     string         `json:"into,omitempty"`
}

// BoardAgent is who works on a card. A press on the name opens the session of Run only with Opens.
type BoardAgent struct {
	Name  string `json:"name"`
	Opens bool   `json:"opens,omitempty"`
	Run   string `json:"run,omitempty"`
}

// EpicLink is the epic of a card. The client opens Activity.
type EpicLink struct {
	ID       string `json:"id"`
	Number   int    `json:"number"`
	Title    string `json:"title,omitempty"`
	Activity string `json:"activity"`
}

type BoardGroup struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Count  int    `json:"count,omitempty"`
	Queued int    `json:"queued,omitempty"`
}

type BoardColumn struct {
	ID     string
	Title  string
	Kind   string
	Count  int
	Rail   bool
	More   int
	Groups []BoardGroup
	Cards  []BoardCard

	Note     string
	NoteTone string
}

func Board(id string, columns []BoardColumn) Node {
	children := make([]Node, len(columns))
	for i, c := range columns {
		props := map[string]any{"title": c.Title, "kind": c.Kind, "count": c.Count}
		if c.Rail {
			props["rail"] = true
		}
		if c.More > 0 {
			props["more"] = c.More
		}
		if c.Note != "" {
			props["note"] = c.Note
		}
		if c.Note != "" && c.NoteTone != "" {
			props["noteTone"] = c.NoteTone
		}
		if len(c.Groups) > 0 {
			props["groups"] = c.Groups
		}
		if len(c.Cards) > 0 {
			props["cards"] = c.Cards
		}
		children[i] = Node{Type: "boardColumn", ID: c.ID, Props: props}
	}
	return Node{Type: "board", ID: id, Children: children}
}

func WithBoardStart(n Node, selected, focusColumn string) Node {
	if selected != "" {
		n = withProp(n, "selected", selected)
	}
	if focusColumn != "" {
		n = withProp(n, "focusColumn", focusColumn)
	}
	return n
}

func Button(id, label, icon string) Node {
	return Node{Type: "button", ID: id, Props: withOptional(map[string]any{"label": label}, "icon", icon)}
}

func TextField(id, value, placeholder string) Node {
	props := withOptional(map[string]any{}, "value", value)
	return Node{Type: "textField", ID: id, Props: withOptional(props, "placeholder", placeholder)}
}

// WithFieldLabel names a text field in a few words for a place that shows only its name, such as the send queue.
func WithFieldLabel(n Node, label string) Node {
	return withProp(n, "label", label)
}

// WithSearch lets a Companion show the field of a page header as the system search of the page, with this prompt. The Mac and an older Companion draw the field.
func WithSearch(field Node, prompt string) Node {
	return withProp(field, "search", prompt)
}

func Toggle(id string, value bool) Node {
	return Node{Type: "toggle", ID: id, Props: map[string]any{"value": value}}
}

func Radio(id, value, label string, on bool, children ...Node) Node {
	return Node{Type: "radio", ID: id, Props: withOptional(map[string]any{"value": value, "on": on}, "label", label), Children: children}
}

func Checkbox(id, label string, value bool) Node {
	return Node{Type: "toggle", ID: id, Props: map[string]any{"value": value, "label": label, "style": "checkbox"}}
}

func Progress(id string, value, total int, tone string) Node {
	return Node{Type: "progress", ID: id, Props: withOptional(map[string]any{"value": value, "total": total}, "tone", tone)}
}

func Select(id string, options []Option, value string) Node {
	return Node{Type: "select", ID: id, Props: withOptional(map[string]any{"options": lists.NonNil(options)}, "value", value)}
}

type ChoiceOption struct {
	Value       string       `json:"value"`
	Label       string       `json:"label"`
	Description string       `json:"description,omitempty"`
	Shortcut    string       `json:"shortcut,omitempty"`
	Hint        string       `json:"hint,omitempty"`
	On          bool         `json:"on,omitempty"`
	Aside       *ChoiceAside `json:"aside,omitempty"`
	More        bool         `json:"more,omitempty"`
}

type ChoiceAside struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

type ChoiceOther struct {
	ID          string       `json:"id"`
	Label       string       `json:"label"`
	Placeholder string       `json:"placeholder,omitempty"`
	Shortcut    string       `json:"shortcut,omitempty"`
	Hint        string       `json:"hint,omitempty"`
	On          bool         `json:"on,omitempty"`
	Value       string       `json:"value,omitempty"`
	Focus       int          `json:"focus,omitempty"`
	Aside       *ChoiceAside `json:"aside,omitempty"`
}

type ChoiceProps struct {
	Style       string
	Title       string
	Text        string
	Quote       string
	Note        string
	Summary     string
	Cursor      string
	OpenAction  string
	AsideAction string
	Number      int
	Open        bool
	Pinned      bool
	Change      string
	FoldTyping  string
	Options     []ChoiceOption
	Other       *ChoiceOther
}

func Choice(id string, p ChoiceProps) Node {
	props := map[string]any{"style": p.Style, "options": lists.NonNil(p.Options)}
	withOptional(props, "title", p.Title)
	withOptional(props, "text", p.Text)
	withOptional(props, "quote", p.Quote)
	withOptional(props, "note", p.Note)
	withOptional(props, "summary", p.Summary)
	withOptional(props, "cursor", p.Cursor)
	withOptional(props, "openAction", p.OpenAction)
	withOptional(props, "asideAction", p.AsideAction)
	withOptional(props, "change", p.Change)
	withOptional(props, "foldTyping", p.FoldTyping)
	if p.Number > 0 {
		props["number"] = p.Number
	}
	if p.Open {
		props["open"] = true
	}
	if p.Pinned {
		props["pinned"] = true
	}
	if p.Other != nil {
		props["other"] = *p.Other
	}
	return Node{Type: "choice", ID: id, Props: props}
}

func Form(id string, children ...Node) Node {
	return Node{Type: "form", ID: id, Children: children}
}

type FormCounter struct {
	Fields []string `json:"fields"`
	Send   string   `json:"send,omitempty"`
	Picked string   `json:"picked,omitempty"`
}

func WithCounter(form Node, c FormCounter) Node {
	return withProp(form, "counter", c)
}

func WithShowsWith(button Node, field string) Node {
	return withProp(button, "showsWith", field)
}

func WithNext(button Node) Node {
	return withProp(button, "next", true)
}

// WithFrame keeps the title row and the foot of a form in sight. The last of the fields that the form draws names it beside the title
// once that field scrolled away.
func WithFrame(form Node, name ...string) Node {
	return withProp(form, "frame", FormFrame{Name: name})
}

type FormFrame struct {
	Name []string `json:"name"`
}

func WithPinned(form Node) Node {
	return withProp(form, "pinned", true)
}

type FormFold struct {
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
	Title string `json:"title,omitempty"`
	Note  string `json:"note,omitempty"`
	Close string `json:"close,omitempty"`
	// Open shows the form open, with the cursor in its first field, when it comes on the screen.
	Open bool `json:"open,omitempty"`
}

func WithFolded(form Node, f FormFold) Node {
	return withProp(form, "folded", f)
}

type DecisionLink struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Action string `json:"action"`
	Key    string `json:"key,omitempty"`
}

type DecisionGone struct {
	ID     string   `json:"id"`
	Action string   `json:"action"`
	After  int      `json:"after"`
	Fields []string `json:"fields,omitempty"`
}

type DecisionLeft struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Action string `json:"action"`
}

type DecisionProps struct {
	Page     bool
	Since    time.Time
	NeedsAny []string
	Left     *DecisionLeft

	Key    string
	Title  string
	Count  string
	Back   string
	Typing bool
	Enter  string
	Cancel *DecisionLink
	Later  *DecisionLink
	Open   *DecisionLink
	Icon   string
	Tone   string
	Place  string
	Crumb  string
	// Epic is the epic of the card that Crumb names. It stands as a link beside it.
	Epic    *EpicLink
	Heading string
	Notice  string
	Error   string
	Fill    bool
	Gone    *DecisionGone
	Row     string
	AskDoc  *DecisionAskDoc
}

type DecisionAskDoc struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	Request string `json:"request"`
}

func Decision(id string, p DecisionProps, body, actions, foot Node) Node {
	props := map[string]any{"key": p.Key, "title": p.Title}
	for name, value := range map[string]string{
		"count": p.Count, "back": p.Back, "enter": p.Enter, "icon": p.Icon, "tone": p.Tone, "place": p.Place,
		"crumb": p.Crumb, "heading": p.Heading, "notice": p.Notice, "error": p.Error, "row": p.Row,
	} {
		withOptional(props, name, value)
	}
	for name, link := range map[string]*DecisionLink{"cancel": p.Cancel, "later": p.Later, "open": p.Open} {
		if link != nil {
			props[name] = *link
		}
	}
	for name, on := range map[string]bool{"typing": p.Typing, "fill": p.Fill, "page": p.Page} {
		if on {
			props[name] = true
		}
	}
	if p.Gone != nil {
		props["gone"] = *p.Gone
	}
	if !p.Since.IsZero() {
		props["since"] = p.Since
	}
	if len(p.NeedsAny) > 0 {
		props["needsAny"] = p.NeedsAny
	}
	if p.Left != nil {
		props["left"] = *p.Left
	}
	withSet(props, "epic", p.Epic)
	if p.AskDoc != nil {
		props["askDoc"] = *p.AskDoc
	}
	return Node{Type: "decision", ID: id, Props: props, Children: []Node{body, actions, foot}}
}

func DecisionPage(id string, p DecisionProps, older, body, actions Node) Node {
	p.Page = true
	n := Decision(id, p, body, actions, HStack())
	n.Fallback = &older
	return n
}

func Ask(form, older Node) Node {
	return Node{Type: "ask", ID: form.ID, Props: form.Props, Children: form.Children, Fallback: &older}
}

func WithSending(button Node, words string) Node {
	return withProp(button, "sending", words)
}

func Keys(id string, keys []string, child Node) Node {
	return Node{Type: "keys", ID: id, Props: map[string]any{"keys": lists.NonNil(keys)}, Children: []Node{child}}
}

type KeyEntry struct {
	Keys  []string `json:"keys"`
	Label string   `json:"label"`
}

func WithKeyEntries(keys Node, entries []KeyEntry, quiet bool) Node {
	keys = withProp(keys, "entries", lists.NonNil(entries))
	if quiet {
		keys = withProp(keys, "quiet", true)
	}
	return keys
}

func WithPaneFocus(n Node) Node {
	return withProp(n, "pane", true)
}

func Surface(sessionID string) Node {
	return Node{Type: "surface", Props: map[string]any{"sessionId": sessionID}}
}

func Empty(text string) Node {
	return Node{Type: "empty", Props: map[string]any{"text": text}}
}

type HeaderBadge struct {
	Text    string `json:"text"`
	Tone    string `json:"tone,omitempty"`
	Outline bool   `json:"outline,omitempty"`
	ID      string `json:"id,omitempty"`
	Action  string `json:"action,omitempty"`
	Icon    string `json:"icon,omitempty"`
	Help    string `json:"help,omitempty"`
	Waits   bool   `json:"waits,omitempty"`
}

type HeaderSession struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Icon  string `json:"icon,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

type HeaderDetail struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type HeaderContext struct {
	Fill int    `json:"fill"`
	Tone string `json:"tone,omitempty"`
}

type HeaderBack struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Action string `json:"action"`

	Shortcut    string `json:"shortcut,omitempty"`
	AltShortcut string `json:"altShortcut,omitempty"`
}

type HeaderProps struct {
	Icon           string
	Meta           string
	Time           string
	Facts          *string // the client falls back to Meta without it, so an empty one is sent too
	Badges         []HeaderBadge
	Status         string
	StatusTone     string
	Segments       []string
	Field          string
	Error          string
	Details        []HeaderDetail
	Context        *HeaderContext
	Compact        bool
	Sessions       []HeaderSession
	SessionsAction string
	SessionsNew    string
	Back           *HeaderBack
	Large          bool
	Keys           string
	KeysShort      string
	State          *HeaderState
	Pick           *HeaderPick
	TitleLines     int
	KeysIn         *HeaderKeysIn
	Number         string
	Menu           []MenuEntry
	Materials      *HeaderMaterials
	Epic           *EpicLink
	// WorkingSegment is the one of Segments that the line of a working chat says too. A client that draws the line leaves it out.
	WorkingSegment string
}

type HeaderMaterials struct {
	Session string `json:"session"`
	Waiting int    `json:"waiting,omitempty"`
	// None says that the list is known to be empty. Left out, it may be empty or not known yet.
	None bool `json:"none,omitempty"`
}

type HeaderKeysIn struct {
	Form string `json:"form"`
	Keys string `json:"keys"`
}

type HeaderState struct {
	Place string `json:"place"`
	Text  string `json:"text,omitempty"`
	Tone  string `json:"tone,omitempty"`
	Idle  bool   `json:"idle,omitempty"`
}

func Header(title string, p HeaderProps, actions ...Node) Node {
	props := withOptional(withOptional(map[string]any{"title": title}, "icon", p.Icon), "meta", p.Meta)
	for _, kv := range [][2]string{{"status", p.Status}, {"statusTone", p.StatusTone}, {"field", p.Field}, {"error", p.Error}, {"number", p.Number}, {"time", p.Time}} {
		props = withOptional(props, kv[0], kv[1])
	}
	withSet(props, "facts", p.Facts)
	if len(p.Badges) > 0 {
		props["badges"] = p.Badges
	}
	if len(p.Details) > 0 {
		props["details"] = p.Details
	}
	if len(p.Segments) > 0 {
		props["segments"] = p.Segments
	}
	withSet(props, "context", p.Context)
	if p.Compact {
		props["compact"] = true
	}
	if len(p.Sessions) > 0 {
		props["sessions"] = p.Sessions
	}
	withSet(props, "back", p.Back)
	if p.Large {
		props["large"] = true
	}
	withSet(props, "state", p.State)
	withSet(props, "pick", p.Pick)
	if p.TitleLines > 0 {
		props["titleLines"] = p.TitleLines
	}
	withSet(props, "keysIn", p.KeysIn)
	if len(p.Menu) > 0 {
		props["menu"] = p.Menu
	}
	withSet(props, "materials", p.Materials)
	withSet(props, "epic", p.Epic)
	props = withOptional(withOptional(props, "keys", p.Keys), "keysShort", p.KeysShort)
	props = withOptional(props, "sessionsAction", p.SessionsAction)
	props = withOptional(props, "sessionsNew", p.SessionsNew)
	props = withOptional(props, "workingSegment", p.WorkingSegment)
	return Node{Type: "header", Props: props, Children: actions}
}

func withSet[T any](props map[string]any, key string, value *T) {
	if value != nil {
		props[key] = *value
	}
}

type CrumbProps struct {
	Parts []string
	Leaf  string
	Icon  string
	Note  string
}

func Crumb(p CrumbProps, actions ...Node) Node {
	props := withOptional(withOptional(map[string]any{"parts": p.Parts, "leaf": p.Leaf}, "icon", p.Icon), "note", p.Note)
	return Node{Type: "crumb", Props: props, Children: actions}
}

type EmptyProps struct {
	Title       string
	Icon        string
	Hint        string
	Note        string
	NoteTone    string
	NoteSection string
	Action      *Node
	Center      bool
	Loading     bool
}

func EmptyState(text string, p EmptyProps) Node {
	props := withOptional(withOptional(withOptional(map[string]any{"text": text}, "title", p.Title), "icon", p.Icon), "hint", p.Hint)
	props = withOptional(withOptional(withOptional(props, "note", p.Note), "noteTone", p.NoteTone), "noteSection", p.NoteSection)
	if p.Center {
		props["center"] = true
	}
	if p.Loading {
		props["loading"] = true
	}
	n := Node{Type: "empty", Props: props}
	if p.Action != nil {
		n.Children = []Node{*p.Action}
	}
	return n
}

func Transcript(id string, children ...Node) Node {
	return Node{Type: "transcript", ID: id, Children: children}
}

func CenteredTranscript(id string, children ...Node) Node {
	return Node{Type: "transcript", ID: id, Props: map[string]any{"center": true}, Children: children}
}

// LiveLine says under the last message that the agent works. The client counts the time from Since and adds no words but "Working".
type LiveLine struct {
	Since string `json:"since,omitempty"`
	Text  string `json:"text,omitempty"`
	// Short is the text for a place where the name in Text does not fit.
	Short string `json:"short,omitempty"`
}

func WithWorking(transcript Node, line LiveLine) Node {
	return withProp(transcript, "working", line)
}

// WithInLog marks a row of a transcript that a client shows only in the full log.
func WithInLog(n Node) Node {
	return withProp(n, "inLog", true)
}

// WithQuietText gives the words that stand in place of the row while the full log is hidden.
func WithQuietText(n Node, text string) Node {
	return withProp(n, "quietText", text)
}

func Message(role, text string, attachments []Attachment) Node {
	props := map[string]any{"role": role, "text": text}
	if len(attachments) > 0 {
		props["attachments"] = attachments
	}
	return Node{Type: "message", Props: props}
}

func Plan(entries []PlanEntry) Node {
	return Node{Type: "plan", Props: map[string]any{"entries": lists.NonNil(entries)}}
}

func ToolCard(id string, p ToolCardProps) Node {
	props := withOptional(map[string]any{"kind": p.Kind, "title": p.Title}, "status", p.Status)
	if p.Body != nil {
		props["body"] = *p.Body
	}
	if p.Truncated {
		props["truncated"] = true
	}
	if p.Standalone {
		props["standalone"] = true
	}
	if p.StatusWord != "" {
		props["statusWord"] = p.StatusWord
	}
	props = withOptional(withOptional(props, "statusIcon", p.StatusIcon), "statusLine", p.StatusLine)
	if len(p.Actions) > 0 {
		props["actions"] = p.Actions
	}
	return Node{Type: "toolCard", ID: id, Props: props}
}

func Card(tone, icon string, children ...Node) Node {
	props := withOptional(map[string]any{}, "tone", tone)
	return Node{Type: "card", Props: withOptional(props, "icon", icon), Children: children}
}

// WithTitleBelow says that the page draws the title of the header by itself, below something that comes first. The client then leaves it out at the top.
func WithTitleBelow(header Node) Node {
	return withProp(header, "titleBelow", true)
}

func WithQuiet(n Node) Node {
	return withProp(n, "quiet", true)
}

const (
	DiffRemoved = "-"
	DiffAdded   = "+"
	DiffSame    = ""
)

const (
	StagePassed  = "passed"
	StageSkipped = "skipped"
	StageNow     = "now"
	StageAhead   = "ahead"
)

// Stage is a part of the way of a card. Round is the number of the pass through a stage that the card came back to, from 2 on.
type Stage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
	Round int    `json:"round,omitempty"`
}

// Stages draws the way of a card in the fewest even rows that fit. A client that does not know it shows older.
func Stages(id string, items []Stage, older Node) Node {
	return Node{Type: "stages", ID: id, Props: map[string]any{"items": items}, Fallback: &older}
}

type FileRow struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Folder  string `json:"folder,omitempty"`
	Status  string `json:"status,omitempty"`
	Help    string `json:"help,omitempty"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
}

// FileListProps is a heading whose count of files opens the list in place. More is how many files MoreAction brings, Rest how many no list has. Without Action a row only reads.
type FileListProps struct {
	Title      string
	Files      int
	Added      int
	Removed    int
	Rows       []FileRow
	More       int
	MoreAction string
	Rest       int
	Action     string
}

func FileList(id string, p FileListProps, older Node) Node {
	props := map[string]any{"files": p.Files, "added": p.Added, "removed": p.Removed, "rows": lists.NonNil(p.Rows)}
	for key, n := range map[string]int{"more": p.More, "rest": p.Rest} {
		if n > 0 {
			props[key] = n
		}
	}
	props = withOptional(withOptional(withOptional(props, "title", p.Title), "moreAction", p.MoreAction), "action", p.Action)
	return Node{Type: "fileList", ID: id, Props: props, Fallback: &older}
}

type DiffLine struct {
	Sign string `json:"sign"`
	Text string `json:"text"`
}

func DiffLines(id string, lines []DiffLine, fold bool) Node {
	props := map[string]any{"lines": lists.NonNil(lines)}
	if fold {
		props["fold"] = true
	}
	return Node{Type: "diffLines", ID: id, Props: props}
}

type SheetProps struct {
	Title    string
	Icon     string
	Tone     string
	Cancel   string
	Note     string
	NoteTone string
}

func Sheet(id string, p SheetProps, children ...Node) Node {
	props := map[string]any{"title": p.Title, "cancel": p.Cancel}
	for _, kv := range [][2]string{{"icon", p.Icon}, {"tone", p.Tone}, {"note", p.Note}, {"noteTone", p.NoteTone}} {
		props = withOptional(props, kv[0], kv[1])
	}
	return Node{Type: "sheet", ID: id, Props: props, Children: children}
}

type ImpactRow struct {
	ID    string `json:"id"`
	Icon  string `json:"icon"`
	Tone  string `json:"tone,omitempty"`
	Title string `json:"title"`
	Count string `json:"count,omitempty"`
}

func Impact(id string, rows []ImpactRow, bodies ...Node) Node {
	return Node{Type: "impact", ID: id, Props: map[string]any{"rows": lists.NonNil(rows)}, Children: bodies}
}

type ReposSegment struct {
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"`
}

type ReposRow struct {
	ID      string `json:"id"`
	Order   int    `json:"order"`
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	Session string `json:"session,omitempty"`
	LandsBy string `json:"landsBy"`
	Lands   string `json:"landsIcon,omitempty"`
	Source  string `json:"source,omitempty"`
	State   string `json:"state"`
	Tone    string `json:"tone,omitempty"`
	Icon    string `json:"icon,omitempty"`
	Opens   bool   `json:"opens,omitempty"`
	Open    bool   `json:"open,omitempty"`
	Cursor  bool   `json:"cursor,omitempty"`
	Tail    string `json:"tail,omitempty"`
	Note    string `json:"note,omitempty"`
	Actions string `json:"actions,omitempty"`
	FoldKey string `json:"foldKey,omitempty"`
}

type ReposProps struct {
	Title        string
	Summary      []ReposSegment
	Branch       string
	BranchNote   string
	Columns      []string
	Rows         []ReposRow
	Footer       string
	FooterAction string
	Hint         string
	Collapsed    bool
	FoldKey      string
	Action       string
	RowAction    string
}

func Repos(id string, p ReposProps, actions ...Node) Node {
	props := map[string]any{"title": p.Title, "summary": lists.NonNil(p.Summary), "columns": lists.NonNil(p.Columns), "rows": lists.NonNil(p.Rows), "action": p.Action, "rowAction": p.RowAction}
	for _, kv := range [][2]string{{"branch", p.Branch}, {"branchNote", p.BranchNote}, {"footer", p.Footer}, {"footerAction", p.FooterAction}, {"hint", p.Hint}, {"foldKey", p.FoldKey}} {
		props = withOptional(props, kv[0], kv[1])
	}
	if p.Collapsed {
		props["collapsed"] = true
	}
	return Node{Type: "repos", ID: id, Props: props, Children: actions}
}

func PermissionCard(id, request string, p PermissionCardProps) Node {
	props := map[string]any{"request": request, "text": p.Text, "options": lists.NonNil(p.Options)}
	for _, kv := range [][2]string{{"title", p.Title}, {"command", p.Command}, {"caption", p.Caption}, {"outcome", p.Outcome}, {"note", p.Note}, {"session", p.Session}} {
		props = withOptional(props, kv[0], kv[1])
	}
	return Node{Type: "permissionCard", ID: id, Props: props}
}

func ConnectRepoCard(id, request string, p ConnectRepoProps) Node {
	props := map[string]any{"request": request, "title": p.Title, "connect": p.Connect, "repos": lists.NonNil(p.Repos)}
	for _, kv := range [][2]string{{"caption", p.Caption}, {"effect", p.Effect}, {"hint", p.Hint}, {"declined", p.Declined}, {"more", p.More}, {"seen", p.Seen}} {
		props = withOptional(props, kv[0], kv[1])
	}
	if len(p.Effects) > 0 {
		props["effects"] = p.Effects
	}
	return Node{Type: "request.connectRepo", ID: id, Props: props}
}

func LandRequestCard(id, request string, p LandRequestProps) Node {
	props := map[string]any{"request": request, "title": p.Title, "name": p.Name, "options": lists.NonNil(p.Options)}
	for _, kv := range [][2]string{{"caption", p.Caption}, {"detail", p.Detail}, {"rule", p.Rule}, {"hint", p.Hint}, {"confirm", p.Confirm}, {"question", p.Question}} {
		props = withOptional(props, kv[0], kv[1])
	}
	if p.Gate {
		props["gate"] = true
	}
	return Node{Type: "request.land", ID: id, Props: props}
}

func Composer(id string, p ComposerProps) Node {
	props := withOptional(map[string]any{}, "placeholder", p.Placeholder)
	props = withOptional(props, "agent", p.Agent)
	props = withOptional(props, "mode", p.Mode)
	if len(p.Modes) > 0 {
		props["modes"] = p.Modes
		props = withOptional(props, "modesRight", p.ModesRight)
	}
	if len(p.Pickers) > 0 {
		props["pickers"] = p.Pickers
	}
	if len(p.Chip) > 0 {
		props["chip"] = p.Chip
	}
	if len(p.Commands) > 0 {
		props["commands"] = p.Commands
	}
	if len(p.Attach) > 0 {
		props["attach"] = p.Attach
	}
	if len(p.Attachments) > 0 {
		props["attachments"] = p.Attachments
	}
	if p.Running {
		props["running"] = true
	}
	if p.Stops {
		props["stops"] = true
	}
	if p.Steers {
		props["steers"] = true
	}
	if p.Docked {
		props["docked"] = true
	}
	if p.Disabled {
		props["disabled"] = true
	}
	props = withOptional(props, "context", p.Context)
	props = withOptional(props, "suggestion", p.Suggestion)
	props = withOptional(props, "continue", p.Continue)
	props = withOptional(props, "sendLabel", p.SendLabel)
	props = withOptional(props, "caption", p.Caption)
	if p.Lead != nil {
		props["lead"] = *p.Lead
	}
	if p.Draft != nil {
		props["draft"] = *p.Draft
	}
	return Node{Type: "composer", ID: id, Props: props}
}

// Mention is a name that a text field offers after @. Kind is person, agent or role.
type Mention struct {
	Name   string `json:"name"`
	Handle string `json:"handle"`
	About  string `json:"about,omitempty"`
	Kind   string `json:"kind"`
}

func WithMentions(field Node, names []Mention) Node {
	if len(names) == 0 {
		return field
	}
	return withProp(field, "mentions", names)
}

func WithLines(n Node, lines int) Node {
	props := make(map[string]any, len(n.Props)+1)
	for k, v := range n.Props {
		props[k] = v
	}
	props["lines"] = lines
	n.Props = props
	return n
}

func WithAction(n Node, action string) Node {
	return withProp(n, "action", action)
}

func WithConfirm(n Node, text string) Node {
	return withProp(n, "confirm", text)
}

func WithConfirmMessage(n Node, title, message string) Node {
	return withProp(WithConfirm(n, title), "confirmMessage", message)
}

const (
	VariantPrimary   = "primary"
	VariantSecondary = "secondary"
	VariantGhost     = "ghost"
	VariantDanger    = "danger"
)

func WithVariant(n Node, variant string) Node {
	return withProp(n, "variant", variant)
}

func WithShortcut(n Node, combo string) Node {
	return withProp(n, "shortcut", combo)
}

func WithAltShortcut(n Node, combo string) Node {
	return withProp(n, "altShortcut", combo)
}

func WithYieldsToText(n Node) Node {
	return withProp(n, "yieldsToText", true)
}

func WithCountdown(n Node, until time.Time, total time.Duration) Node {
	return withProp(n, "countdown", map[string]any{"until": until.UnixMilli(), "total": total.Milliseconds()})
}

func WithPill(n Node, detail, tone string) Node {
	n = withProp(n, "pill", true)
	if detail == "" {
		return n
	}
	return withProp(withProp(n, "detail", detail), "detailTone", tone)
}

func WithDetail(n Node, detail string) Node {
	return withProp(n, "detail", detail)
}

func WithHints(n Node, hints string) Node {
	return withProp(n, "hints", hints)
}

func WithOverflow(n Node) Node {
	return withProp(n, "overflow", true)
}

type MenuWords struct {
	Label   string `json:"label"`
	Detail  string `json:"detail,omitempty"`
	Checked *bool  `json:"checked,omitempty"`
	Group   string `json:"group,omitempty"`
}

func WithMenu(button Node, words MenuWords) Node {
	return withProp(WithOverflow(button), "menu", words)
}

func WithSideEnd(n Node) Node {
	return withProp(n, "side", "end")
}

func WithHelp(n Node, text string) Node {
	return withProp(n, "help", text)
}

func WithPlain(n Node) Node {
	return withProp(n, "plain", true)
}

func WithCorner(n Node) Node {
	return withProp(n, "corner", true)
}

func WithSegmented(n Node) Node {
	return withProp(n, "segmented", true)
}

type HeaderAction struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Glyph        string `json:"glyph"`
	Key          string `json:"key,omitempty"`
	Help         string `json:"help"`
	HelpAnswered string `json:"helpAnswered,omitempty"`
	HelpMany     string `json:"helpAnsweredMany,omitempty"`
	Action       string `json:"action"`
}

func WithHeaderAction(n Node, a HeaderAction) Node {
	return withProp(n, "headerAction", a)
}

func WithTimer(n Node, tone string, since int64) Node {
	return withProp(n, "timer", map[string]any{"tone": tone, "since": since})
}

func WithDock(n Node) Node {
	return withProp(n, "dock", true)
}

func WithForm(n Node) Node {
	return withProp(n, "withForm", true)
}

func WithNeedsAny(n Node, ids []string) Node {
	return withProp(n, "needsAny", ids)
}

func WithNeedsEdit(n Node) Node {
	return withProp(n, "needsEdit", true)
}

func WithLimit(n Node, characters int) Node {
	return withProp(n, "limit", characters)
}

func WithTone(n Node, tone string) Node {
	if tone == "" {
		return n
	}
	return withProp(n, "tone", tone)
}

func WithIconOnly(n Node) Node {
	return withProp(n, "iconOnly", true)
}

func WithHiddenButton(n Node) Node {
	return withProp(n, "hidden", true)
}

func WithRest(n Node) Node {
	return withProp(n, "rest", true)
}

func WithKeyCap(n Node) Node {
	return withProp(n, "keyCap", true)
}

func WithFill(n Node) Node {
	return withProp(n, "fill", true)
}

const (
	ClientHideChat   = "hideChat"
	ClientHideSplit  = "hideSplit"
	ClientPairDevice = "pairDevice"
	// ClientFullLog shows or hides the work of the agent in the chat on the same page. The client keeps it for each session.
	ClientFullLog = "fullLog"

	ClientDocReject   = "docReject"
	ClientDocSkipRest = "docSkipRest"
	ClientDocAside    = "docAside"
)

type ToolOfferProps struct {
	Offer   string `json:"offer"`
	Session string `json:"session"`
	State   string `json:"state"`
	Icon    string `json:"icon,omitempty"`
	Header  string `json:"header,omitempty"`
	Text    string `json:"text"`
	Code    string `json:"code,omitempty"`
	Lead    string `json:"lead,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Button  string `json:"button,omitempty"`
	Help    string `json:"help,omitempty"`
	Tone    string `json:"tone,omitempty"`
	Word    string `json:"word,omitempty"`
	Until   string `json:"until,omitempty"`
	Browser bool   `json:"browser,omitempty"`
	// Quiet is what was offered, for a client that cannot take the offer: it draws one quiet line in place of the card.
	Quiet string `json:"quiet,omitempty"`
}

func ToolOffer(id string, p ToolOfferProps) Node {
	return Node{Type: "toolOffer", ID: id, Props: propsOf(p)}
}

func propsOf(p any) map[string]any {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil
	}
	var props map[string]any
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil
	}
	return props
}

func Offer(id, text, icon string, actions ...Node) Node {
	props := withOptional(map[string]any{"text": text}, "icon", icon)
	return Node{Type: "offer", ID: id, Props: props, Children: actions}
}

const OpensSession = "session"

func WithOpens(n Node, kind string) Node {
	return withProp(n, "opens", kind)
}

const (
	ClientToggleChat = "toggleChat"
	ClientShowChat   = "showChat"
)

func WithClientAction(n Node, action string) Node {
	return withProp(n, "clientAction", action)
}

func WithShownLabel(button Node, label string) Node {
	return withProp(button, "shownLabel", label)
}

func WithDisabled(n Node) Node {
	return withProp(n, "disabled", true)
}

func WithLoading(n Node, verb string) Node {
	return withProp(n, "loading", verb)
}

func WithError(n Node, caption string) Node {
	return withProp(n, "error", caption)
}

func WithAutosave(n Node) Node {
	return withProp(n, "autosave", true)
}

func WithPhoneOnly(n Node) Node {
	return withProp(n, "phoneOnly", true)
}

func WithLive(n Node) Node {
	return withProp(n, "live", true)
}

const TruncateMiddle = "middle"

func WithTruncate(n Node, mode string) Node {
	return withProp(n, "truncate", mode)
}

func WithMono(n Node) Node {
	return withProp(n, "mono", true)
}

func WithCopy(n Node, text string) Node {
	return withProp(n, "copy", text)
}

func WithOpenPage(button Node, workspace, section, page string) Node {
	return withProp(button, "openPage", map[string]any{"workspace": workspace, "section": section, "page": page})
}

func WithPopover(n Node, form Node) Node {
	n.Children = []Node{form}
	return n
}

func WithShort(n Node, text string) Node {
	return withProp(n, "short", text)
}

func WithTwoRows(n Node) Node {
	return withProp(n, "twoRows", true)
}

// WithInline puts the actions of a header beside its title, and shows every option of a select without a menu.
func WithInline(n Node) Node {
	return withProp(n, "inline", true)
}

func WithRows(n Node) Node {
	return withProp(n, "rows", true)
}

func WithAccordion(n Node) Node {
	return withProp(n, "accordion", true)
}

func WithHint(n Node, combo string) Node {
	return withProp(n, "hint", combo)
}

func WithOutline(n Node) Node {
	return withProp(n, "outline", true)
}

func WithDrop(n Node) Node {
	return withProp(n, "drop", true)
}

func WithSecure(textField Node) Node {
	return withProp(textField, propSecure, true)
}

func WithAnchor(n Node, id string) Node {
	return withProp(n, "anchor", id)
}

func WithAsideAction(n Node, action string) Node {
	return withProp(n, "asideAction", action)
}

func WithAnchorRev(n Node, rev int) Node {
	return withProp(n, "anchorRev", rev)
}

func withProp(n Node, key string, value any) Node {
	props := make(map[string]any, len(n.Props)+1)
	for k, v := range n.Props {
		props[k] = v
	}
	props[key] = value
	n.Props = props
	return n
}
func clamp(values []float64, maxValue float64) []float64 {
	out := make([]float64, len(values))
	for i, v := range values {
		out[i] = min(max(v, 0), maxValue)
	}
	return out
}

func withOptional(props map[string]any, key, value string) map[string]any {
	if value != "" {
		props[key] = value
	}
	return props
}
