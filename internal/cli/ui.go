package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type uiActOptions struct {
	workspaceID string
	params      []string
	node        string
	value       string
	requestID   string
}

func (a *app) uiCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "ui", Short: "Inspect and drive plugin UI"}
	cmd.AddCommand(a.uiSectionsCmd(), a.uiScreensCmd(), a.uiOpenCmd(), a.uiActCmd(), a.uiDumpCmd(), a.uiSnapshotCmd(), a.uiPresentCmd(), a.uiKeyCmd(), a.uiLatencyCmd(), a.uiPointerCmd("click"), a.uiPointerCmd("hover"), a.uiPointerCmd("drag"), a.uiPointerCmd("menu"), a.uiPointerCmd("scroll"), a.uiPointerCmd("drop"))
	return cmd
}

func (a *app) uiSectionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sections",
		Short: "List UI sections contributed by plugins",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var list []internalsdui.Section
			if err := a.call(cmd.Context(), "ui.sections", struct{}{}, &list); err != nil {
				return err
			}
			return a.render(list, func(w io.Writer) {
				table(w, func(tw *tabwriter.Writer) {
					fmt.Fprintln(tw, "ID\tTITLE\tICON\tORDER\tPLUGIN")
					for _, s := range list {
						fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", s.ID, s.Title, s.Icon, s.Order, s.Plugin)
					}
				})
			})
		},
	}
}

func (a *app) uiDumpCmd() *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "dump",
		Short: "Print the UI trees of a workspace: its slots and the live screens that apps show",
		Long:  "Print the UI trees of a workspace: each live screen that an app shows, by route and params.\nA live screen is drawn for a desktop with a pointer and without the state of the client (folds, typed text, selection).",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			views, err := a.liveViews(cmd.Context(), workspaceID, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			trees := make([]outlineNode, len(views))
			for i, v := range views {
				if err := json.Unmarshal(v.Tree, &trees[i]); err != nil {
					return fmt.Errorf("decode %s tree: %w", v.Slot, err)
				}
			}
			return a.render(views, func(w io.Writer) {
				for i, v := range views {
					fmt.Fprintf(w, "%s rev=%d\n", v.Slot, v.Rev)
					writeOutline(w, trees[i], 1)
				}
			})
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "workspace id")
	_ = cmd.MarkFlagRequired("workspace")
	return cmd
}

func (a *app) uiActCmd() *cobra.Command {
	var opts uiActOptions
	cmd := &cobra.Command{
		Use:   "act <route> <action>",
		Short: "Send an action of an SDUI v2 screen to the plugin owning its route",
		Long: "Send an action of an SDUI v2 screen to the plugin owning its route (ui.act) and print {result?, revs?, nav?}.\n" +
			"In an agent session the session is the caller: an action with a confirm is refused, and so is every action on a screen that nobody has open.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.uiAct(cmd.Context(), args[0], args[1], opts)
		},
	}
	cmd.Flags().StringVar(&opts.workspaceID, "workspace", "", "workspace id (default $"+contract.WorkspaceEnv+"; empty for an app-scope screen)")
	cmd.Flags().StringArrayVar(&opts.params, "param", nil, "screen param as name=value (repeatable)")
	cmd.Flags().StringVar(&opts.node, "node", "", "node id")
	cmd.Flags().StringVar(&opts.value, "value", "", "event value as JSON")
	cmd.Flags().StringVar(&opts.requestID, "request-id", "", "request id passed on to the plugin")
	return cmd
}

