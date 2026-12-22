package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/claudecli"
)

const (
	baselineKey     = "baseline"
	baselineDays    = 30
	baselineTimeout = 5 * time.Minute
	baselineRetry   = 24 * time.Hour
)

var bashReadRE = regexp.MustCompile(`\b(cat|sed|head|tail|less|grep|rg)\b`)

type usage struct {
	Sessions     int   `json:"sessions"`
	ReadSessions int   `json:"readSessions"`
	Reads        int   `json:"reads"`
	Writes       int   `json:"writes"`
	MemoryBytes  int64 `json:"memoryBytes"`
}

type baseline struct {
	Repos map[string]usage `json:"repos"`
}

func (b baseline) sum(repos []string) (usage, bool) {
	var total usage
	found := false
	for _, repo := range repos {
		u, ok := b.Repos[repo]
		if !ok {
			continue
		}
		found = true
		total.Sessions += u.Sessions
		total.ReadSessions += u.ReadSessions
		total.Reads += u.Reads
		total.Writes += u.Writes
		total.MemoryBytes += u.MemoryBytes
	}
	return total, found
}

type transcriptLine struct {
	Message struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type toolUse struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Input struct {
		FilePath string `json:"file_path"`
		Command  string `json:"command"`
	} `json:"input"`
}

func (a *app) startBaseline() {
	now := a.now()
	go func() {
		a.baselineMu.Lock()
		defer a.baselineMu.Unlock()
		ctx, cancel := context.WithTimeout(a.bg, baselineTimeout)
		defer cancel()
		if err := a.takeBaseline(ctx, now); a.bg.Err() == nil {
			logError("baseline", err)
		}
	}()
}

func (a *app) takeBaseline(ctx context.Context, now time.Time) error {
	states := a.engines()
	recent := func(id string) bool {
		st := states[id]
		return st.Engine == enginePlugin && now.Sub(time.Unix(st.Since, 0)) <= baselineRetry
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(states)), recent) {
		return nil
	}
	list, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	var b baseline
	if _, err := a.h.StorageGet(ctx, baselineKey, &b); err != nil {
		return err
	}
	if b.Repos == nil {
		b.Repos = map[string]usage{}
	}
	for _, ws := range list {
		if !recent(ws.ID) {
			continue
		}
		repos, err := a.reposOf(ctx, ws)
		if err != nil {
			return err
		}
		to := time.Unix(states[ws.ID].Since, 0)
		for _, repo := range repos {
			if _, ok := b.Repos[repo]; ok {
				continue
			}
			u, err := countUsage(ctx, filepath.Join(a.claudeDir, "projects", claudecli.ProjectDir(repo)), to.AddDate(0, 0, -baselineDays), to)
			if err != nil {
				return err
			}
			b.Repos[repo] = u
			if err := a.h.StorageSet(ctx, baselineKey, b); err != nil {
				return err
			}
		}
	}
	return nil
}

func countUsage(ctx context.Context, project string, from, to time.Time) (usage, error) {
	var u usage
	mem := filepath.Join(project, "memory") + "/"
	if info, err := os.Stat(filepath.Join(mem, memoryIndex)); err == nil {
		u.MemoryBytes = info.Size()
	}
	files, err := filepath.Glob(filepath.Join(project, "*.jsonl"))
	if err != nil {
		return u, err
	}
	trees, err := filepath.Glob(filepath.Join(project+"--worktrees-*", "*.jsonl"))
	if err != nil {
		return u, err
	}
	seen := map[string]bool{}
	for _, path := range append(files, trees...) {
		if err := ctx.Err(); err != nil {
			return u, err
		}
		info, err := os.Stat(path)
		if err != nil || info.ModTime().Before(from) || info.ModTime().After(to) {
			continue
		}
		reads, writes, err := countTranscript(path, mem, seen)
		if err != nil {
			return u, err
		}
		u.Sessions++
		u.Reads += reads
		u.Writes += writes
		if reads > 0 {
			u.ReadSessions++
		}
	}
	return u, nil
}

func countTranscript(path, mem string, seen map[string]bool) (reads, writes int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 256<<10)
	marker := []byte("/memory/")
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && bytes.Contains(line, marker) {
			rd, wr := countLine(line, mem, seen)
			reads += rd
			writes += wr
		}
		if errors.Is(err, io.EOF) {
			return reads, writes, nil
		}
		if err != nil {
			return reads, writes, err
		}
	}
}

func countLine(line []byte, mem string, seen map[string]bool) (reads, writes int) {
	var tl transcriptLine
	if json.Unmarshal(line, &tl) != nil || tl.Message.Role != "assistant" {
		return 0, 0
	}
	var content []toolUse
	if json.Unmarshal(tl.Message.Content, &content) != nil {
		return 0, 0
	}
	for _, c := range content {
		if c.Type != "tool_use" || seen[c.ID] {
			continue
		}
		seen[c.ID] = c.ID != ""
		switch {
		case c.Name == "Read" && strings.HasPrefix(c.Input.FilePath, mem):
			reads++
		case (c.Name == "Write" || c.Name == "Edit") && strings.HasPrefix(c.Input.FilePath, mem):
			writes++
		case c.Name == "Bash" && strings.Contains(c.Input.Command, mem) && bashReadRE.MatchString(c.Input.Command):
			reads++
		}
	}
	return reads, writes
}
