package main

import (
	"clubmate/plugins/factory/internal/dossier"
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxBrief = 160
	maxNow   = 120

	nowPrompt     = "In factory_step_done give now: one sentence of at most %d characters that says where the card stands, in the language of the card's text. Say what is done and what comes next, not \"it waits for you\", and name no file or function. The user reads it on the card until the next agent works."
	analystPrompt = "Give also what, why and how: what this card does, why it is needed, and how it is done, each one sentence of at most %d characters, in the language of the card's text, for a person who did not follow the work, with no file or function names. They are the first thing on the card. They are required while the card has none; later give only the one that changed."
	howPrompt     = "When you give a document of kind plan, give how too: how the plan does the work, one sentence of at most %d characters, in the language of the card's text, with no file or function names. It takes the place of How on the card."
)

// Brief is what the card does, why, and how: the three short answers at the top of its page.
type Brief struct {
	What string `json:"what,omitempty"`
	Why  string `json:"why,omitempty"`
	How  string `json:"how,omitempty"`
}

// NowLine is the sentence about now that an agent left at the end of a step. Each way back takes it off.
type NowLine struct {
	Text string    `json:"text"`
	Step string    `json:"step"`
	At   time.Time `json:"at"`
}

type briefArgs struct {
	What string `json:"what"`
	Why  string `json:"why"`
	How  string `json:"how"`
	Now  string `json:"now"`
}

// briefNeed says which of the short texts the end of a step must give, and which it may give.
type briefNeed struct {
	Analyst, Plan bool
	Has           Brief
}

func briefNeedOf(b Board, c Card, plan bool) briefNeed {
	s, ok := analystStepOf(b)
	n := briefNeed{Analyst: ok && s.ID == c.Step && c.Part == nil, Plan: plan && c.Part == nil}
	if c.Brief != nil {
		n.Has = *c.Brief
	}
	return n
}

// shortTexts are the brief and the sentence about now that the end of a step leaves on its card.
type shortTexts struct {
	Brief Brief
	Now   string
}

// short checks the short texts of a step with its documents, since a plan asks for a new How. A step that suggests closing the card, gives the cards of an epic or checks one gives none.
func (args stepDoneArgs) short(b Board, c Card, without bool) ([]dossier.Source, shortTexts, error) {
	named, err := dossier.CleanSources(args.Docs)
	if err != nil || without {
		return named, shortTexts{}, err
	}
	plan := slices.ContainsFunc(named, func(s dossier.Source) bool { return s.Kind == dossier.KindPlan })
	brief, now, err := args.check(briefNeedOf(b, c, plan))
	return named, shortTexts{Brief: brief, Now: now}, err
}

func (t shortTexts) put(c *Card, at time.Time) {
	if t.Now != "" {
		c.Now = &NowLine{Text: t.Now, Step: c.Step, At: at}
	}
	if t.Brief != (Brief{}) {
		c.Brief = &t.Brief
	}
}

// check returns the brief of the card after this step and the sentence about now.
func (args briefArgs) check(n briefNeed) (Brief, string, error) {
	out := n.Has
	for _, f := range []struct {
		name, text string
		into       *string
		may, must  bool
	}{
		{"what", args.What, &out.What, n.Analyst, n.Analyst && n.Has.What == ""},
		{"why", args.Why, &out.Why, n.Analyst, n.Analyst && n.Has.Why == ""},
		{"how", args.How, &out.How, n.Analyst || n.Plan, n.Plan || n.Analyst && n.Has.How == ""},
	} {
		text, err := shortText(f.name, f.text, maxBrief)
		switch {
		case err != nil:
			return Brief{}, "", err
		case text == "" && f.must:
			return Brief{}, "", fmt.Errorf("invalid_params: %s is missing: say it in one sentence of at most %d characters", f.name, maxBrief)
		case text != "" && !f.may && f.name == "how":
			return Brief{}, "", fmt.Errorf("invalid_params: how comes only from the Analyst's step or with a document of kind plan")
		case text != "" && !f.may:
			return Brief{}, "", fmt.Errorf("invalid_params: %s comes only from the Analyst's step", f.name)
		case text != "":
			*f.into = text
		}
	}
	now, err := shortText("now", args.Now, maxNow)
	switch {
	case err != nil:
		return Brief{}, "", err
	case now == "":
		return Brief{}, "", fmt.Errorf("invalid_params: now is missing: say in one sentence where the card stands, at most %d characters", maxNow)
	}
	return out, now, nil
}

