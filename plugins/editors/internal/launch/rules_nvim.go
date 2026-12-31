package launch

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/links"
)

const (
	nvimProgram = "nvim"
	nvimLaunch  = "let g:clubmate_launched=1"
	nvimByLink  = 5 << 20
	nvimMajor   = 0
	nvimMinor   = 10
)

const (
	nvimStart nvimMove = iota
	nvimAwait
	nvimLook
	nvimReplace
	nvimSettle
)

type nvimMove int

type nvimScene struct {
	terminals []contract.TerminalInstance
	here      func(root string) bool
	linked    func(session string) bool
	looked    string
	unsettled time.Duration
}

func decideNvim(n nvimScene) (nvimMove, contract.TerminalInstance) {
	for _, t := range n.terminals {
		if !t.Editor || t.Exited || !n.here(t.Root) {
			continue
		}
		switch {
		case t.Process != "":
			return nvimAwait, t
		case t.ID == n.looked:
			return nvimReplace, t
		}
		return nvimLook, t
	}
	for _, t := range n.terminals {
		if n.unsettled > 0 && !t.Exited && runsNvim(t.Process) && !n.linked(t.Session) {
			return nvimSettle, t
		}
	}
	return nvimStart, contract.TerminalInstance{}
}

func runsNvim(process string) bool {
	program, _, _ := strings.Cut(process, " ")
	return filepath.Base(program) == nvimProgram
}

func hasLink(linked []links.TerminalLink, session string) bool {
	return slices.ContainsFunc(linked, func(l links.TerminalLink) bool { return l.Session == session })
}

// silentNvim are the terminals of the checkout with a Neovim that is not connected.
func silentNvim(list []contract.TerminalInstance, linked []links.TerminalLink, here func(root string) bool) []links.AtRiskTerminal {
	var out []links.AtRiskTerminal
	for _, t := range list {
		nvim := runsNvim(t.Process) || t.Editor && t.Process != ""
		if nvim && !t.Exited && !hasLink(linked, t.Session) && here(cmp.Or(t.WorkRoot, t.Root)) {
			out = append(out, links.AtRiskTerminal{Session: t.Session, Nvim: true})
		}
	}
	return out
}

// endsWith are the terminals that Clubmate opened for Neovim and that end with the worktree: it is their root, or the root of the Neovim in them.
func endsWith(list []contract.TerminalInstance, linked []links.TerminalLink, here func(root string) bool) []contract.TerminalInstance {
	var out []contract.TerminalInstance
	for _, t := range list {
		moved := slices.ContainsFunc(linked, func(l links.TerminalLink) bool { return l.Session == t.Session && here(l.Root) })
		if t.Editor && !t.Exited && (here(t.Root) || moved) {
			out = append(out, t)
		}
	}
	return out
}

func nvimArgv(nvim, client string, file *spot) []string {
	argv := []string{nvim, "--cmd", nvimLaunch}
	if client != "" {
		argv = append(argv, "--cmd", "luafile "+strings.ReplaceAll(client, " ", `\ `))
	}
	if file == nil {
		return argv
	}
	if file.Line > 0 {
		argv = append(argv, fmt.Sprintf("+call cursor(%d,%d)|normal! zz", file.Line, max(file.Col, 1)))
	}
	return append(argv, "--", file.File)
}

func oldNvim(version string) bool {
	fields := strings.Fields(version)
	if len(fields) < 2 {
		return false
	}
	numbers := strings.SplitN(strings.TrimPrefix(fields[1], "v"), ".", 3)
	if len(numbers) < 2 {
		return false
	}
	major, err := strconv.Atoi(numbers[0])
	minor, wrong := strconv.Atoi(numbers[1])
	return err == nil && wrong == nil && (major < nvimMajor || major == nvimMajor && minor < nvimMinor)
}
