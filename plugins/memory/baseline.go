package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	baselineKey     = "baseline"
	baselineDays    = 30
	baselineTimeout = 5 * time.Minute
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
	From  int64            `json:"from"`
	To    int64            `json:"to"`
	Repos map[string]usage `json:"repos"`
	Total usage            `json:"total"`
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

func (a *app) startBaseline(repos []string) {
	if !a.baselineRunning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.baselineRunning.Store(false)
		ctx, cancel := context.WithTimeout(a.bg, baselineTimeout)
		defer cancel()
		var b baseline
		ok, err := a.h.StorageGet(ctx, baselineKey, &b)
		if err != nil || ok {
			logError("read baseline", err)
			return
		}
		b, err = a.takeBaseline(ctx, repos)
		if err != nil {
			logError("baseline", err)
			return
		}
		logError("store baseline", a.h.StorageSet(ctx, baselineKey, b))
	}()
}

func (a *app) takeBaseline(ctx context.Context, repos []string) (baseline, error) {
	to := a.now()
	from := to.AddDate(0, 0, -baselineDays)
	b := baseline{From: from.Unix(), To: to.Unix(), Repos: map[string]usage{}}
	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return baseline{}, err
		}
		u, err := countUsage(ctx, filepath.Join(a.claudeDir, "projects", claudeProjectDir(repo)), from)
		if err != nil {
			return baseline{}, err
		}
		b.Repos[repo] = u
		b.Total.Sessions += u.Sessions
		b.Total.ReadSessions += u.ReadSessions
		b.Total.Reads += u.Reads
		b.Total.Writes += u.Writes
		b.Total.MemoryBytes += u.MemoryBytes
	}
	return b, nil
}

func countUsage(ctx context.Context, project string, from time.Time) (usage, error) {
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
		if err != nil || info.ModTime().Before(from) {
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