func (a *app) uiAct(ctx context.Context, route, action string, opts uiActOptions) error {
	params, err := screenParams(opts.params)
	if err != nil {
		return err
	}
	req := withCaller(map[string]any{"route": route, "params": params, "action": action})
	if opts.node != "" {
		req["nodeId"] = opts.node
	}
	if opts.requestID != "" {
		req["requestId"] = opts.requestID
	}
	if err := setJSONParam(req, "value", opts.value); err != nil {
		return err
	}
	c, err := a.dial(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if req["workspaceId"], err = screenWorkspace(ctx, c, route, opts.workspaceID); err != nil {
		return err
	}
	var res json.RawMessage
	if err := c.Call(ctx, "ui.act", req, &res); err != nil {
		return err
	}
	return a.render(res, func(w io.Writer) { fmt.Fprintln(w, string(res)) })
}

func (a *app) callAndPrint(ctx context.Context, method string, params any) error {
	var res json.RawMessage
	if err := a.call(ctx, method, params, &res); err != nil {
		return err
	}
	return a.render(res, func(w io.Writer) { fmt.Fprintln(w, string(res)) })
}

func setJSONParam(params map[string]any, key, value string) error {
	if value == "" {
		return nil
	}
	if !json.Valid([]byte(value)) {
		return fmt.Errorf("invalid %s JSON: %s", key, value)
	}
	params[key] = json.RawMessage(value)
	return nil
}

// liveViews opens each live screen that an app shows, one by one: a screen that went away does not hide the others.
type dumpView struct {
	WorkspaceID string          `json:"workspaceId"`
	Slot        string          `json:"route"`
	Rev         int64           `json:"rev"`
	Tree        json.RawMessage `json:"tree"`
}

func (a *app) liveViews(ctx context.Context, workspaceID string, warn io.Writer) ([]dumpView, error) {
	c, err := a.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	var shown []contract.ClientScreen
	if err := c.Call(ctx, contract.MethodWhere, contract.WhereParams{}, &shown); err != nil {
		return nil, err
	}
	var views []dumpView
	read := map[string]bool{}
	for _, at := range shown {
		slot := at.Route
		if key := sdui.ParamsKey(at.Params); key != "" {
			slot += "?" + key
		}
		if at.Workspace != workspaceID && at.Workspace != "" || read[slot] {
			continue
		}
		read[slot] = true
		ask := contract.ScreenOpen{Workspace: at.Workspace, Route: at.Route, Params: at.Params, Env: sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}}
		var got contract.ScreenOpened
		if err := c.Call(ctx, "ui.open", ask, &got); err != nil {
			fmt.Fprintf(warn, "%s: %v\n", slot, err)
			continue
		}
		if err := c.Call(ctx, "ui.close", contract.Subscription{Subscription: got.Sub}, nil); err != nil {
			return nil, err
		}
		var screen struct {
			Tree json.RawMessage `json:"tree"`
		}
		if err := json.Unmarshal(got.Reset, &screen); err != nil {
			return nil, fmt.Errorf("decode %s: %w", slot, err)
		}
		views = append(views, dumpView{WorkspaceID: at.Workspace, Slot: slot, Rev: got.Rev, Tree: screen.Tree})
	}
	return views, nil
}

// outlineNode is what the outline shows of a node, of a slot and of a live screen.
type outlineNode struct {
	Type     string         `json:"type"`
	ID       string         `json:"id"`
	Props    map[string]any `json:"props"`
	Children []outlineNode  `json:"children"`
}

func writeOutline(w io.Writer, n outlineNode, depth int) {
	fmt.Fprintln(w, strings.Repeat("  ", depth)+nodeLine(n))
	for _, child := range n.Children {
		writeOutline(w, child, depth+1)
	}
}

func nodeLine(n outlineNode) string {
	var b strings.Builder
	b.WriteString(n.Type)
	if n.ID != "" {
		b.WriteString("#" + n.ID)
	}
	for _, key := range slices.Sorted(maps.Keys(n.Props)) {
		fmt.Fprintf(&b, " %s=%s", key, propValue(n.Props[key]))
	}
	return b.String()
}

func propValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}

type snapshotResult struct {
	Windows []struct {
		ID        int    `json:"id"`
		Kind      string `json:"kind"`
		Title     string `json:"title"`
		PNG       string `json:"png,omitempty"`
		Layout    string `json:"layout"`
		Key       bool   `json:"key,omitempty"`
		Focus     string `json:"focus,omitempty"`
		Responder string `json:"responder,omitempty"`
	} `json:"windows"`
	Summary string `json:"summary"`
}

func (a *app) uiSnapshotCmd() *cobra.Command {
	var (
		workspaceID string
		out         string
		noPNG       bool
		size        string
	)
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Draw a test-mode app's windows to png plus a flagged layout dump",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := filepath.Abs(out)
			if err != nil {
				return err
			}
			params := map[string]any{"out": dir, "png": !noPNG}
			if workspaceID != "" {
				params["workspaceId"] = workspaceID
			}
			if size != "" {
				w, h, err := parseSize(size)
				if err != nil {
					return err
				}
				params["width"], params["height"] = w, h
			}
			var res snapshotResult
			if err := a.call(cmd.Context(), "ui.snapshot", params, &res); err != nil {
				return err
			}
			return a.render(res, func(w io.Writer) {
				for _, win := range res.Windows {
					fmt.Fprintf(w, "%s %q\n", win.Kind, win.Title)
					if win.Key {
						fmt.Fprintf(w, "  key    focus %s (%s)\n", cmp.Or(win.Focus, "-"), cmp.Or(win.Responder, "none"))
					}
					if win.PNG != "" {
						fmt.Fprintf(w, "  png    %s\n", win.PNG)
					}
					fmt.Fprintf(w, "  layout %s\n", win.Layout)
				}
				fmt.Fprintln(w, res.Summary)
			})
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "directory for the png and layout files")
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "workspace id")
	cmd.Flags().BoolVar(&noPNG, "no-png", false, "write only the layout dump")
	cmd.Flags().StringVar(&size, "size", "", "resize the main window first, e.g. 640x800")
	_ = cmd.MarkFlagRequired("out")
	return cmd
}

func (a *app) uiPresentCmd() *cobra.Command {
	var (
		workspaceID string
		hide        bool
	)
	cmd := &cobra.Command{
		Use:   "present <target>",
		Short: "Open or close a popover or sheet in a test-mode app",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			params := map[string]any{"target": args[0], "shown": !hide}
			if workspaceID != "" {
				params["workspaceId"] = workspaceID
			}
			return a.callAndPrint(cmd.Context(), "ui.present", params)
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "workspace id")
	cmd.Flags().BoolVar(&hide, "hide", false, "close it instead")
	return cmd
}

