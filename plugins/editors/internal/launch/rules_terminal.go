package launch

import (
	"slices"

	"clubmate/pkg/contract"
)

type ownTerminal struct {
	Workspace string `json:"workspace"`
	File      string `json:"file"`
	Program   string `json:"program"`
}

func ownTerminals(list []contract.TerminalInstance) map[string]bool {
	runs := map[string]bool{}
	for _, t := range list {
		if OwnTerminal(list, t.ID) {
			runs[t.ID] = t.Process != ""
		}
	}
	return runs
}

func OwnTerminal(list []contract.TerminalInstance, id string) bool {
	return slices.ContainsFunc(list, func(t contract.TerminalInstance) bool { return t.ID == id && t.Once && !t.Exited })
}
