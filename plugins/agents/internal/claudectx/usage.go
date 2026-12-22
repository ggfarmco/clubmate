package claudectx

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	subagentsDir   = "subagents"
	advisorRequest = "advisor_message"
)

var requestMarks = [][]byte{[]byte(`"usage"`), []byte(`"assistant"`)}

type Request struct {
	ID      string
	At      time.Time
	Model   string
	Out     int64
	Fresh   int64
	Reread  int64
	Advisor int64
	Sub     bool
}

type usage struct {
	Type     string `json:"type"`
	Output   int64  `json:"output_tokens"`
	Input    int64  `json:"input_tokens"`
	Creation int64  `json:"cache_creation_input_tokens"`
	Read     int64  `json:"cache_read_input_tokens"`
}

type requestLine struct {
	Type       string          `json:"type"`
	Timestamp  time.Time       `json:"timestamp"`
	ForkedFrom json.RawMessage `json:"forkedFrom"`
	Message    struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			usage
			Iterations []usage `json:"iterations"`
		} `json:"usage"`
	} `json:"message"`
}

func Requests(path string, from int64) (reqs []Request, next int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, from, err
	}
	defer f.Close()
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil, from, err
	}
	sub := filepath.Base(filepath.Dir(path)) == subagentsDir
	seen := map[string]bool{}
	next = from
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return reqs, next, nil
		}
		if err != nil {
			return nil, from, fmt.Errorf("read %s: %w", path, err)
		}
		next += int64(len(line))
		req, ok := requestOf(line)
		if !ok || seen[req.ID] {
			continue
		}
		seen[req.ID] = true
		req.Sub = sub
		reqs = append(reqs, req)
	}
}

func Subagents(path string) ([]string, error) {
	return filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), subagentsDir, "agent-*.jsonl"))
}

func requestOf(line []byte) (Request, bool) {
	for _, mark := range requestMarks {
		if !bytes.Contains(line, mark) {
			return Request{}, false
		}
	}
	var l requestLine
	if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || l.Message.ID == "" || l.Message.Usage == nil || len(l.ForkedFrom) > 0 {
		return Request{}, false
	}
	u := l.Message.Usage
	req := Request{ID: l.Message.ID, At: l.Timestamp, Model: l.Message.Model, Out: u.Output, Fresh: u.Input + u.Creation, Reread: u.Read}
	for _, i := range u.Iterations {
		if i.Type == advisorRequest {
			req.Advisor += i.Output + i.Input + i.Creation
		}
	}
	return req, true
}
