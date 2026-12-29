package tuihost

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorroot"
)

const (
	StartAction   = "start"
	RestartAction = "restart"
	ProcessNodeID = "process"
	noName        = "[No Name]"
)

func (o *Host[C, X]) paneName() string {
	return cmp.Or(o.spec.Pane, o.spec.Name)
}

func (o *Host[C, X]) View(ctx context.Context, h *pluginsdk.Host, workspaceID, root string) (sdui.Node, *Instance[C, X], error) {
	e := o.Lookup(workspaceID, root)
	if e == nil || e.info().State == "" {
		p, err := h.GetWorkspace(ctx, workspaceID)
		if err != nil {
			return sdui.Node{}, nil, err
		}
		if _, err := editorroot.Given(ctx, p, root); err != nil {
			return sdui.Node{}, nil, err
		}
		return idleView(o.paneName()), e, nil
	}
	info := e.info()
	if info.Session == "" && !files.IsDir(e.Root) {
		return sdui.Node{}, nil, editorroot.GoneError(e.Root)
	}
	code, failed := e.ended()
	return stateView(o.paneName(), info, code, failed), e, nil
}

func stateView(name string, info Info, code *int, failed error) sdui.Node {
	switch {
	case info.Session != "":
		return sdui.Surface(info.Session)
	case info.State == PhaseStarting:
		return processView("Starting "+name+"…", "", "")
	case errors.Is(failed, ErrMissing):
		return sdui.Empty(failed.Error())
	case failed != nil:
		return processView(name+" failed to start: "+failed.Error(), RestartAction, "Restart")
	case info.State != PhaseExited:
		return idleView(name)
	case code != nil && *code != 0:
		return processView(fmt.Sprintf("%s exited (code %d)", name, *code), RestartAction, "Restart")
	}
	return processView(name+" exited", RestartAction, "Restart")
}

func idleView(name string) sdui.Node {
	return processView(name+" is not running", StartAction, "Start")
}

func processView(text, action, label string) sdui.Node {
	props := sdui.EmptyProps{Center: true}
	if action != "" {
		button := sdui.WithAction(sdui.Button(action, label, ""), action)
		props.Action = &button
	}
	n := sdui.EmptyState(text, props)
	n.ID = ProcessNodeID
	return n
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
