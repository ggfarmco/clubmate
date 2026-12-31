package main

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	pluginsDir = "plugins"
	clientDir  = "client"
	ownDir     = "tools/archlint"
	internal   = "internal"
	pkgDir     = "pkg"
	cmdDir     = "cmd"
	modulePath = "clubmate/"
	mainName   = "main"
)

var skippedDirs = []string{"testdata", "dist", "node_modules", "build"}

// codeDirs hold the Go code whose functions are scored.
var codeDirs = []string{pluginsDir, pkgDir, internal, cmdDir}

type files map[string][]byte

type repository struct {
	root string
	dir  string
}

type source struct {
	path    string
	pkg     string
	test    bool
	ast     *ast.File
	imports map[string]string
}

type sources struct {
	fset  *token.FileSet
	files []*source
}

func topDirs(all bool) []string {
	dirs := append(slices.Clone(codeDirs), ownDir)
	if all {
		return append(dirs, clientDir)
	}
	return dirs
}

func wanted(all bool) func(string) bool {
	return func(name string) bool {
		for dir := range strings.SplitSeq(path.Dir(name), "/") {
			if strings.HasPrefix(dir, ".") || slices.Contains(skippedDirs, dir) {
				return false
			}
		}
		if strings.HasPrefix(name, ownDir+"/") {
			return name == allowPath || name == ceilingPath || name == complexityPath
		}
		switch path.Ext(name) {
		case ".go":
			return !strings.HasSuffix(name, "_test.go") || all && strings.HasPrefix(name, pluginsDir+"/")
		case ".md":
			return path.Base(name) == mapName
		case ".json", ".swift":
			return all && (path.Base(name) == manifestName || strings.HasSuffix(name, ".swift"))
		}
		return false
	}
}

func readFolder(root string, all bool) (files, error) {
	out, want := files{}, wanted(all)
	for _, top := range topDirs(all) {
		err := filepath.WalkDir(filepath.Join(root, top), func(at string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() {
				if strings.HasPrefix(e.Name(), ".") || slices.Contains(skippedDirs, e.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			name, err := filepath.Rel(root, at)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			if !e.Type().IsRegular() || !want(name) {
				return nil
			}
			out[name], err = os.ReadFile(at)
			return err
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return out, nil
}

func (g repository) command(ctx context.Context, args ...string) *exec.Cmd {
	if g.dir != "" {
		args = append([]string{"--git-dir", g.dir}, args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = g.root
	return cmd
}

func (g repository) output(ctx context.Context, args ...string) ([]byte, error) {
	cmd := g.command(ctx, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func (g repository) mergeBase(ctx context.Context, rev string) (string, error) {
	out, err := g.output(ctx, "merge-base", "origin/main", rev)
	if err != nil {
		return "", fmt.Errorf("%w; name the base with -base", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (g repository) read(ctx context.Context, rev string, all bool) (files, error) {
	there, err := g.output(ctx, append([]string{"ls-tree", "--name-only", rev}, topDirs(all)...)...)
	if err != nil {
		return nil, err
	}
	out, want := files{}, wanted(all)
	tops := strings.Fields(string(there))
	if len(tops) == 0 {
		return out, nil
	}
	archive, err := g.output(ctx, append([]string{"archive", "--format=tar", rev, "--"}, tops...)...)
	if err != nil {
		return nil, err
	}
	for r := tar.NewReader(bytes.NewReader(archive)); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg || !want(h.Name) {
			continue
		}
		if out[h.Name], err = io.ReadAll(r); err != nil {
			return nil, err
		}
	}
}

func (f files) under(dir string) []string {
	var out []string
	for name := range f {
		if strings.HasPrefix(name, dir+"/") {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (f files) plugins() []string {
	found := map[string]bool{}
	for _, name := range f.under(pluginsDir) {
		if parts := strings.SplitN(name, "/", 4); len(parts) == 3 && parts[2] == "main.go" {
			found[path.Dir(name)] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}

func parse(f files, dir string) (sources, error) {
	out := sources{fset: token.NewFileSet()}
	for _, name := range f.under(dir) {
		if path.Ext(name) != ".go" {
			continue
		}
		tree, err := parser.ParseFile(out.fset, name, f[name], parser.SkipObjectResolution)
		if err != nil {
			return out, err
		}
		s := &source{path: name, pkg: tree.Name.Name, test: strings.HasSuffix(name, "_test.go"), ast: tree, imports: map[string]string{}}
		for _, i := range tree.Imports {
			at, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				return out, err
			}
			called := path.Base(at)
			if i.Name != nil {
				called = i.Name.Name
			}
			s.imports[called] = at
		}
		out.files = append(out.files, s)
	}
	return out, nil
}

func (s sources) line(pos token.Pos) int {
	return s.fset.Position(pos).Line
}
