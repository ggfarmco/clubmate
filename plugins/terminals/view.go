package main

import (
	"fmt"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const (
	idleAfter   = time.Minute
	waitingDot  = "warning"
	waitingHelp = "A session in this worktree needs you"
)

type terminal struct {
	ID       string
	Session  string
	Activity string
	Title    string
	State    contract.SessionState
	ExitCode *int
	OutputAt *time.Time
	BellAt   int64
	Bell     bool
	Editor   bool
	Dot      bool
	Root     string
}

func newButton() sdui.Node {
	b := sdui.WithIconOnly(sdui.WithVariant(sdui.Button("new-terminal", "New terminal", "plus"), sdui.VariantGhost))
	b.On = map[string]sdui.Action{sdui.OnTap: sdui.Event(actionNew)}
	return b
}

func listView(terminals []terminal, now time.Time) sdui.Node {
	head := sdui.HStack(sdui.Spacer(), newButton())
	head.When = &sdui.When{Input: "touch"}
	if len(terminals) == 0 {
		return sdui.VStack(head, sdui.Empty("No terminals"))
	}
	items := make([]sdui.Item, 0, len(terminals))
	for _, t := range terminals {
		item := sdui.Item{ID: t.ID, Label: t.Title, Detail: detail(t, now), Badge: badge(t), Activity: t.Activity}
		if t.Editor {
			item.Truncate = sdui.TruncateMiddle
		}
		if t.Dot {
			item.Dot, item.DotHelp = waitingDot, waitingHelp
		}
		if t.Root != "" {
			item.Help = t.Title + "\n" + t.Root
		}
		items = append(items, item)
	}
	list := sdui.List("terminals", items, "")
	list.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(routeTerminal, map[string]any{paramID: sdui.X("item.id")}, sdui.X("item.label"))}
	return sdui.VStack(head, list)
}

func terminalView(t terminal) sdui.Node {
	page := sdui.VStack(sdui.Surface(t.Session))
	if t.State != contract.SessionStateRunning {
		page = sdui.VStack(
			sdui.MutedText(exitedText(t)),
			sdui.HStack(
				t.button("restart-terminal", "Restart", "arrow.clockwise", actionRestart),
				t.button("close-terminal", "Close", "xmark", actionClose),
			),
		)
	}
	page.ID = "opened"
	page.On = map[string]sdui.Action{sdui.OnAppear: {Do: sdui.DoEvent, Action: actionOpened, Value: map[string]any{"id": t.ID, "session": t.Session, "bell": t.BellAt}}}
	return page
}

func (t terminal) button(id, label, icon, action string) sdui.Node {
	b := sdui.Button(id, label, icon)
	b.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoEvent, Action: action, Value: map[string]any{"id": t.ID}}}
	return b
}

func detail(t terminal, now time.Time) string {
	switch t.State {
	case contract.SessionStateRunning:
		if t.OutputAt == nil || now.Sub(*t.OutputAt) < idleAfter {
			return ""
		}
		return "idle " + elapsed(now.Sub(*t.OutputAt))
	case contract.SessionStateExited:
		if failed(t) {
			return ""
		}
		return "exited"
	}
	return ""
}

func badge(t terminal) string {
	switch {
	case t.State == contract.SessionStateLost:
		return "lost"
	case failed(t):
		return fmt.Sprintf("exit %d", *t.ExitCode)
	case t.State == contract.SessionStateRunning && t.Bell:
		return "bell"
	}
	return ""
}

func failed(t terminal) bool {
	return t.State == contract.SessionStateExited && t.ExitCode != nil && *t.ExitCode != 0
}

func elapsed(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d d", int(d/(24*time.Hour)))
}

func exitedText(t terminal) string {
	if t.ExitCode == nil {
		return "Terminal exited"
	}
	return fmt.Sprintf("Terminal exited (code %d)", *t.ExitCode)
}
