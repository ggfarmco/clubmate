package main

import (
	"errors"
	"fmt"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
)

const (
	forClose   = "close"
	forRestart = "restart"
)

// closing is a terminal that is about to end. process is empty when nothing runs in it.
type closing struct {
	title   string
	process string
	editor  bool
	verb    string
	files   []string
	unknown bool
}

func closeQuestion(c closing) contract.TerminalBusy {
	switch {
	case c.process == "":
		return contract.TerminalBusy{}
	case len(c.files) == 0 && !c.unknown:
		if c.editor {
			return contract.TerminalBusy{}
		}
		return contract.TerminalBusy{Busy: true, Process: c.process}
	}
	word, lead := "Close", ""
	if c.verb == forRestart {
		word, lead = "Restart", "This will open a shell. "
	}
	q := contract.TerminalClose{
		Title: fmt.Sprintf("%s “%s”?", word, c.title), Files: c.files,
		Text: lead + editorapi.LostText(len(c.files), c.unknown), Button: word,
	}
	if len(c.files) > 0 {
		q.Button = "Discard and " + strings.ToLower(word)
	}
	return contract.TerminalBusy{Busy: true, Process: c.process, Close: &q}
}

func agentRefusal(title string, asked contract.TerminalBusy) error {
	switch {
	case asked.Close == nil:
		return nil
	case len(asked.Close.Files) > 0:
		return fmt.Errorf("terminal “%s” has unsaved changes: %s. Ask the user to save them or to close it", title, strings.Join(asked.Close.Files, ", "))
	}
	return errors.New(editorapi.UnsavedUnknown + " Ask the user to close terminal “" + title + "”.")
}