func shortText(name, text string, most int) (string, error) {
	text = strings.TrimSpace(text)
	switch n := len([]rune(text)); {
	case strings.ContainsAny(text, "\r\n"):
		return "", fmt.Errorf("invalid_params: %s must be one line", name)
	case n > most:
		return "", fmt.Errorf("invalid_params: %s is %d characters, %d at most", name, n, most)
	}
	return text, nil
}

func briefPrompt(b Board, c Card, step Step) string {
	c.Step = step.ID
	lines := []string{fmt.Sprintf(nowPrompt, maxNow)}
	switch n := briefNeedOf(b, c, false); {
	case n.Analyst:
		lines = append(lines, fmt.Sprintf(analystPrompt, maxBrief))
	case c.Part == nil:
		lines = append(lines, fmt.Sprintf(howPrompt, maxBrief))
	}
	return strings.Join(lines, "\n")
}

const leadLabel = 60

var (
	leadLink  = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	leadMarks = strings.NewReplacer("**", "", "__", "", "`", "", "~~", "")
	leadRule  = regexp.MustCompile(`^([-*_=]\s*){3,}$`)
	leadHTML  = regexp.MustCompile(`^<[/!a-zA-Z]`)
)

// leadOf is the first real paragraph of a card's text: without headings, labels, rules, tables, HTML and code, and not a repeat of the title. A paragraph that only announces the next one, with a colon at its end, comes with that one.
func leadOf(text, title string) string {
	var lead []string
	fence, label := "", ""
	done := func() (string, bool) {
		line := strings.Join(strings.Fields(strings.Join(lead, " ")), " ")
		lead = nil
		switch {
		case line == "" || strings.EqualFold(line, title):
			return label, false
		case label != "":
			return label + " " + line, true
		case strings.HasSuffix(line, ":"):
			label = line
			return label, false
		}
		return line, true
	}
	for raw := range strings.Lines(text) {
		line := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(line, fence) {
				fence = ""
			}
			continue
		}
		marker := listMarker.FindString(line)
		skip := leadSkips(line)
		if skip || marker != "" {
			if out, ok := done(); ok {
				return out
			}
			if label != "" && skip && line != "" {
				return label
			}
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:3]
		}
		if !skip {
			lead = append(lead, leadPlain(strings.TrimPrefix(line, marker)))
		}
	}
	out, _ := done()
	return out
}

func leadSkips(line string) bool {
	bold := strings.TrimSuffix(strings.TrimSuffix(line, ":"), ".")
	switch {
	case line == "", strings.HasPrefix(line, "#"), strings.HasPrefix(line, "|"), strings.HasPrefix(line, "```"), strings.HasPrefix(line, "~~~"):
		return true
	case leadRule.MatchString(line), leadHTML.MatchString(line):
		return true
	case strings.HasPrefix(bold, "**") && strings.HasSuffix(bold, "**") && len(bold) > 4 && !strings.Contains(bold[2:len(bold)-2], "**"):
		return true
	}
	return strings.HasSuffix(strings.Trim(line, "*_ "), ":") && len([]rune(line)) <= leadLabel
}

func leadPlain(line string) string {
	line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
	return leadMarks.Replace(leadLink.ReplaceAllString(line, "$1"))
}

// nowFacts are the sentences that can say where a card stands. Halted says that it waits for something that no agent moves on.
type nowFacts struct {
	Line   string
	Halted bool
	Live   string
	Back   string
	Now    string
}

// nowLine is the one sentence of now. The sentence of an agent never stands after a way back: the move takes it off the card.
func nowLine(f nowFacts) string {
	if f.Halted {
		return f.Line
	}
	return cmp.Or(f.Live, f.Now, f.Back, f.Line)
}
