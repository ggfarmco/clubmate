package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"clubmate/internal/buildinfo"
	"clubmate/internal/diagnostics"
	"clubmate/internal/sdui"
	"clubmate/internal/session"
	"clubmate/internal/workspace"
	sdk "clubmate/pkg/sdui"
)

const (
	diagnosticsExtraMax    = 10 << 20
	diagnosticsPluginsName = "plugins.json"
	secretsPlugin          = "secrets"
)

var (
	errNoDiagnostics  = errors.New("diagnostics not configured")
	diagnosticsExtras = []string{diagnostics.SettingsName, diagnostics.WindowName, diagnostics.AppLogName}
)

type diagnosticsParams struct {
	WorkspaceID string            `json:"workspaceId"`
	AppVersion  string            `json:"appVersion"`
	Extra       map[string][]byte `json:"extra"`
}

type diagnosticsWorkspace struct {
	ID      string             `json:"id"`
	Name    string             `json:"name"`
	Folders []workspace.Folder `json:"folders"`
}

type diagnosticsSession struct {
	ID        string        `json:"id"`
	Workspace string        `json:"workspace"`
	Title     string        `json:"title"`
	Owner     string        `json:"owner"`
	Cwd       string        `json:"cwd"`
	State     session.State `json:"state"`
	ExitCode  *int          `json:"exitCode"`
	Created   time.Time     `json:"created"`
}

func (s *Server) diagnosticsMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"diagnostics.collect": method(s.collectDiagnostics),
	}
}

func (s *Server) collectDiagnostics(ctx context.Context, p diagnosticsParams) (diagnostics.Result, error) {
	if CallerFrom(ctx).IsPlugin() {
		return diagnostics.Result{}, invalidParams("diagnostics.collect is not available to plugins")
	}
	for name, data := range p.Extra {
		if !slices.Contains(diagnosticsExtras, name) {
			return diagnostics.Result{}, invalidParams(fmt.Sprintf("extra: unknown file %q", name))
		}
		if len(data) > diagnosticsExtraMax {
			return diagnostics.Result{}, invalidParams(fmt.Sprintf("extra: %s is over %d bytes", name, diagnosticsExtraMax))
		}
	}
	if err := optionalID(workspacePrefix, p.WorkspaceID); err != nil {
		return diagnostics.Result{}, err
	}
	if s.dirs == nil {
		return diagnostics.Result{}, errNoDiagnostics
	}
	now := time.Now()
	entries, err := s.diagnosticsEntries(ctx, p, now)
	if err != nil {
		return diagnostics.Result{}, err
	}
	if _, ok := p.Extra[diagnostics.AppLogName]; !ok {
		current, err := diagnostics.AppLogs(*s.dirs, true)
		if err != nil {
			return diagnostics.Result{}, err
		}
		entries = append(entries, slices.DeleteFunc(current, func(e diagnostics.Entry) bool { return e.Name != diagnostics.AppLogName })...)
	}
	for _, name := range diagnosticsExtras {
		if data, ok := p.Extra[name]; ok {
			entries = append(entries, diagnostics.Entry{Name: name, Data: data})
		}
	}
	return diagnostics.Write(s.dirs.DiagnosticsDir(), now, entries)
}

func (s *Server) diagnosticsEntries(ctx context.Context, p diagnosticsParams, now time.Time) ([]diagnostics.Entry, error) {
	entries, err := s.macLogEntries(p.AppVersion, now)
	if err != nil {
		return nil, err
	}
	entries = append(entries, diagnostics.CrashReports(s.crashDirs, now)...)
	add := func(name string, v any) error {
		e, err := jsonEntry(name, v)
		if err != nil {
			return err
		}
		entries = append(entries, e)
		return nil
	}
	workspaces, err := s.diagnosticsWorkspaces(ctx, p.WorkspaceID)
	if err != nil {
		return nil, err
	}
	sessions, err := s.diagnosticsSessions(ctx, p.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(add("workspaces.json", workspaces), add("sessions.json", sessions)); err != nil {
		return nil, err
	}
	u, err := s.uiState()
	if err != nil {
		return entries, nil
	}
	open := s.presence.workspaces()
	if p.WorkspaceID != "" {
		open = []string{p.WorkspaceID}
	}
	for _, id := range open {
		if err := add("ui/"+id+".json", redactViews(u.store.Get(id))); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

func (s *Server) macLogEntries(appVersion string, now time.Time) ([]diagnostics.Entry, error) {
	info := diagnostics.NewInfo(now)
	info.CoreVersion = buildinfo.String()
	info.CoreUptimeSeconds = int64(now.Sub(s.started).Seconds())
	info.AppVersion = appVersion
	infoEntry, err := jsonEntry(diagnostics.InfoName, info)
	if err != nil {
		return nil, err
	}
	logs, err := diagnostics.Logs(*s.dirs)
	if err != nil {
		return nil, err
	}
	app, err := diagnostics.AppLogs(*s.dirs, false)
	if err != nil {
		return nil, err
	}
	logs = append(logs, app...)
	var plugins any = []struct{}{}
	if fn := s.pluginList.Load(); fn != nil {
		plugins = (*fn)()
	}
	pluginsEntry, err := jsonEntry(diagnosticsPluginsName, plugins)
	if err != nil {
		return nil, err
	}
	return append(append([]diagnostics.Entry{infoEntry}, logs...), pluginsEntry), nil
}

func jsonEntry(name string, v any) (diagnostics.Entry, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return diagnostics.Entry{}, fmt.Errorf("encode %s: %w", name, err)
	}
	return diagnostics.Entry{Name: name, Data: append(data, '\n')}, nil
}

func (s *Server) diagnosticsWorkspaces(ctx context.Context, only string) ([]diagnosticsWorkspace, error) {
	list, err := s.svc.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]diagnosticsWorkspace, 0, len(list))
	for _, p := range list {
		if only != "" && p.ID != only {
			continue
		}
		out = append(out, diagnosticsWorkspace{ID: p.ID, Name: p.Name, Folders: nonNil(p.Folders)})
	}
	return out, nil
}

func (s *Server) diagnosticsSessions(ctx context.Context, only string) ([]diagnosticsSession, error) {
	list, err := s.svc.ListSessions(ctx, session.ListFilter{WorkspaceID: only})
	if err != nil {
		return nil, err
	}
	out := make([]diagnosticsSession, 0, len(list))
	for _, x := range list {
		out = append(out, diagnosticsSession{ID: x.ID, Workspace: x.WorkspaceID, Title: x.Title, Owner: x.Owner, Cwd: x.Cwd, State: x.State, ExitCode: x.ExitCode, Created: x.StartedAt})
	}
	return out, nil
}

func redactViews(views []sdui.SlotView) []sdui.SlotView {
	out := make([]sdui.SlotView, 0, len(views))
	for _, v := range views {
		if v.Owner == secretsPlugin {
			v.Tree = nil
			out = append(out, v)
			continue
		}
		var n sdk.Node
		err := json.Unmarshal(v.Tree, &n)
		if err == nil {
			redactNode(&n)
			v.Tree, err = json.Marshal(n)
		}
		if err != nil {
			v.Tree = nil
		}
		out = append(out, v)
	}
	return out
}

func redactNode(n *sdk.Node) {
	if raw, ok := n.Props["url"].(string); ok && n.Type == "webview" {
		u, err := url.Parse(raw)
		if err != nil {
			delete(n.Props, "url")
		} else {
			u.RawQuery, u.Fragment, u.RawFragment = "", "", ""
			n.Props["url"] = u.String()
		}
	}
	for i := range n.Children {
		redactNode(&n.Children[i])
	}
}
