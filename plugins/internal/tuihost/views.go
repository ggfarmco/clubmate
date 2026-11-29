package tuihost

import (
	"fmt"
	"path/filepath"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	RestartAction = "restart"
	noName        = "[No Name]"
)

func StartingView(name string) sdui.Node {
	return sdui.Empty("Starting " + name + "…")
}

func MissingView(err error) sdui.Node {
	return sdui.Empty(err.Error())
}

func RunningView(sessionID string) sdui.Node {
	return sdui.Surface(sessionID)
}

func ExitedView(name string, code *int) sdui.Node {
	text := name + " exited"
	if code != nil {
		text = fmt.Sprintf("%s exited (code %d)", name, *code)
	}
	return sdui.VStack(sdui.Text(text), sdui.Button(RestartAction, "Restart", "arrow.clockwise"))
}

func FailedView(name string, err error) sdui.Node {
	return sdui.VStack(sdui.Text(name+" failed to start: "+err.Error()), sdui.Button(RestartAction, "Restart", "arrow.clockwise"))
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
