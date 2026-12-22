package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/sdui"
)

type auditDigests struct {
	mu   sync.Mutex
	days map[string]dayDigest
}

type dayDigest struct {
	size     int64
	mod      time.Time
	counts   map[auditKind]int
	sessions []sdui.Option
}

type auditKind struct {
	secret   string
	session  string
	mode     string
	decision string
}

func (p *plugin) auditPart(f auditFilter, limit int, each func(dayDigest)) (records []Record, total int, err error) {
	days, err := p.auditFiles()
	if err != nil {
		return nil, 0, err
	}
	p.digests.keep(days)
	for _, day := range slices.Backward(days) {
		d, err := p.dayDigest(day)
		if err != nil {
			return nil, 0, err
		}
		each(d)
		n := d.count(f)
		total += n
		if n == 0 || len(records) >= limit {
			continue
		}
		list, err := p.auditDay(day, map[string]Record{})
		if err != nil {
			return nil, 0, err
		}
		for _, r := range slices.Backward(list) {
			if len(records) < limit && f.keeps(r) {
				records = append(records, r)
			}
		}
	}
	return records, total, nil
}

func (p *plugin) auditRecord(id string) (*Record, error) {
	stamp, _, _ := strings.Cut(id, "-")
	at, err := time.Parse(auditTime, stamp)
	if err != nil {
		return nil, nil
	}
	list, err := p.auditDay(at.Format(time.DateOnly)+auditFileExt, map[string]Record{})
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(r Record) bool { return r.ID == id })
	if i < 0 {
		return nil, nil
	}
	return &list[i], nil
}

func (p *plugin) dayDigest(day string) (dayDigest, error) {
	info, err := os.Stat(filepath.Join(p.auditDir, day))
	if errors.Is(err, fs.ErrNotExist) {
		return dayDigest{}, nil
	}
	if err != nil {
		return dayDigest{}, err
	}
	if d, ok := p.digests.get(day); ok && d.size == info.Size() && d.mod.Equal(info.ModTime()) {
		return d, nil
	}
	list, err := p.auditDay(day, map[string]Record{})
	if err != nil {
		return dayDigest{}, err
	}
	d := dayDigest{size: info.Size(), mod: info.ModTime(), counts: map[auditKind]int{}}
	seen := map[string]bool{}
	for _, r := range slices.Backward(list) {
		d.counts[auditKind{secret: r.Secret, session: r.Session, mode: r.Mode, decision: r.Decision}]++
		if r.Session != "" && !seen[r.Session] {
			seen[r.Session] = true
			d.sessions = append(d.sessions, r.sessionOption())
		}
	}
	p.digests.put(day, d)
	return d, nil
}

func (d dayDigest) count(f auditFilter) int {
	total := 0
	for k, n := range d.counts {
		if f.keeps(Record{Secret: k.secret, Session: k.session, Mode: k.mode, Decision: k.decision}) {
			total += n
		}
	}
	return total
}

func (a *auditDigests) get(day string) (dayDigest, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d, ok := a.days[day]
	return d, ok
}

func (a *auditDigests) put(day string, d dayDigest) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.days[day] = d
}

func (a *auditDigests) keep(days []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for day := range a.days {
		if !slices.Contains(days, day) {
			delete(a.days, day)
		}
	}
}
