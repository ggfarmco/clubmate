package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/metrics"
)

const (
	metricsQuotaMiB  = 512
	metricsOldest    = 31
	metricsHourly    = 60
	metricsNewIDs    = 10
	metricsDailySize = 16 << 20
	metricsBlock     = 4 << 10
	metricsSuffix    = ".json"
)

var errBadDay = errors.New("the day must be one of the last 31 days")

type metricsLimits struct {
	ip    *limiter
	newID *limiter
	size  *limiter
}

type metricsStore struct {
	dir   string
	quota int64

	mu    sync.Mutex
	used  int64
	kinds map[string]map[string]map[string]metricsFile
}

type metricsFile struct {
	size int64
	at   time.Time
}

func newMetricsLimits(now func() time.Time) *metricsLimits {
	return &metricsLimits{
		ip:    newLimiter(metricsHourly/3600.0, metricsHourly, now),
		newID: newLimiter(metricsNewIDs/86400.0, metricsNewIDs, now),
		size:  newLimiter(metricsDailySize/86400.0, metricsDailySize, now),
	}
}

func openMetrics(dir string, quota int64) (*metricsStore, error) {
	s := &metricsStore{dir: dir, quota: quota, kinds: map[string]map[string]map[string]metricsFile{metrics.KindSpeed: {}}}
	for kind := range s.kinds {
		if err := s.load(kind); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (r *relay) putMetrics(w http.ResponseWriter, req *http.Request) {
	r.refresh()
	kind, day := req.PathValue("kind"), req.PathValue("day")
	ip := clientIP(req)
	ipKey := bucketKey(ip)
	if r.bans.ip(ip) {
		http.Error(w, errBanned.Error(), http.StatusForbidden)
		return
	}
	if !r.metrics.has(kind) {
		http.Error(w, metrics.ErrUnknownKind.Error(), http.StatusNotFound)
		return
	}
	if !takesDay(day, r.now()) {
		http.Error(w, errBadDay.Error(), http.StatusBadRequest)
		return
	}
	if !r.metricsLimits.ip.allow(ipKey) {
		http.Error(w, "too many documents", http.StatusTooManyRequests)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, metrics.MaxBody))
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		http.Error(w, "document too big", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		http.Error(w, "the body did not arrive", http.StatusRequestTimeout)
		return
	}
	doc, err := metrics.CheckShape(kind, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	mac := metricsMac(doc.ID)
	if !r.metricsLimits.allow(ipKey, len(body), !r.metrics.knows(kind, mac)) {
		http.Error(w, "too much data", http.StatusTooManyRequests)
		return
	}
	err = r.metrics.put(kind, day, metrics.MacDocument{Mac: mac, V: doc.V, OS: doc.OS, Chip: doc.Chip, Rows: doc.Rows})
	if errors.Is(err, errQuota) {
		http.Error(w, "metrics storage is full", http.StatusInsufficientStorage)
		return
	}
	if err != nil {
		r.log.Printf("store metrics: %v", err)
		http.Error(w, "could not store the document", http.StatusInternalServerError)
		return
	}
	r.log.Printf("metrics %s %s %d", kind, day, len(body))
	w.WriteHeader(http.StatusNoContent)
}

func (r *relay) listMetrics(w http.ResponseWriter, req *http.Request) {
	kind := req.PathValue("kind")
	if !r.metrics.has(kind) {
		http.Error(w, metrics.ErrUnknownKind.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(r.metrics.days(kind))
}

func (r *relay) metricsDay(w http.ResponseWriter, req *http.Request) {
	kind, day := req.PathValue("kind"), req.PathValue("day")
	if !r.metrics.has(kind) {
		http.Error(w, metrics.ErrUnknownKind.Error(), http.StatusNotFound)
		return
	}
	names, size := r.metrics.names(kind, day)
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(transferTime(size)))
	w.Header().Set("content-type", "application/json")
	sep := "["
	for _, name := range names {
		raw, err := os.ReadFile(r.metrics.path(kind, day, name))
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				r.log.Printf("read metrics: %v", err)
			}
			continue
		}
		_, _ = io.WriteString(w, sep)
		_, _ = w.Write(raw)
		sep = ","
	}
	if sep == "[" {
		_, _ = io.WriteString(w, sep)
	}
	_, _ = io.WriteString(w, "]\n")
}

func (l *metricsLimits) allow(ipKey string, size int, isNew bool) bool {
	if !l.size.holds(ipKey, float64(size)) || isNew && !l.newID.allow(ipKey) {
		return false
	}
	return l.size.take(ipKey, float64(size))
}

func (l *metricsLimits) all() []*limiter {
	return []*limiter{l.ip, l.newID, l.size}
}

func (s *metricsStore) has(kind string) bool {
	_, ok := s.kinds[kind]
	return ok
}

func (s *metricsStore) knows(kind, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, files := range s.kinds[kind] {
		if _, ok := files[name]; ok {
			return true
		}
	}
	return false
}

func (s *metricsStore) put(kind, day string, doc metrics.MacDocument) error {
	body, err := encodeJSON(doc)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.used - s.kinds[kind][day][doc.Mac].size + onDisk(int64(len(body)))
	if next > s.quota {
		return errQuota
	}
	path := s.path(kind, day, doc.Mac)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := writeFile(filepath.Dir(path), filepath.Base(path), body); err != nil {
		return err
	}
	return s.track(kind, day, doc.Mac)
}

func (s *metricsStore) days(kind string) []metrics.StoredDay {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]metrics.StoredDay, 0, len(s.kinds[kind]))
	for _, day := range slices.Sorted(maps.Keys(s.kinds[kind])) {
		files := s.kinds[kind][day]
		mark := sha256.New()
		for _, name := range slices.Sorted(maps.Keys(files)) {
			fmt.Fprintln(mark, name, files[name].size, files[name].at.UnixNano())
		}
		out = append(out, metrics.StoredDay{Day: day, Mark: hex.EncodeToString(mark.Sum(nil)[:8]), Installs: len(files)})
	}
	return out
}

