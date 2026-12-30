package main

import (
	"slices"
	"strings"

	"clubmate/plugins/agents/harness"
)

const quietText = "[Clubmate night session] This is a night session of the Factory. Nobody reads a question here. Do not write files, use the network or ask for more access: that is refused and can end your turn before you answer. End with the tool that your prompt names."

var (
	quietReads = []string{"Read", "Grep", "Glob"}
	quietTools = []string{
		"factory_council_answer", "factory_day", "factory_card", "factory_cards", "factory_thread", "factory_memory_note",
		"agents_transcript", "agents_search",
		"wiki_read", "wiki_search", "memory_search",
		"backlog_get", "backlog_list",
	}
)

func quietAnswer(call discussCall, options []harness.PermissionOption) harness.PermissionOutcome {
	name, ours := strings.CutPrefix(call.tool, discussTools)
	if ours && slices.Contains(quietTools, name) {
		if out, ok := allowOnce(options); ok {
			return out
		}
	}
	return nightOutcome(options)
}

func quietAllow() []string {
	out := make([]string, 0, len(quietTools))
	for _, name := range quietTools {
		out = append(out, discussTools+name)
	}
	return out
}
