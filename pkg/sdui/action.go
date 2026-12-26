package sdui

const (
	DoEvent    = "event"
	DoSet      = "set"
	DoToggle   = "toggle"
	DoPush     = "push"
	DoReplace  = "replace"
	DoPop      = "pop"
	DoPresent  = "present"
	DoDismiss  = "dismiss"
	DoCopy     = "copy"
	DoOpenURL  = "openUrl"
	DoShare    = "share"
	DoFocus    = "focus"
	DoScrollTo = "scrollTo"
	DoNative   = "native"
	DoSeq      = "seq"

	OnTap      = "tap"
	OnSelect   = "select"
	OnSubmit   = "submit"
	OnChange   = "change"
	OnAppear   = "appear"
	OnExpand   = "expand"
	OnCollapse = "collapse"
	OnSort     = "sort"
	OnDrop     = "drop"
	OnMenu     = "menu"

	OfflineQueue  = "queue"
	OfflineRefuse = "refuse"
)

// Change is the field that an event sets, with the names of its values.
type Change struct {
	Field string            `json:"field"`
	Value string            `json:"value"`
	Label string            `json:"label"`
	Names map[string]string `json:"names,omitempty"`
}

type Action struct {
	Do         string         `json:"do"`
	Action     string         `json:"action,omitempty"`
	Value      any            `json:"value,omitempty"`
	Target     any            `json:"target,omitempty"`
	Offline    string         `json:"offline,omitempty"`
	Title      any            `json:"title,omitempty"`
	Confirm    any            `json:"confirm,omitempty"`
	Optimistic []OptimisticOp `json:"optimistic,omitempty"`
	Change     *Change        `json:"change,omitempty"`
	State      string         `json:"state,omitempty"`
	Route      string         `json:"route,omitempty"`
	Params     map[string]any `json:"params,omitempty"`
	Kind       string         `json:"kind,omitempty"`
	Then       *Action        `json:"then,omitempty"`
	Steps      []Action       `json:"steps,omitempty"`
}

type OptimisticOp struct {
	Op    string          `json:"op"`
	ID    string          `json:"id"`
	Prop  string          `json:"prop,omitempty"`
	Props map[string]any  `json:"props,omitempty"`
	Rows  []OptimisticRow `json:"rows,omitempty"`
}

type OptimisticRow struct {
	Op     string         `json:"op"`
	ID     any            `json:"id,omitempty"`
	Before string         `json:"before,omitempty"`
	Row    map[string]any `json:"row,omitempty"`
	Props  map[string]any `json:"props,omitempty"`
}

func Event(action string) Action {
	return Action{Do: DoEvent, Action: action}
}

func Push(route string, params map[string]any, title any) Action {
	return Action{Do: DoPush, Route: route, Params: params, Title: title}
}

func Seq(steps ...Action) Action {
	return Action{Do: DoSeq, Steps: steps}
}
