package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const exportName = "memory-export.md"

type exportArgs struct {
	Scope string `json:"scope"`
}

type exportOut struct {
	Path string `json:"path"`
	Note string `json:"note,omitempty"`
}

func (a *app) exportCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var args exportArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	c, err := a.callerOf(ctx, cmd)
	if err != nil {
		return nil, err
	}
	scope := ""
	if args.Scope != "" {
		if scope, err = c.resolveScope(args.Scope); err != nil {
			return nil, err
		}
		if !c.mayRead(scope) || strings.HasPrefix(scope, agentPrefix) {
			return nil, errReadScope
		}
	}
	repo, err := a.exportRepo(ctx, c, cmd.WorkspaceID, scope)
	if err != nil {
		return nil, err
	}
	_, common, err := gitrepo.Dirs(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("find the git dir of %s: %w", repo, err)
	}
	reader := Caller{Repo: repo}
	scopes := readScopes(reader)
	if scope != "" {
		scopes = []string{scope}
	}
	facts, err := a.store.List(ctx, scopes)
	if err != nil {
		return nil, err
	}
	facts = slices.DeleteFunc(facts, func(f Fact) bool { return !c.mayRead(f.Scope) || !reader.mayRead(f.Scope) })
	dir := filepath.Join(common, "clubmate")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, exportName)
	if err := writeAtomic(path, []byte(renderExport(facts))); err != nil {
		return nil, err
	}
	out := exportOut{Path: path}
	open := map[string]string{"path": path}
	if c.Session != "" {
		open["session"] = c.Session
	}
	if err := a.h.RunCommand(ctx, cmdid.DocsOpen, cmd.WorkspaceID, open, nil); err != nil {
		out.Note = "docs_open failed: " + err.Error()
	}
	return out, nil
}

func (a *app) exportRepo(ctx context.Context, c Caller, workspaceID, scope string) (string, error) {
	if repo, ok := strings.CutPrefix(scope, repoPrefix); ok {
		return repo, nil
	}
	if repo, _, ok := pathScopeParts(scope); ok {
		return repo, nil
	}
	if c.Repo != "" {
		return c.Repo, nil
	}
	ws, err := a.workspace(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	for _, f := range ws.Folders {
		if repo, err := a.repoOf(ctx, f.Path); err == nil && repo != "" {
			return repo, nil
		}
	}
	return "", errors.New("no git repo in this workspace to write the export in")
}

func (a *app) workspace(ctx context.Context, id string) (pluginsdk.Workspace, error) {
	list, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return pluginsdk.Workspace{}, err
	}
	for _, ws := range list {
		if ws.ID == id {
			return ws, nil
		}
	}
	return pluginsdk.Workspace{}, fmt.Errorf("workspace %q not found", id)
}

func renderExport(facts []Fact) string {
	byScope := map[string][]Fact{}
	for _, f := range facts {
		byScope[f.Scope] = append(byScope[f.Scope], f)
	}
	scopes := make([]string, 0, len(byScope))
	for s := range byScope {
		scopes = append(scopes, s)
	}
	slices.Sort(scopes)
	var b strings.Builder
	b.WriteString("# Memory\n")
	if len(scopes) == 0 {
		b.WriteString("\nNo facts.\n")
	}
	for _, s := range scopes {
		fmt.Fprintf(&b, "\n## %s\n", s)
		for _, f := range byScope[s] {
			fmt.Fprintf(&b, "\n### %s\n\n`%s` · %s · %s · updated %s\n\n%s\n", f.Title, f.Key, f.Type, f.Author, f.Updated.Format("2006-01-02 15:04"), f.Description)
			if body := strings.TrimSpace(f.Body); body != "" {
				fmt.Fprintf(&b, "\n%s\n", body)
			}
		}
	}
	return b.String()
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
