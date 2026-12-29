package asking

const (
	pageEnd    = "end"
	pagePutOff = "putOff"
)

type Pass struct {
	From    string `json:"from,omitempty"`
	Current string `json:"current,omitempty"`

	Later []string `json:"later,omitempty"`

	Answered int    `json:"answered,omitempty"`
	Last     string `json:"last,omitempty"`
	Items    bool   `json:"items,omitempty"`
	Form     string `json:"form,omitempty"`
	Back     string `json:"back,omitempty"`
	More     int    `json:"more,omitempty"`
	Whole    bool   `json:"whole,omitempty"`
	Note     string `json:"note,omitempty"`
	Rev      int    `json:"rev,omitempty"`
	Pick     string `json:"pick,omitempty"`
	Err      string `json:"err,omitempty"`
	Gone     bool   `json:"gone,omitempty"`
	Shown    Shown  `json:"shown,omitzero"`
}

type Draft struct {
	Step  string
	Level int
	Note  string
	Rev   int
}

type Shown struct {
	Kind    string   `json:"kind,omitempty"`
	Session string   `json:"session,omitempty"`
	Request string   `json:"request,omitempty"`
	Card    string   `json:"card,omitempty"`
	Icon    string   `json:"icon,omitempty"`
	Place   string   `json:"place,omitempty"`
	Crumb   string   `json:"crumb,omitempty"`
	Opens   string   `json:"opens,omitempty"`
	Fields  []string `json:"fields,omitempty"`
}

func (p *Pass) Page() string {
	switch {
	case p.Current != "":
		return p.Current
	case len(p.Later) > 0:
		return pagePutOff
	}
	return pageEnd
}
