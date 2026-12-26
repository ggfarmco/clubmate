package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

var sectionSlots = []string{"sidebar", "main", "status", "chat"}

type uiOpenOptions struct {
	workspaceID string
	params      []string
	width       string
	source      bool
}

type screenFrameNote struct {
	Sub          string          `json:"sub"`
	Subscription string          `json:"subscription"`
	Frame        json.RawMessage `json:"frame"`
}

func (a *app) uiScreensCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "screens",
		Short: "List SDUI v2 screen routes contributed by plugins",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := a.screenRoutes(cmd.Context())
			if err != nil {
				return err
			}
			return a.render(list, func(w io.Writer) {
				table(w, func(tw *tabwriter.Writer) {
					fmt.Fprintln(tw, "ROUTE\tPARAMS\tPRESENTATION\tPARENT\tSCOPE\tPLUGIN")
					for _, r := range list {
						fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, strings.Join(r.Params, ","), r.Presentation, r.Parent, r.Scope, r.Plugin)
					}
				})
			})
		},
	}
}

func (a *app) uiOpenCmd() *cobra.Command {
	var opts uiOpenOptions
	cmd := &cobra.Command{
		Use:   "open <route>",
		Short: "Open an SDUI v2 screen and print its frames as JSON lines until interrupted",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.uiOpen(cmd.Context(), args[0], opts)
		},
	}
	cmd.Flags().StringVar(&opts.workspaceID, "workspace", "", "workspace id (default $"+contract.WorkspaceEnv+"; empty for an app-scope screen)")
	cmd.Flags().StringArrayVar(&opts.params, "param", nil, "screen param as name=value (repeatable)")
	cmd.Flags().StringVar(&opts.width, "width", "regular", "width class: compact or regular")
	cmd.Flags().BoolVar(&opts.source, "source", false, "print the source of each expression next to its AST")
	return cmd
}

func (a *app) screenRoutes(ctx context.Context) ([]internalsdui.ScreenRoute, error) {
	var list []internalsdui.ScreenRoute
	err := a.call(ctx, "ui.screens", struct{}{}, &list)
	return list, err
}

func (a *app) uiOpen(ctx context.Context, route string, opts uiOpenOptions) error {
	params, err := screenParams(opts.params)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	c, err := a.dial(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	workspaceID, err := screenWorkspace(ctx, c, route, opts.workspaceID)
	if err != nil {
		return err
	}
	open := map[string]any{
		"workspace":   workspaceID,
		"workspaceId": workspaceID,
		"route":       route,
		"params":      params,
		"env":         sdui.Env{Idiom: "desktop", Width: opts.width, Input: "pointer"},
		"presence":    false,
	}
	var opened json.RawMessage
	if err := c.Call(ctx, "ui.open", open, &opened); err != nil {
		return err
	}
	var at screenFrameNote
	if err := json.Unmarshal(opened, &at); err != nil {
		return fmt.Errorf("decode ui.open: %w", err)
	}
	if at.Sub != "" {
		if _, err := a.printScreen(opened, opts.source); err != nil {
			return err
		}
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-c.Done():
			return errCoreDisconnected
		case n := <-c.Notifications():
			if n.Method != "ui.frame" {
				continue
			}
			gone, err := a.printFrame(ctx, c, at, n.Params, opts.source)
			if err != nil || gone {
				return err
			}
		}
	}
}

func (a *app) printFrame(ctx context.Context, c *rpc.Client, at screenFrameNote, raw json.RawMessage, source bool) (bool, error) {
	var note screenFrameNote
	if err := json.Unmarshal(raw, &note); err != nil {
		return false, fmt.Errorf("decode ui.frame: %w", err)
	}
	if note.Sub != at.Sub || note.Subscription != at.Subscription {
		return false, nil
	}
	if at.Sub != "" {
		_, err := a.printScreen(raw, source)
		return false, err
	}
	frame, err := a.printScreen(note.Frame, source)
	if err != nil || frame["gone"] == true {
		return true, err
	}
	rev, _ := frame["rev"].(float64)
	return false, c.Call(ctx, "ui.frame.ack", map[string]any{"subscription": at.Subscription, "rev": int64(rev)}, nil)
}

func (a *app) printScreen(line json.RawMessage, source bool) (map[string]any, error) {
	var frame map[string]any
	if err := json.Unmarshal(line, &frame); err != nil {
		return nil, fmt.Errorf("decode frame: %w", err)
	}
	if source {
		withSource(frame)
		out, err := json.Marshal(frame)
		if err != nil {
			return nil, fmt.Errorf("encode frame: %w", err)
		}
		line = out
	}
	_, err := fmt.Fprintln(a.out, string(line))
	return frame, err
}

func screenWorkspace(ctx context.Context, c *rpc.Client, route, workspaceID string) (string, error) {
	var list []internalsdui.ScreenRoute
	if err := c.Call(ctx, "ui.screens", struct{}{}, &list); err != nil {
		return "", err
	}
	for _, r := range list {
		if r.ID != route {
			continue
		}
		if r.Scope == internalsdui.ScopeApp {
			return workspaceID, nil
		}
		return cmp.Or(workspaceID, contract.WorkspaceFromEnv()), nil
	}
	return slotWorkspace(ctx, c, route, workspaceID)
}

func slotWorkspace(ctx context.Context, c *rpc.Client, slot, workspaceID string) (string, error) {
	var sections []internalsdui.Section
	if err := c.Call(ctx, "ui.sections", struct{}{}, &sections); err != nil {
		return "", err
	}
	for _, s := range sections {
		name, ok := strings.CutPrefix(slot, s.ID+".")
		if !ok || (!slices.Contains(sectionSlots, name) && !slices.Contains(s.Slots, name)) {
			continue
		}
		if s.Scope == internalsdui.ScopeApp {
			return workspaceID, nil
		}
		return cmp.Or(workspaceID, contract.WorkspaceFromEnv()), nil
	}
	return "", fmt.Errorf("unknown screen %q (see cm ui screens)", slot)
}

func screenParams(pairs []string) (sdui.Params, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	params := make(sdui.Params, len(pairs))
	for _, pair := range pairs {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("--param %q is not name=value", pair)
		}
		params[name] = value
	}
	return params, nil
}

func withSource(v any) {
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			withSource(item)
		}
	case map[string]any:
		for key, value := range x {
			switch key {
			case "showIf":
				x["showIfSrc"] = exprSource(value)
			case "bind":
				if binds, ok := value.(map[string]any); ok {
					srcs := make(map[string]any, len(binds))
					for prop, ast := range binds {
						srcs[prop] = exprSource(ast)
					}
					x["bindSrc"] = srcs
				}
			case "$x":
				x["$src"] = exprSource(value)
			}
			withSource(value)
		}
	}
}

func exprSource(ast any) string {
	raw, err := json.Marshal(ast)
	if err != nil {
		return ""
	}
	c, err := sdui.DecodeExpr(raw)
	if err != nil {
		return ""
	}
	return c.Source()
}
