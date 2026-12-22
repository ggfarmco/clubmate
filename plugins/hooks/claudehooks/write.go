package claudehooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

var writeMu sync.Mutex

var (
	ErrNotFound = errors.New("the hook is not in the file any more")
	ErrNotEdit  = errors.New("this kind of hook cannot be edited here")
)

func Save(path string, h Hook, replaceID string) error {
	if !Editable(h.Kind) {
		return fmt.Errorf("%w: %q", ErrNotEdit, h.Kind)
	}
	if h.Event == "" || h.Text == "" {
		return errors.New("a hook needs an event and its command or prompt")
	}
	if h.Timeout < 0 {
		return errors.New("the timeout cannot be negative")
	}
	matcher := normMatcher(h.Matcher)
	if !TakesMatcher(h.Event) {
		matcher = ""
	}
	return modify(path, func(d *doc) ([]byte, error) {
		if replaceID == "" {
			return d.addHook(h.Event, matcher, newHook(h), nil)
		}
		l, ok := d.find(path, replaceID)
		if !ok {
			return nil, ErrNotFound
		}
		return d.replace(l, h, matcher)
	})
}

func Delete(path, id string) error {
	return modify(path, func(d *doc) ([]byte, error) {
		l, ok := d.find(path, id)
		if !ok {
			return nil, ErrNotFound
		}
		out, _ := d.cutHook(l)
		return out, nil
	})
}

func textKey(kind string) string {
	if kind == KindPrompt {
		return "prompt"
	}
	return "command"
}

func newHook(h Hook) object {
	o := object{{"type", h.Kind}, {textKey(h.Kind), h.Text}}
	if h.Timeout > 0 {
		o = append(o, field{"timeout", h.Timeout})
	}
	return o
}

func (d *doc) find(path, id string) (loc, bool) {
	var found loc
	var ok bool
	d.walk(func(l loc) {
		if !ok && hookID(path, l) == id {
			found, ok = l, true
		}
	})
	return found, ok
}

func (d *doc) at(eventIdx, groupIdx, hookIdx int) (loc, bool) {
	var found loc
	var ok bool
	d.walk(func(l loc) {
		if l.eventIdx == eventIdx && l.groupIdx == groupIdx && l.hookIdx == hookIdx {
			found, ok = l, true
		}
	})
	return found, ok
}

func (d *doc) replace(l loc, h Hook, matcher string) ([]byte, error) {
	var old RawHook
	_ = json.Unmarshal(d.data[l.hook.start:l.hook.end], &old)
	if !Editable(old.Type) {
		return nil, fmt.Errorf("%w: %q", ErrNotEdit, old.Type)
	}
	ei, gi, hi := l.eventIdx, l.groupIdx, l.hookIdx
	steps := []func(*doc, loc) []byte{
		func(d *doc, l loc) []byte { return d.setScalar(l.hook, "type", h.Kind) },
		func(d *doc, l loc) []byte { return d.setScalar(l.hook, textKey(h.Kind), h.Text) },
	}
	if old.Type != h.Kind {
		steps = append(steps, func(d *doc, l loc) []byte { return d.dropMember(l.hook, textKey(old.Type)) })
	}
	if h.Timeout > 0 {
		steps = append(steps, func(d *doc, l loc) []byte { return d.setScalar(l.hook, "timeout", h.Timeout) })
	} else {
		steps = append(steps, func(d *doc, l loc) []byte { return d.dropMember(l.hook, "timeout") })
	}
	cur := d
	for _, step := range steps {
		next, err := reparse(step(cur, l))
		if err != nil {
			return nil, err
		}
		cur = next
		var ok bool
		if l, ok = cur.at(ei, gi, hi); !ok {
			return nil, ErrNotFound
		}
	}
	if l.event == h.Event && normMatcher(l.rawMatch) == matcher {
		return cur.data, nil
	}
	if l.event == h.Event && l.hookArr.count() == 1 {
		if matcher == "" {
			return cur.dropMember(l.group, "matcher"), nil
		}
		return cur.setScalar(l.group, "matcher", matcher), nil
	}
	body := cur.text(l.hook)
	cut, _ := cur.cutHook(l)
	next, err := reparse(cut)
	if err != nil {
		return nil, err
	}
	return next.addHook(h.Event, matcher, json.RawMessage(body), nil)
}

