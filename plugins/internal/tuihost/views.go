package tuihost

import (
	"cmp"
	"fmt"
	"path/filepath"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	RestartAction = "restart"
	ProcessNodeID = "process"
	noName        = "[No Name]"
)

func (o *Host[C, X]) paneName() string {
	return cmp.Or(o.spec.Pane, o.spec.Name)
}

func processView(text, action string) sdui.Node {
	props := sdui.EmptyProps{Center: true}
	if action != "" {
		button := sdui.Button(RestartAction, action, "")
		props.Action = &button
	}
	n := sdui.EmptyState(text, props)
	n.ID = ProcessNodeID
	return n
}

func StartingView(name string) sdui.Node {
	return processView("Starting "+name+"…", "")
}

func IdleView(name string) sdui.Node {
	return processView(name+" is not running", "Start")
}

func MissingView(err error) sdui.Node {
	return sdui.Empty(err.Error())
}

func RunningView(sessionID string) sdui.Node {
	return sdui.Surface(sessionID)
}

func ExitedView(name string, code *int) sdui.Node {
	text := name + " exited"
	if code != nil && *code != 0 {
		text = fmt.Sprintf("%s exited (code %d)", name, *code)
	}
	return processView(text, "Restart")
}

func FailedView(name string, err error) sdui.Node {
	return processView(name+" failed to start: "+err.Error(), "Restart")
}

func Relative(file string, folders []string) string {
	best := ""
	for _, folder := range folders {
		if strings.HasPrefix(file, folder+string(filepath.Separator)) && len(folder) > len(best) {
			best = folder
		}
	}
	if best == "" {
		return file
	}
	return file[len(best)+1:]
}

func RelativeNames(names, folders []string) []string {
	shown := make([]string, 0, len(names))
	for _, n := range names {
		if n == "" {
			n = noName
		}
		shown = append(shown, Relative(n, folders))
	}
	return shown
}
