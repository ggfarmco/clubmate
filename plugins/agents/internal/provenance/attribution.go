package provenance

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"clubmate/plugins/internal/gitrepo"
)

const (
	NotesRef         = "refs/notes/clubmate"
	attributionLimit = 200

	noteSession    = "Clubmate-Session"
	noteTurn       = "Clubmate-Turn"
	noteAgent      = "Clubmate-Agent"
	noteTitle      = "Clubmate-Title"
	notePrompt     = "Clubmate-Prompt"
	noteCheckpoint = "Clubmate-Checkpoint"
)

var ErrNotRepo = errors.New("not inside a git repository")

type Attribution struct {
	Commit     string `json:"commit,omitempty"`
	StartLine  int    `json:"startLine,omitempty"`
	EndLine    int    `json:"endLine,omitempty"`
	Session    string `json:"session"`
	Turn       int    `json:"turn"`
	Agent      string `json:"agent,omitempty"`
	Title      string `json:"title,omitempty"`
	Prompt     string `json:"prompt,omitempty"`
	Checkpoint string `json:"checkpoint,omitempty"`
	Builder    string `json:"builder,omitempty"`
}

func Attribute(ctx context.Context, root string, at Attribution) ([]string, error) {
	head, _ := GitOutput(ctx, root, nil, "rev-parse", "--verify", "-q", "HEAD")
	if head == "" {
		return nil, nil
	}
	args := []string{"rev-list", "--max-count=" + strconv.Itoa(attributionLimit), head}
	if start, _ := GitOutput(ctx, root, nil, "rev-parse", "--verify", "-q", at.Checkpoint+"^"); start != "" {
		args = append(args, "^"+start)
	}
	args = append(args, "--not")
	if branch, _ := GitOutput(ctx, root, nil, "symbolic-ref", "--short", "-q", "HEAD"); branch != "" {
		args = append(args, "--exclude="+branch, "--branches", "--exclude=*/"+branch, "--remotes")
	} else {
		args = append(args, "--branches", "--remotes")
	}
	out, err := GitOutput(ctx, root, nil, args...)
	if err != nil {
		return nil, err
	}
	note := formatNote(at)
	var noted []string
	for commit := range strings.FieldsSeq(out) {
		if _, err := GitOutput(ctx, root, nil, "notes", "--ref", NotesRef, "show", commit); err == nil {
			continue
		}
		if _, err := GitOutput(ctx, root, gitrepo.Identity, "notes", "--ref", NotesRef, "add", "-m", note, commit); err != nil {
			return noted, err
		}
		noted = append(noted, commit)
	}
	return noted, nil
}

func Blame(ctx context.Context, path string, startLine, endLine int) ([]Attribution, error) {
	root, ok := gitrepo.RepoRoot(filepath.Dir(path))
	if !ok {
		return nil, ErrNotRepo
	}
	args := []string{"blame", "--porcelain"}
	if startLine > 0 {
		args = append(args, "-L", strconv.Itoa(startLine)+","+lineEnd(endLine))
	}
	out, err := gitrepo.Run(ctx, root, append(args, "--", path)...)
	if err != nil {
		return nil, fmt.Errorf("git blame: %w", err)
	}
	notes := map[string]Attribution{}
	var ranges []Attribution
	for commit, line := range blameLines(out) {
		at, seen := notes[commit]
		if !seen {
			at, _ = OfCommit(ctx, root, commit)
			notes[commit] = at
		}
		if at.Session == "" {
			continue
		}
		if n := len(ranges); n > 0 && ranges[n-1].Commit == commit && ranges[n-1].EndLine == line-1 {
			ranges[n-1].EndLine = line
			continue
		}
		at.StartLine, at.EndLine = line, line
		ranges = append(ranges, at)
	}
	return ranges, nil
}

func OfCommit(ctx context.Context, root, rev string) (Attribution, error) {
	commit, err := GitOutput(ctx, root, nil, "rev-parse", "--verify", "-q", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return Attribution{}, err
	}
	note, err := GitOutput(ctx, root, nil, "notes", "--ref", NotesRef, "show", commit)
	if err != nil {
		return Attribution{Commit: commit}, nil
	}
	return ParseNote(commit, note), nil
}

func formatNote(at Attribution) string {
	var b strings.Builder
	for _, kv := range [][2]string{
		{noteSession, at.Session},
		{noteTurn, strconv.Itoa(at.Turn)},
		{noteAgent, at.Agent},
		{noteTitle, at.Title},
		{notePrompt, at.Prompt},
		{noteCheckpoint, at.Checkpoint},
	} {
		if v := strings.Join(strings.Fields(kv[1]), " "); v != "" {
			b.WriteString(kv[0] + ": " + v + "\n")
		}
	}
	return b.String()
}

func ParseNote(commit, note string) Attribution {
	at := Attribution{Commit: commit}
	for line := range strings.Lines(note) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if !ok {
			continue
		}
		switch key {
		case noteSession:
			at.Session = value
		case noteTurn:
			at.Turn, _ = strconv.Atoi(value)
		case noteAgent:
			at.Agent = value
		case noteTitle:
			at.Title = value
		case notePrompt:
			at.Prompt = value
		case noteCheckpoint:
			at.Checkpoint = value
		}
	}
	return at
}

func blameLines(out []byte) func(func(string, int) bool) {
	return func(yield func(string, int) bool) {
		sc := bufio.NewScanner(bytes.NewReader(out))
		sc.Buffer(nil, len(out)+1)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "\t") {
				continue
			}
			fields := strings.Fields(sc.Text())
			if len(fields) < 3 || !isObjectID(fields[0]) || strings.Trim(fields[0], "0") == "" {
				continue
			}
			line, err := strconv.Atoi(fields[2])
			if err != nil {
				continue
			}
			if !yield(fields[0], line) {
				return
			}
		}
	}
}

func isObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}

func lineEnd(endLine int) string {
	if endLine <= 0 {
		return ""
	}
	return strconv.Itoa(endLine)
}

func GitOutput(ctx context.Context, root string, env []string, args ...string) (string, error) {
	out, err := gitrepo.RunEnv(ctx, root, env, args...)
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}