func reparse(data []byte) (*doc, error) {
	return parseDoc(data)
}

func (d *doc) setScalar(obj *node, key string, v any) []byte {
	if i := obj.index(key); i >= 0 {
		val := obj.members[i].val
		var same bool
		switch x := v.(type) {
		case string:
			cur, ok := d.str(val)
			same = ok && cur == x
		case int:
			same = d.text(val) == strconv.Itoa(x)
		}
		if same {
			return d.data
		}
		return d.splice(val.start, val.end, d.render(v, d.lineIndent(obj.start)))
	}
	return d.addMember(obj, key, v)
}

func (d *doc) dropMember(obj *node, key string) []byte {
	i := obj.index(key)
	if i < 0 {
		return d.data
	}
	out, _ := d.cut(obj, i)
	return out
}

func (d *doc) addMember(c *node, key string, v any) []byte {
	ind := d.itemIndent(c)
	return d.insert(c, c.count(), quote(key)+d.st.colon+d.render(v, ind), nil)
}

func (d *doc) addHook(event, matcher string, hook any, hint *cutInfo) ([]byte, error) {
	group := func() any {
		g := object{}
		if matcher != "" {
			g = append(g, field{"matcher", matcher})
		}
		return append(g, field{"hooks", []any{hook}})
	}
	hooks := d.root.get("hooks")
	switch {
	case hooks == nil:
		return d.addMember(d.root, "hooks", object{{event, []any{group()}}}), nil
	case hooks.kind != '{':
		return nil, errors.New(`"hooks" is not an object`)
	}
	groups := hooks.get(event)
	switch {
	case groups == nil:
		return d.addMember(hooks, event, []any{group()}), nil
	case groups.kind != '[':
		return nil, fmt.Errorf("%q is not a list", event)
	}
	for _, g := range groups.elems {
		arr := g.get("hooks")
		if g.kind != '{' || arr == nil || arr.kind != '[' {
			continue
		}
		raw, _ := d.str(g.get("matcher"))
		if normMatcher(raw) == matcher {
			return d.insert(arr, arr.count(), d.render(hook, d.itemIndent(arr)), hint), nil
		}
	}
	return d.insert(groups, groups.count(), d.render(group(), d.itemIndent(groups)), nil), nil
}

const (
	levelHook  = "hook"
	levelGroup = "group"
	levelEvent = "event"
)

func (d *doc) cutHook(l loc) ([]byte, cutLevel) {
	container, idx, level := l.hookArr, l.hookIdx, levelHook
	if l.hookArr.count() == 1 {
		container, idx, level = l.groups, l.groupIdx, levelGroup
		if l.groups.count() == 1 {
			container, idx, level = l.hooks, l.eventIdx, levelEvent
		}
	}
	out, ci := d.cut(container, idx)
	return out, cutLevel{level, ci}
}

type cutLevel struct {
	level string
	cut   cutInfo
}

func modify(path string, fn func(*doc) ([]byte, error)) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	data, err := os.ReadFile(path)
	created := false
	switch {
	case errors.Is(err, fs.ErrNotExist), err == nil && len(bytes.TrimSpace(data)) == 0:
		data, created = []byte("{}"), true
	case err != nil:
		return err
	}
	d, err := parseDoc(data)
	if err != nil {
		return fmt.Errorf("%s was not changed: %w", path, err)
	}
	out, err := fn(d)
	if err != nil {
		return err
	}
	if created {
		out = append(out, d.st.eol...)
	} else if bytes.Equal(out, data) {
		return nil
	}
	return writeAtomic(path, out)
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".hooks-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
