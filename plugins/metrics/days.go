package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/metrics"
)

type useDay struct {
	Day  string
	rows map[string][]metrics.Row
}

func loadDays(dir, through string) ([]useDay, error) {
	files, err := readDays(dir, "", through)
	if err != nil {
		return nil, err
	}
	var days []useDay
	for _, file := range files {
		if d := newUseDay(file); len(d.rows[inputs]) > 0 {
			days = append(days, d)
		}
	}
	return days, nil
}

func readDays(dir, first, through string) ([]metrics.DayFile, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var days []metrics.DayFile
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if _, err := time.Parse(metrics.DayFormat, name); err != nil || !ok || name < first || name > through {
			continue
		}
		file, err := metrics.ReadDay(filepath.Join(dir, e.Name()))
		if err != nil || file.Day != name {
			logError("skip the day "+name, errors.Join(err, errOtherDay(file.Day, name)))
			continue
		}
		days = append(days, file)
	}
	slices.SortFunc(days, func(a, b metrics.DayFile) int { return strings.Compare(a.Day, b.Day) })
	return days, nil
}

func errOtherDay(day, name string) error {
	if day == "" || day == name {
		return nil
	}
	return errors.New("the file holds another day")
}

func newUseDay(file metrics.DayFile) useDay {
	d := useDay{Day: file.Day, rows: map[string][]metrics.Row{}}
	for _, r := range file.Rows {
		d.rows[r.Action] = append(d.rows[r.Action], r)
	}
	return d
}

func (d useDay) count(action string) int {
	n := 0
	for _, r := range d.rows[action] {
		n += r.Count
	}
	return n
}

const anyLevel = -1

func merge(days []useDay, action string, level int, version string) metrics.Hist {
	var h metrics.Hist
	for _, d := range days {
		for _, r := range d.rows[action] {
			if (level == anyLevel || r.Level == level) && (version == "" || r.Version == version) {
				h.Add(r.Buckets)
			}
		}
	}
	return h
}

func dayBefore(day string) string {
	t, err := time.Parse(metrics.DayFormat, day)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, -1).Format(metrics.DayFormat)
}
