package agentpick

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	TalkHint  = "What would you like to discuss? (Optional)"
	talkLines = 3
	pickPart  = "/pick"
	agentWord = "Agent"
)

// ForTalk blocks the agents that can't hold a discussion, with the reason, and starts on one that can.
func (c Catalog) ForTalk() Catalog {
	c.Agents = slices.Clone(c.Agents)
	first, moved := -1, false
	for i := range c.Agents {
		a := &c.Agents[i]
		why := a.Can.Actions[agentsapi.ActionDiscuss].Text
		a.Blocked = cmp.Or(a.Blocked, why)
		if a.Blocked == "" && first < 0 {
			first = i
		}
		if why != "" && a.Default {
			a.Default, moved = false, true
		}
	}
	if moved && first >= 0 {
		c.Agents[first].Default = true
	}
	return c
}

func (p Pick) forTalk(c Catalog) Pick {
	if c.Refusal(p.Agent, agentsapi.ActionDiscuss) != "" {
		return Pick{}
	}
	return p
}

func TalkRow(owner string, c Catalog, p Pick) sdui.Node {
	return sdui.HStack(sdui.MutedText(agentWord), Control(c.ForTalk(), p.forTalk(c), Panel{Owner: owner, Action: DraftAction}))
}

type TalkForm struct {
	Owner   string
	Field   string
	Number  string
	Timer   bool
	Catalog Catalog
	Pick    Pick
	Narrow  bool
}

func (f TalkForm) Rows() []sdui.Node {
	cat, row := f.Catalog.ForTalk(), TalkRow(f.Owner, f.Catalog, f.Pick)
	line := cat.Agent(f.Pick.forTalk(f.Catalog).Agent).Label + " reads the card and asks you. It changes no files."
	if f.Timer {
		line += " The timer stops while you talk."
	}
	if f.Narrow {
		row = sdui.HStack(sdui.MutedText(agentWord), sdui.Select(f.Owner+pickPart, cat.options(), text(f.Pick.forTalk(f.Catalog).settled(cat))))
	}
	return []sdui.Node{sdui.StrongText("Discuss " + f.Number + " with a new agent"), sdui.Text(line), row, sdui.WithLines(sdui.TextField(f.Field, "", TalkHint), talkLines)}
}

func (f TalkForm) Picked(values map[string]any) (pick Pick, about string) {
	about, _ = values[f.Field].(string)
	about = strings.TrimSpace(about)
	if value, ok := values[f.Owner+pickPart].(string); ok {
		if json.Unmarshal([]byte(value), &pick) == nil && f.Catalog.Refusal(pick.Agent, agentsapi.ActionDiscuss) == "" {
			return pick, about
		}
	}
	return f.Pick.forTalk(f.Catalog).settled(f.Catalog.ForTalk()), about
}

func (p Pick) settled(c Catalog) Pick {
	p.Agent = c.Agent(p.Agent).Agent
	return p
}

func (c Catalog) options() []sdui.Option {
	agents := c.Agents
	if len(agents) == 0 {
		agents = []Agent{c.Agent("")}
	}
	var out []sdui.Option
	for _, a := range agents {
		if a.Blocked != "" {
			continue
		}
		for _, o := range withDefault(a.Models) {
			p := Pick{Agent: a.Agent, Model: normal(o.Value)}
			out = append(out, sdui.Option{Value: text(p), Label: c.Words(p)})
		}
	}
	return out
}

func text(p Pick) string {
	raw, _ := json.Marshal(p)
	return string(raw)
}
