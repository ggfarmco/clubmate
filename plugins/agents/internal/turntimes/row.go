package turntimes

import (
	"regexp"
	"strings"
	"time"
)

const Version = 1

var claudeModel = regexp.MustCompile(`^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-\d{6,8})?(?:\[[^\]]*\])?$`)

type Row struct {
	V             int       `json:"v"`
	ID            string    `json:"id"`
	Session       string    `json:"s"`
	Workspace     string    `json:"ws"`
	ClaudeSession string    `json:"cs,omitempty"`
	Agent         string    `json:"agent"`
	Model         string    `json:"model,omitempty"`
	Turn          int       `json:"turn"`
	Seq           int64     `json:"seq"`
	Last          int64     `json:"last"`
	Off           int64     `json:"off"`
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	Hidden        bool      `json:"hidden,omitempty"`
	Cut           bool      `json:"cut,omitempty"`
	Own           bool      `json:"own,omitempty"`
	Parts         Parts     `json:"parts"`
	Limit         int64     `json:"limit,omitempty"`
	Tools         []Tool    `json:"tools,omitempty"`
	Inner         []Tool    `json:"inner,omitempty"`
	Tokens        *Tokens   `json:"tokens,omitempty"`
}

type Parts struct {
	Tools   int64 `json:"tools,omitempty"`
	User    int64 `json:"user,omitempty"`
	Slot    int64 `json:"slot,omitempty"`
	Gate    int64 `json:"gate,omitempty"`
	Child   int64 `json:"child,omitempty"`
	Checks  int64 `json:"checks,omitempty"`
	Unknown int64 `json:"unknown,omitempty"`
	Model   int64 `json:"model,omitempty"`
}

type Tool struct {
	Name        string  `json:"n"`
	Exact       []int64 `json:"c,omitempty"`
	Estimated   []int64 `json:"e,omitempty"`
	Wait        int64   `json:"wait,omitempty"`
	Line        int64   `json:"line,omitempty"`
	Failed      int     `json:"fail,omitempty"`
	Cut         int     `json:"cut,omitempty"`
	Background  int     `json:"bg,omitempty"`
	NotMeasured int     `json:"nm,omitempty"`
	NeverRan    int     `json:"no,omitempty"`
	Tokens      int64   `json:"tok,omitempty"`
	Top         *Top    `json:"top,omitempty"`
}

type Top struct {
	Call      string `json:"call"`
	Run       int64  `json:"run"`
	Estimated bool   `json:"est,omitempty"`
}

type Tokens struct {
	Requests  int64 `json:"n,omitempty"`
	Out       int64 `json:"out"`
	Fresh     int64 `json:"fresh"`
	Reread    int64 `json:"reread"`
	SubFresh  int64 `json:"sub,omitempty"`
	SubReread int64 `json:"subre,omitempty"`
	Advisor   int64 `json:"adv,omitempty"`
}

func ModelLabel(id string) string {
	m := claudeModel.FindStringSubmatch(id)
	if m == nil {
		return id
	}
	name := strings.ToUpper(m[1][:1]) + m[1][1:] + " " + m[2]
	if m[3] != "" {
		name += "." + m[3]
	}
	return name
}

func (t Tool) calls() int {
	return len(t.Exact) + len(t.Estimated) + t.NotMeasured + t.NeverRan
}

func (p *Parts) add(o Parts) {
	p.Tools += o.Tools
	p.User += o.User
	p.Slot += o.Slot
	p.Gate += o.Gate
	p.Child += o.Child
	p.Checks += o.Checks
	p.Unknown += o.Unknown
	p.Model += o.Model
}

func (t *Tokens) add(o Tokens) {
	t.Requests += o.Requests
	t.Out += o.Out
	t.Fresh += o.Fresh
	t.Reread += o.Reread
	t.SubFresh += o.SubFresh
	t.SubReread += o.SubReread
	t.Advisor += o.Advisor
}
