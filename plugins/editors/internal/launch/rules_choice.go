package launch

import "clubmate/plugins/internal/editorapi"

type Choice struct {
	Editor   string `json:"editor,omitempty"`
	Command  string `json:"command,omitempty"`
	Terminal bool   `json:"terminal,omitempty"`
}

type Draft struct {
	Command  string `json:"command,omitempty"`
	Terminal *bool  `json:"terminal,omitempty"`
	Open     bool   `json:"open,omitempty"`
}

type choosing struct {
	Choice Choice
	Draft  Draft
}

func (c choosing) pick(id string) choosing {
	if id == CommandID {
		c.Draft.Open = c.Draft.Open || c.Choice.Command == ""
		return c
	}
	switch {
	case c.Draft.Open:
		c.Draft.Open = false
	case c.Choice.Command != "":
		c.Draft = Draft{Command: c.Choice.Command, Terminal: new(c.Choice.Terminal)}
	}
	c.Choice = Choice{Editor: id}
	return c
}

func (c choosing) typed(text string) choosing {
	was, terminal := c.Choice.Command, new(c.Choice.Terminal)
	if c.Draft.Open {
		was, terminal = c.Draft.Command, c.Draft.Terminal
	}
	if !sameProgram(was, text) {
		terminal = nil
	}
	c.Draft = Draft{Command: text, Terminal: terminal, Open: true}
	return c
}

func (c choosing) runsIn(terminal bool) choosing {
	if c.Draft.Open {
		c.Draft.Terminal = new(terminal)
	} else if c.Choice.Command != "" {
		c.Choice.Terminal = terminal
	}
	return c
}

func (c choosing) settled() choosing {
	return use(c.Draft.Command, c.Draft.inTerminal())
}

func use(text string, terminal bool) choosing {
	return choosing{Choice: Choice{Command: text, Terminal: terminal}}
}

func (d Draft) inTerminal() bool {
	if d.Terminal != nil {
		return *d.Terminal
	}
	return d.Command == "" || runsInTerminal(d.Command)
}

func runsInTerminal(text string) bool {
	c, err := split(text)
	return err == nil && c.consoleEditor() != ""
}

func sameProgram(a, b string) bool {
	x, err := split(a)
	y, wrong := split(b)
	return err == nil && wrong == nil && x.prog() == y.prog()
}

func neovimOnly() *Refusal {
	return &Refusal{"Reviews open in " + editorapi.NeovimName + " or in a command.", "Give command, such as git diff {range}."}
}

func unknownEditor(ref string) *Refusal {
	return &Refusal{"Clubmate doesn’t know the editor " + ref + ".", "Give its command instead."}
}
