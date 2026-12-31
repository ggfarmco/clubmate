package launch

import (
	"fmt"
	"path/filepath"
	"slices"
	"unicode/utf8"

	"clubmate/plugins/internal/editorapi"
)

type verdict int

const (
	refuse verdict = iota
	offer
	start
	startQuietly
)

var pressers = []string{agentsPlugin, "docs", "wiki", "backlog", "hooks", "factory", "git"}

type found struct {
	at      string
	command command
}

type nvimState struct {
	found  bool
	wasOff bool
}

type target struct {
	ID       string
	Name     string
	Program  string
	Neovim   bool
	Terminal bool
	Gone     bool
	Problem  string

	text    string
	at      string
	known   known
	command command
}

func mayLaunch(who Who, from string, terminal bool) verdict {
	switch {
	case who.Caller != "":
		return offer
	case who.Agent:
		return refuse
	case from != editorapi.FromPhone && (who.User || from == editorapi.FromMac && slices.Contains(pressers, who.Via)):
		return start
	case terminal && (who.Via == phonePlugin || from == editorapi.FromPhone && (who.User || slices.Contains(pressers, who.Via))):
		return startQuietly
	}
	return refuse
}

func mayChoose(who Who) verdict {
	switch {
	case who.Caller != "":
		return offer
	case who.Agent:
		return refuse
	case who.User || who.Via == agentsPlugin:
		return start
	}
	return refuse
}

func mayOpenWorktree(who Who, from string) verdict {
	switch {
	case who.Agent || who.Caller != "" || who.Via == phonePlugin || from == editorapi.FromPhone:
		return refuse
	case who.User || slices.Contains(pressers, who.Via):
		return start
	}
	return refuse
}

func targetOf(what string, c Choice, nvim nvimState, f found) target {
	switch {
	case c.Command != "":
		t := target{ID: CommandID, Name: f.command.name(), Program: programName(f.command.prog()), Terminal: c.Terminal || what == ForReviews, text: c.Command, at: f.at, command: f.command}
		if f.at == "" {
			t.Gone, t.Problem = true, editorapi.NotFound(t.Program)
		}
		return t
	case c.Editor != "" && c.Editor != editorapi.NeovimID:
		k, _ := knownBy(c.Editor)
		t := target{ID: k.id, Name: k.name, Program: k.name, at: f.at, known: k}
		if f.at == "" {
			t.Gone, t.Problem = true, editorapi.NotFound(k.name)
		}
		return t
	case c.Editor == editorapi.NeovimID || nvim.found && !nvim.wasOff:
		t := target{ID: editorapi.NeovimID, Name: editorapi.NeovimName, Program: editorapi.NeovimName, Neovim: true}
		if !nvim.found {
			t.Gone, t.Problem = true, editorapi.NeovimMissing
		}
		return t
	}
	return target{Problem: editorapi.NoEditorChosen}
}

func (n nvimState) lists(files, reviews target) bool {
	return files.Neovim || n.found && (reviews.Neovim || !n.wasOff)
}

func (t target) gone() string {
	switch {
	case t.ID == CommandID:
		return editorapi.CommandGone(t.Program)
	case t.Neovim:
		return editorapi.NeovimMissing
	}
	return editorapi.EditorGone(t.Name)
}

func (t target) needsTerminal() string {
	if t.ID != CommandID || t.Terminal {
		return ""
	}
	return t.command.consoleEditor()
}

func (t target) argv(p spot) []string {
	if t.ID == CommandID {
		return fileArgv(t.command.at(t.at), p)
	}
	return t.known.argv(t.at, p)
}

func stateOf(files, reviews target, listed string) editorapi.State {
	st := editorapi.State{Problem: files.Problem}
	if files.ID != "" {
		st.Open = &editorapi.Target{ID: files.ID, Name: files.Name, Terminal: files.Terminal}
	}
	if files.ID != "" && files.ID != CommandID {
		st.Worktree = &editorapi.Target{ID: files.ID, Name: files.Name}
	}
	if reviews.ID != "" {
		st.Review = &editorapi.ReviewTarget{ID: reviews.ID, Name: reviews.Name, Counts: reviews.Neovim, ComparesItself: !reviews.Neovim && reviews.command.comparesItself(), Gone: reviews.Gone}
	}
	if listed != "" {
		st.Places = &editorapi.Target{ID: editorapi.NeovimID, Name: listed}
		if listed != editorapi.NeovimName {
			st.Places.ID = files.ID
		}
	}
	return st
}

func filesOnly(name string) string {
	return name + " opens files, not folders. Open a file instead."
}

func onTheMac(file, name string) string {
	return fmt.Sprintf("%s opens in %s. Open it on the Mac.", filepath.Base(file), name)
}

func needsTerminal(name string) string {
	return name + " needs a terminal. In Settings › Code and terminal, set Runs in to Clubmate terminal."
}

func terminalsOff(what, name string) string {
	return "Terminals is off. Turn it on in Settings to open " + what + " in " + name + "."
}

func startFailed(t target, e Ended) string {
	switch {
	case e.Code == 0 && !e.Running:
		return ""
	case t.needsTerminal() != "":
		return needsTerminal(t.needsTerminal())
	case e.Running:
		return ""
	case e.Last != "":
		return fmt.Sprintf("%s didn’t open the file: %s", t.Name, e.Last)
	}
	return fmt.Sprintf("%s exited (code %d).", t.Name, e.Code)
}

func column(text string, byteCol int) int {
	if byteCol <= 1 {
		return byteCol
	}
	return utf8.RuneCountInString(text[:min(byteCol-1, len(text))]) + 1
}
