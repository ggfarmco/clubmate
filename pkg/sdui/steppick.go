package sdui

const (
	MovesNext    = "next"
	MovesBack    = "back"
	MovesFrom    = "from"
	MovesReturns = "returns"

	GroupVacant = "vacant"
)

var StepGroupKinds = []string{MovesNext, MovesBack, MovesFrom, MovesReturns, GroupVacant}

type StepRef struct {
	ID     string `json:"id,omitempty"`
	Label  string `json:"label,omitempty"`
	Note   string `json:"note,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type StepGroup struct {
	Kind  string    `json:"kind,omitempty"`
	Title string    `json:"title"`
	Note  string    `json:"note,omitempty"`
	Steps []StepRef `json:"steps,omitempty"`
}

type StepPick struct {
	Who    string      `json:"who"`
	Lines  []string    `json:"lines,omitempty"`
	Open   string      `json:"open,omitempty"`
	Groups []StepGroup `json:"groups,omitempty"`
}

type StepTray struct {
	Steps []string `json:"steps"`
	From  string   `json:"from,omitempty"`
	To    string   `json:"to,omitempty"`
	Also  string   `json:"also,omitempty"`
	Title string   `json:"title,omitempty"`
	Note  string   `json:"note,omitempty"`
}

type StepMarks struct {
	No      int       `json:"no,omitempty"`
	Short   string    `json:"short,omitempty"`
	Vacant  bool      `json:"vacant,omitempty"`
	Decides string    `json:"decides,omitempty"`
	Also    string    `json:"also,omitempty"`
	Counts  string    `json:"counts,omitempty"`
	Pick    *StepPick `json:"pick,omitempty"`
}

type GraphPath struct {
	Main  []string   `json:"main"`
	Trays []StepTray `json:"trays,omitempty"`
}

type HeaderPick struct {
	Node      string     `json:"node"`
	Hints     string     `json:"hints"`
	Entries   []KeyEntry `json:"entries,omitempty"`
	Keys      string     `json:"keys,omitempty"`
	KeysShort string     `json:"keysShort,omitempty"`
}

func WithRoutePlan(n Node, summary string, trays []StepTray) Node {
	n.Props = withOptional(n.Props, "summary", summary)
	if len(trays) > 0 {
		n.Props["trays"] = trays
	}
	return n
}
