package masking

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"clubmate/internal/secretmask"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/eventlog"
)

var messageChunks = []string{harness.UpdateUserMessageChunk, harness.UpdateAgentMessageChunk, harness.UpdateAgentThoughtChunk}

type storedLine struct {
	raw    []byte
	fields map[string]json.RawMessage
	kind   string
	turn   int
	agent  string
	update string
	id     string
	text   string
	chunk  bool
}

type logMasker struct {
	masks *Book
	out   *bufio.Writer
	lines []*storedLine
	open  map[string][]*storedLine
}

func (b *Book) Log(in io.Reader, out io.Writer) error {
	if b.Masker() == nil {
		_, err := io.Copy(out, in)
		return err
	}
	w := &logMasker{masks: b, out: bufio.NewWriter(out), open: map[string][]*storedLine{}}
	r := bufio.NewReader(in)
	for {
		raw, err := r.ReadBytes('\n')
		if len(raw) > 0 {
			if err := w.add(readStoredLine(raw)); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	for agent := range w.open {
		w.end(agent)
	}
	return errors.Join(w.write(), w.out.Flush())
}

func readStoredLine(raw []byte) *storedLine {
	l := &storedLine{raw: raw}
	if json.Unmarshal(raw, &l.fields) != nil {
		l.fields = nil
		return l
	}
	var e eventlog.Envelope
	if json.Unmarshal(raw, &e) != nil {
		l.fields = nil
		return l
	}
	l.kind, l.turn, l.agent = e.Kind, e.Turn, e.AgentSession
	if l.kind != eventlog.KindUpdate {
		return l
	}
	l.update = eventlog.UpdateOf(e.Payload)
	var u struct {
		MessageID    string               `json:"messageId"`
		CompactionID string               `json:"compactionId"`
		Content      harness.ContentBlock `json:"content"`
	}
	message := slices.Contains(messageChunks, l.update)
	if (message || l.update == harness.UpdateCompactionChunk) && json.Unmarshal(e.Payload, &u) == nil && u.Content.Type == "text" {
		l.id, l.text, l.chunk = u.MessageID+u.CompactionID, u.Content.Text, true
	}
	return l
}

func (w *logMasker) add(l *storedLine) error {
	run := w.open[l.agent]
	switch {
	case l.chunk && len(run) > 0 && run[0].follows(l):
		w.open[l.agent] = append(run, l)
	case l.chunk:
		w.end(l.agent)
		w.open[l.agent] = []*storedLine{l}
	case l.fields == nil, l.kind == eventlog.KindUpdate && slices.Contains(innerUpdates, l.update):
	default:
		w.end(l.agent)
	}
	w.lines = append(w.lines, l)
	if len(w.open) > 0 {
		return nil
	}
	return w.write()
}

func (l *storedLine) follows(next *storedLine) bool {
	return l.update == next.update && l.id == next.id && l.turn == next.turn
}

func (w *logMasker) end(agent string) {
	run := w.open[agent]
	delete(w.open, agent)
	if len(run) < 2 {
		return
	}
	m := w.masks.Masker()
	if m == nil || !splitValue(m, run) {
		return
	}
	var whole strings.Builder
	for _, l := range run {
		whole.WriteString(l.text)
	}
	masked, _ := m.Mask(whole.String())
	for i, l := range run {
		text := ""
		if i == 0 {
			text = masked
		}
		if raw, err := eventlog.ChunkPayload(l.update, l.id, text); err == nil {
			l.fields["payload"], l.raw = raw, nil
		}
	}
}

func splitValue(m *secretmask.Masker, run []*storedLine) bool {
	stream := m.Stream()
	total, alone := 0, 0
	for _, l := range run {
		_, names := stream.Push([]byte(l.text))
		total += len(names)
		single := m.Stream()
		_, names = single.Push([]byte(l.text))
		_, last := single.Close()
		alone += len(names) + len(last)
	}
	_, names := stream.Close()
	return total+len(names) != alone
}

func (w *logMasker) write() error {
	for _, l := range w.lines {
		raw, err := w.mask(l)
		if err != nil {
			return err
		}
		if _, err := w.out.Write(raw); err != nil {
			return err
		}
	}
	w.lines = w.lines[:0]
	return nil
}

func (w *logMasker) mask(l *storedLine) ([]byte, error) {
	if l.fields == nil {
		text, _ := w.masks.Text(string(l.raw))
		return []byte(text), nil
	}
	payload, names := w.masks.Payload(l.kind, l.fields["payload"])
	if len(names) == 0 && l.raw != nil {
		return l.raw, nil
	}
	l.fields["payload"] = payload
	raw, err := json.Marshal(l.fields)
	if err != nil {
		return nil, fmt.Errorf("mask a log line: %w", err)
	}
	return append(bytes.TrimSpace(raw), '\n'), nil
}
