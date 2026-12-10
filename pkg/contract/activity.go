package contract

import "strings"

const TopicActivities = "activities"

const (
	ActivitySession  = "session"
	ActivityNvim     = "nvim"
	ActivityTerminal = "terminal"
	ActivityPage     = "page"
)

const (
	StateRunning    = "running"
	StateNeedsYou   = "needsYou"
	StateDone       = "done"
	StateExited     = "exited"
	StateNotStarted = "notStarted"
)

const MaxActivities = 500

type Activity struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Glyph string `json:"glyph,omitempty"`
	Model string `json:"model,omitempty"`
	Root  string `json:"root,omitempty"`
	State string `json:"state"`
	Word  string `json:"word"`
	Ask   bool   `json:"ask,omitempty"`
}

type Activities struct {
	Workspace string     `json:"workspace"`
	Plugin    string     `json:"plugin"`
	List      []Activity `json:"list"`
}

func ActivityID(plugin, local string) string {
	return plugin + ":" + local
}

func LocalIDs(ids []string, plugin string) []string {
	prefix := plugin + ":"
	var out []string
	for _, id := range ids {
		if local, ok := strings.CutPrefix(id, prefix); ok && local != "" {
			out = append(out, local)
		}
	}
	return out
}

func (s UIScreen) HasViews() bool {
	return len(s.Views) > 0 || len(s.ViewsBehind) > 0 || s.ViewsKeys != ""
}

func (s UIScreen) ViewLocals(plugin string) []string {
	return LocalIDs(s.Views, plugin)
}

func (s UIScreen) ViewLocalsBehind(plugin string) []string {
	return LocalIDs(s.ViewsBehind, plugin)
}

func (s UIScreen) KeysLocal(plugin string) string {
	if local := LocalIDs([]string{s.ViewsKeys}, plugin); len(local) == 1 {
		return local[0]
	}
	return ""
}