func (s *metricsStore) names(kind, day string) (names []string, size int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, file := range s.kinds[kind][day] {
		names = append(names, name)
		size += file.size
	}
	slices.Sort(names)
	return names, size
}

func (s *metricsStore) installs(kind string, since string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]struct{}{}
	for day, files := range s.kinds[kind] {
		if day < since {
			continue
		}
		for name := range files {
			seen[name] = struct{}{}
		}
	}
	return len(seen)
}

func (s *metricsStore) sweep(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	last := metricsDayAgo(now, metrics.KeepDays)
	var errs []error
	for kind, days := range s.kinds {
		for day, files := range days {
			if day > last {
				continue
			}
			if err := os.RemoveAll(filepath.Join(s.dir, kind, day)); err != nil {
				errs = append(errs, fmt.Errorf("remove %s %s: %w", kind, day, err))
				continue
			}
			for _, file := range files {
				s.used -= file.size
			}
			delete(days, day)
		}
	}
	return errors.Join(errs...)
}

func (s *metricsStore) load(kind string) error {
	days, err := os.ReadDir(filepath.Join(s.dir, kind))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, d := range days {
		if _, err := time.Parse(metrics.DayFormat, d.Name()); err != nil || !d.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(s.dir, kind, d.Name()))
		if err != nil {
			return err
		}
		for _, f := range files {
			name, ok := strings.CutSuffix(f.Name(), metricsSuffix)
			if !ok {
				continue
			}
			if err := s.track(kind, d.Name(), name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (s *metricsStore) track(kind, day, name string) error {
	info, err := os.Stat(s.path(kind, day, name))
	if err != nil {
		return err
	}
	days := s.kinds[kind]
	if days[day] == nil {
		days[day] = map[string]metricsFile{}
	}
	file := metricsFile{size: onDisk(info.Size()), at: info.ModTime()}
	s.used += file.size - days[day][name].size
	days[day][name] = file
	return nil
}

func (s *metricsStore) path(kind, day, name string) string {
	return filepath.Join(s.dir, kind, day, name+metricsSuffix)
}

func takesDay(day string, now time.Time) bool {
	_, err := time.Parse(metrics.DayFormat, day)
	return err == nil && day <= metricsDayAgo(now, 0) && day >= metricsDayAgo(now, metricsOldest)
}

func metricsDayAgo(now time.Time, days int) string {
	return now.UTC().AddDate(0, 0, -days).Format(metrics.DayFormat)
}

func metricsMac(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func onDisk(size int64) int64 {
	return (size + metricsBlock - 1) / metricsBlock * metricsBlock
}