func (a *app) uiKeyCmd() *cobra.Command {
	var workspaceID, focus string
	var post bool
	cmd := &cobra.Command{
		Use:   "key [combo]...",
		Short: "Send key combos such as opt+return or cmd+n, or hold:cmd+opt and release, to a test-mode app",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && focus == "" {
				return errors.New("give at least one combo or --focus")
			}
			params := withCaller(map[string]any{"keys": args})
			if focus != "" {
				params["focus"] = focus
			}
			if post {
				params["post"] = true
			}
			if workspaceID != "" {
				params["workspaceId"] = workspaceID
			}
			return a.callAndPrint(cmd.Context(), "ui.key", params)
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "workspace id")
	cmd.Flags().StringVar(&focus, "focus", "", "focus this node (an id from the snapshot layout) first")
	cmd.Flags().BoolVar(&post, "post", false, "post the keys as real events into the app's event queue")
	return cmd
}

func (a *app) uiLatencyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "latency",
		Short: "Print and clear a test-mode app's input latency samples",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.callAndPrint(cmd.Context(), "ui.latency", map[string]any{})
		},
	}
}

var pointerUsage = map[string][2]string{
	"click":  {"click <node>", "Click a node in a test-mode app (--at x,y from its top left, --count 2 for a double click)"},
	"hover":  {"hover <node>", "Move the pointer over a node in a test-mode app"},
	"drag":   {"drag <from node> <to node>", "Press on one node, move to another and release, in one window of a test-mode app"},
	"menu":   {"menu <node> [item]", "Open the menu a click (or --context: a right click) on a node shows and pick an item (path a > b); without item list it"},
	"scroll": {"scroll <node>", "Turn the scroll wheel over a node in a test-mode app (--dy lines, negative scrolls up; --keys cmd for ⌘+wheel)"},
	"drop":   {"drop <node> <file>", "Drop a file on a node in a test-mode app as if dragged from Finder"},
}

func (a *app) uiPointerCmd(action string) *cobra.Command {
	var (
		workspaceID, at, keys string
		count                 int
		dy                    float64
		context               bool
	)
	args := map[string]cobra.PositionalArgs{"drag": cobra.ExactArgs(2), "menu": cobra.RangeArgs(1, 2), "drop": cobra.ExactArgs(2)}[action]
	if args == nil {
		args = cobra.ExactArgs(1)
	}
	cmd := &cobra.Command{
		Use:   pointerUsage[action][0],
		Short: pointerUsage[action][1],
		Args:  args,
		RunE: func(cmd *cobra.Command, args []string) error {
			params := withCaller(map[string]any{"action": action, "node": args[0]})
			switch {
			case action == "drag":
				params["to"] = args[1]
			case action == "menu" && len(args) == 2:
				params["item"] = args[1]
			case action == "drop":
				file, err := filepath.Abs(args[1])
				if err != nil {
					return err
				}
				params["file"] = file
			}
			if at != "" {
				x, y, ok := strings.Cut(at, ",")
				px, errX := strconv.ParseFloat(x, 64)
				py, errY := strconv.ParseFloat(y, 64)
				if !ok || errX != nil || errY != nil {
					return fmt.Errorf("invalid --at %q, want x,y like 12,4", at)
				}
				params["at"] = []float64{px, py}
			}
			if count > 1 {
				params["count"] = count
			}
			if dy != 0 {
				params["dy"] = dy
			}
			if keys != "" {
				params["keys"] = keys
			}
			if context {
				params["context"] = true
			}
			if workspaceID != "" {
				params["workspaceId"] = workspaceID
			}
			return a.callAndPrint(cmd.Context(), "ui.pointer", params)
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "workspace id")
	cmd.Flags().StringVar(&at, "at", "", "point in the node, x,y in points from its top left (default: its centre)")
	cmd.Flags().StringVar(&keys, "keys", "", "modifiers held down, e.g. cmd or shift+opt")
	switch action {
	case "click":
		cmd.Flags().IntVar(&count, "count", 1, "clicks, 2 for a double click")
	case "menu":
		cmd.Flags().BoolVar(&context, "context", false, "open the node's context menu (right click)")
	case "scroll":
		cmd.Flags().Float64Var(&dy, "dy", 0, "wheel lines, positive scrolls down, negative up")
	}
	return cmd
}

func parseSize(s string) (float64, float64, error) {
	w, h, ok := strings.Cut(s, "x")
	width, errW := strconv.ParseFloat(w, 64)
	height, errH := strconv.ParseFloat(h, 64)
	if !ok || errW != nil || errH != nil || width <= 0 || height <= 0 {
		return 0, 0, fmt.Errorf("invalid size %q, want WxH like 640x800", s)
	}
	return width, height, nil
}
