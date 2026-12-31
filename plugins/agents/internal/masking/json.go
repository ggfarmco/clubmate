package masking

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"clubmate/internal/secretmask"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/eventlog"
)

var (
	freeKeys   = []string{"rawInput", "rawOutput", "_meta"}
	fixedKeys  = []string{"id", "kind", "type", "status", "sessionUpdate", "request", "call", "sha", "mimeType", "data"}
	choiceKeys = []string{"value", "currentValue"}
	setupKinds = []string{eventlog.KindNew, eventlog.KindResume, eventlog.KindSetMode, eventlog.KindSetConfig}

	innerUpdates = []string{harness.UpdateToolCallUpdate, harness.UpdateUsage, harness.UpdateAvailableCommands, harness.UpdateCurrentMode, harness.UpdateConfigOption, harness.UpdateSessionInfo, harness.UpdateCursor}
)

type jsonMasker struct {
	mask  *secretmask.Masker
	in    []byte
	fixed []string
	out   []byte
	done  int
	names []string
}

func Inner(update string) bool { return slices.Contains(innerUpdates, update) }

func (b *Book) Payload(kind string, raw json.RawMessage) (json.RawMessage, []string) {
	m := b.Masker()
	if m == nil || len(raw) < secretmask.MinValue {
		return raw, nil
	}
	w := jsonMasker{mask: m, in: raw, fixed: fixedKeys}
	if slices.Contains(setupKinds, kind) || eventlog.UpdateOf(raw) == harness.UpdateConfigOption {
		w.fixed = append(slices.Clone(fixedKeys), choiceKeys...)
	}
	if end, ok := w.value(0, false, "", ""); !ok || len(bytes.TrimSpace(raw[end:])) > 0 {
		out, names := m.Mask(string(raw))
		return json.RawMessage(out), names
	}
	if len(w.names) == 0 {
		return raw, nil
	}
	slices.Sort(w.names)
	return append(w.out, raw[w.done:]...), slices.Compact(w.names)
}

func (w *jsonMasker) value(i int, free bool, key, parent string) (int, bool) {
	i = w.space(i)
	if i >= len(w.in) {
		return i, false
	}
	switch w.in[i] {
	case '{':
		return w.object(i, free, key)
	case '[':
		return w.array(i, free, key, parent)
	case '"':
		end, escaped, ok := w.text(i)
		if ok && (free || !w.keeps(key, parent)) {
			w.replace(i, end, escaped)
		}
		return end, ok
	}
	start := i
	for i < len(w.in) && !strings.ContainsRune(",]} \t\r\n", rune(w.in[i])) {
		i++
	}
	return i, i > start
}

func (w *jsonMasker) object(i int, free bool, key string) (int, bool) {
	if i = w.space(i + 1); w.at(i, '}') {
		return i + 1, true
	}
	for {
		start := w.space(i)
		if !w.at(start, '"') {
			return start, false
		}
		end, escaped, ok := w.text(start)
		if !ok {
			return end, false
		}
		if free {
			w.replace(start, end, escaped)
		}
		name := string(w.in[start+1 : end-1])
		if i = w.space(end); !w.at(i, ':') {
			return i, false
		}
		if i, ok = w.value(i+1, free || slices.Contains(freeKeys, name), name, key); !ok {
			return i, false
		}
		if i = w.space(i); w.at(i, '}') {
			return i + 1, true
		}
		if !w.at(i, ',') {
			return i, false
		}
		i++
	}
}

func (w *jsonMasker) array(i int, free bool, key, parent string) (int, bool) {
	if i = w.space(i + 1); w.at(i, ']') {
		return i + 1, true
	}
	for {
		var ok bool
		if i, ok = w.value(i, free, key, parent); !ok {
			return i, false
		}
		if i = w.space(i); w.at(i, ']') {
			return i + 1, true
		}
		if !w.at(i, ',') {
			return i, false
		}
		i++
	}
}

func (w *jsonMasker) keeps(key, parent string) bool {
	return slices.Contains(w.fixed, key) || strings.HasSuffix(key, "Id") || key == "path" && parent == "locations"
}

func (w *jsonMasker) replace(start, end int, escaped bool) {
	if end-start-2 < secretmask.MinValue {
		return
	}
	text := string(w.in[start+1 : end-1])
	if escaped && json.Unmarshal(w.in[start:end], &text) != nil {
		return
	}
	masked, names := w.mask.Mask(text)
	if len(names) == 0 {
		return
	}
	raw, err := json.Marshal(masked)
	if err != nil {
		return
	}
	w.out = append(append(w.out, w.in[w.done:start]...), raw...)
	w.done = end
	w.names = append(w.names, names...)
}

func (w *jsonMasker) text(i int) (int, bool, bool) {
	escaped := false
	for i++; i < len(w.in); i++ {
		switch w.in[i] {
		case '"':
			return i + 1, escaped, true
		case '\\':
			escaped = true
			i++
		}
	}
	return len(w.in), escaped, false
}

func (w *jsonMasker) space(i int) int {
	for i < len(w.in) && (w.in[i] == ' ' || w.in[i] == '\n' || w.in[i] == '\t' || w.in[i] == '\r') {
		i++
	}
	return i
}

func (w *jsonMasker) at(i int, c byte) bool { return i < len(w.in) && w.in[i] == c }
