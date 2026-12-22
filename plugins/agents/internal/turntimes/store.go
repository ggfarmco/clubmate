package turntimes

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	Keep      = 90 * day
	dayExt    = ".jsonl"
	sinceFile = "since"
)

type Cursor struct {
	Off  int64
	Last int64
}

type Mark struct {
	Session string `json:"s"`
	Off     int64  `json:"off"`
	Last    int64  `json:"last"`
}

type Store struct {
	dir     string
	since   time.Time
	now     time.Time
	places  map[string]place
	firsts  map[string]time.Time
	pruned  time.Time
	tornDay map[string]bool
}

type place struct {
	Cursor
	first time.Time
	row   string
	at    int64
	size  int
	off   int64
}

type rowHead struct {
	V         int       `json:"v"`
	Session   string    `json:"s"`
	Workspace string    `json:"ws"`
	Off       int64     `json:"off"`
	Last      int64     `json:"last"`
	From      time.Time `json:"from"`
}

func OpenStore(dir string, now time.Time) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, now: now, places: map[string]place{}, firsts: map[string]time.Time{}, tornDay: map[string]bool{}}
	if err := s.readSince(now); err != nil {
		return nil, err
	}
	if err := s.Prune(now); err != nil {
		return nil, err
	}
	days, err := s.days()
	if err != nil {
		return nil, err
	}
	for _, name := range days {
		at := int64(0)
		whole, err := eachLine(filepath.Join(dir, name), func(line []byte) {
			var h rowHead
			if json.Unmarshal(line, &h) == nil && h.Session != "" {
				s.note(h, name, at, len(line))
			}
			at += int64(len(line))
		})
		if err != nil {
			return nil, err
		}
		s.tornDay[name] = !whole
	}
	return s, nil
}

func (s *Store) Since() time.Time {
	return s.since
}

func (s *Store) Cursor(session string) Cursor {
	return s.places[session].Cursor
}

func (s *Store) First(workspace string) time.Time {
	return s.firsts[workspace]
}

func (s *Store) SessionFirst(session string) time.Time {
	return s.places[session].first
}

func (s *Store) LastRow(session string) (*Row, error) {
	p := s.places[session]
	if p.row == "" {
		return nil, nil
	}
	f, err := os.Open(filepath.Join(s.dir, p.row))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	line := make([]byte, p.size)
	if _, err := f.ReadAt(line, p.at); err != nil {
		return nil, err
	}
	var r Row
	if err := json.Unmarshal(line, &r); err != nil {
		return nil, fmt.Errorf("read the last row of %s: %w", session, err)
	}
	return &r, nil
}

func (s *Store) Append(rows []Row, mark *Mark) error {
	type dayLines struct {
		heads []rowHead
		lines [][]byte
	}
	byDay := map[string]*dayLines{}
	add := func(name string, h rowHead, v any) error {
		line, err := json.Marshal(v)
		if err != nil {
			return err
		}
		d := byDay[name]
		if d == nil {
			d = &dayLines{}
			byDay[name] = d
		}
		d.heads, d.lines = append(d.heads, h), append(d.lines, append(line, '\n'))
		return nil
	}
	marks := map[string]Mark{}
	if mark != nil {
		marks[mark.Session] = *mark
	}
	for _, r := range rows {
		h := rowHead{V: r.V, Session: r.Session, Workspace: r.Workspace, Off: r.Off, Last: r.Last, From: r.From}
		if r.From.Before(s.now.Add(-Keep)) {
			if h.Off > marks[h.Session].Off {
				marks[h.Session] = Mark{Session: h.Session, Off: h.Off, Last: h.Last}
			}
			continue
		}
		h.V, r.V = Version, Version
		if err := add(dayFile(r.From), h, r); err != nil {
			return err
		}
	}
	for _, m := range marks {
		if err := add(dayFile(s.now), rowHead{Session: m.Session, Off: m.Off, Last: m.Last}, m); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(byDay)) {
		d := byDay[name]
		at, err := s.write(name, bytes.Join(d.lines, nil))
		if err != nil {
			return err
		}
		for i, h := range d.heads {
			s.note(h, name, at, len(d.lines[i]))
			at += int64(len(d.lines[i]))
		}
	}
	return nil
}

func (s *Store) Load(from time.Time, session string) ([]Row, error) {
	days, err := s.days()
	if err != nil {
		return nil, err
	}
	index := map[string]int{}
	var rows []Row
	key := []byte(`"s":"` + session + `"`)
	for _, name := range days {
		if name < dayFile(from) {
			continue
		}
		_, err := eachLine(filepath.Join(s.dir, name), func(line []byte) {
			if session != "" && !bytes.Contains(line, key) {
				return
			}
			var r Row
			if json.Unmarshal(line, &r) != nil || r.V == 0 || session != "" && r.Session != session {
				return
			}
			if i, ok := index[r.ID]; ok {
				rows[i] = r
				return
			}
			index[r.ID] = len(rows)
			rows = append(rows, r)
		})
		if err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func (s *Store) Prune(now time.Time) error {
	s.now = now
	if now.Sub(s.pruned) < day {
		return nil
	}
	s.pruned = now
	days, err := s.days()
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range days {
		if name < dayFile(now.Add(-Keep)) {
			errs = append(errs, os.Remove(filepath.Join(s.dir, name)))
		}
	}
	return errors.Join(errs...)
}

func (s *Store) note(h rowHead, name string, at int64, size int) {
	p := s.places[h.Session]
	if h.Off >= p.Off {
		p.Cursor = Cursor{Off: h.Off, Last: h.Last}
	}
	if h.V > 0 {
		if h.Off >= p.off {
			p.row, p.at, p.size, p.off = name, at, size, h.Off
		}
		if p.first.IsZero() || h.From.Before(p.first) {
			p.first = h.From
		}
		if f, ok := s.firsts[h.Workspace]; !ok || h.From.Before(f) {
			s.firsts[h.Workspace] = h.From
		}
	}
	s.places[h.Session] = p
}

func (s *Store) write(name string, data []byte) (at int64, err error) {
	f, err := os.OpenFile(filepath.Join(s.dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	at = info.Size()
	if s.tornDay[name] {
		data = append([]byte{'\n'}, data...)
		at++
	}
	n, err := f.Write(data)
	if err != nil {
		s.tornDay[name] = s.tornDay[name] || n > 0
		return 0, err
	}
	s.tornDay[name] = false
	return at, nil
}

func (s *Store) days() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if name := e.Name(); !e.IsDir() && strings.HasSuffix(name, dayExt) {
			if _, err := time.Parse(time.DateOnly, strings.TrimSuffix(name, dayExt)); err == nil {
				names = append(names, name)
			}
		}
	}
	return names, nil
}

func (s *Store) readSince(now time.Time) error {
	path := filepath.Join(s.dir, sinceFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		if at, err := time.Parse(time.RFC3339, strings.TrimSpace(string(raw))); err == nil {
			s.since = at
			return nil
		}
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	s.since = now.UTC().Truncate(time.Second)
	return os.WriteFile(path, []byte(s.since.Format(time.RFC3339)+"\n"), 0o600)
}

func dayFile(at time.Time) string {
	return at.UTC().Format(time.DateOnly) + dayExt
}

func eachLine(path string, fn func(line []byte)) (whole bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return true, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return len(line) == 0, nil
		}
		if err != nil {
			return true, err
		}
		fn(line)
	}
}
