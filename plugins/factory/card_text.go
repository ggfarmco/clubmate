package main

import "strings"

type promptLine func(format string, args ...any)

// writeCard is the part about the card that every prompt has. Each prompt adds its own branch, pull request and place after it.
func writeCard(line promptLine, c Card, lands string) {
	line("## Card #%s: %s", cardNo(c), c.Title)
	if c.Text != "" {
		line("%s", c.Text)
	}
	if c.AcceptWhen != "" {
		line("Accept when: %s", c.AcceptWhen)
	}
	if len(c.Conditions) > 0 {
		line("Conditions: %s", strings.Join(c.Conditions, ", "))
	}
	if lands != "" {
		line(promptLands, lands)
	}
}

func writeChanges(line promptLine, stat DiffStat, patch string) {
	line("## Changes")
	if patch == noDiffYet || patch == noBranchYet {
		line("%s", patch)
		return
	}
	line("%d files, +%d -%d", stat.Files, stat.Added, stat.Removed)
	line("%s", patch)
}

func writeThread(line promptLine, entries []Entry) {
	tail := threadTail(entries)
	if len(tail) == 0 {
		return
	}
	line("")
	line("## Thread (oldest first)")
	for _, e := range tail {
		line("- %s", entryLine(e))
	}
}
