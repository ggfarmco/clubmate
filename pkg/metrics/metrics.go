package metrics

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	Version   = 1
	KindSpeed = "speed"
	MaxLevel  = 3
	MaxRows   = 4000
	MaxBody   = 512 << 10
	KeepDays  = 90
	DayFormat = time.DateOnly

	maxCount = 1_000_000_000
	maxName  = 64
)

var (
	ErrUnknownKind = errors.New("unknown kind of data")

	idPattern      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	osPattern      = regexp.MustCompile(`^[0-9]{1,3}$`)
	chipPattern    = regexp.MustCompile(`^(m[0-9]{1,2}|intel|other)$`)
	versionPattern = regexp.MustCompile(`^[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}$`)
	actionPattern  = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z0-9-]+){0,4}$`)
)

type Row struct {
	Version string      `json:"version"`
	Action  string      `json:"action"`
	Level   int         `json:"level"`
	Buckets map[int]int `json:"buckets,omitempty"`
	Count   int         `json:"count,omitempty"`
}

type DayFile struct {
	V    int    `json:"v"`
	Day  string `json:"day"`
	Rows []Row  `json:"rows"`
}

type Document struct {
	V    int    `json:"v"`
	ID   string `json:"id"`
	OS   string `json:"os"`
	Chip string `json:"chip"`
	Rows []Row  `json:"rows"`
}

type MacDocument struct {
	Mac  string `json:"mac"`
	V    int    `json:"v"`
	OS   string `json:"os"`
	Chip string `json:"chip"`
	Rows []Row  `json:"rows"`
}

type StoredDay struct {
	Day      string `json:"day"`
	Mark     string `json:"mark"`
	Installs int    `json:"installs"`
}

func Known(action string) bool {
	_, ok := actions[action]
	return ok
}

func ReleaseVersion(version string) bool {
	return versionPattern.MatchString(version) && version != "0.0.0"
}

func ReadDay(path string) (DayFile, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return DayFile{}, fmt.Errorf("read speed day: %w", err)
	}
	var day DayFile
	if err := json.Unmarshal(body, &day); err != nil {
		return DayFile{}, fmt.Errorf("decode speed day: %w", err)
	}
	if day.V != Version {
		return DayFile{}, fmt.Errorf("speed day has format %d, not %d", day.V, Version)
	}
	if _, err := time.Parse(DayFormat, day.Day); err != nil {
		return DayFile{}, errors.New("speed day has no date")
	}
	if err := CheckRows(day.Rows); err != nil {
		return DayFile{}, fmt.Errorf("speed day: %w", err)
	}
	return day, nil
}

func CheckRows(rows []Row) error {
	for i, row := range rows {
		if err := row.check(); err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
	}
	return nil
}

func NewDocument(id, system, chip string, day DayFile) (doc Document, unknown []string) {
	doc = Document{V: Version, ID: id, OS: system, Chip: chip}
	for _, row := range day.Rows {
		switch {
		case !Known(row.Action):
			unknown = append(unknown, row.Action)
		case ReleaseVersion(row.Version):
			doc.Rows = append(doc.Rows, row)
		}
	}
	slices.Sort(unknown)
	return doc, slices.Compact(unknown)
}

func (d Document) Encode() ([]byte, error) {
	rows := slices.Clone(d.Rows)
	slices.SortStableFunc(rows, func(a, b Row) int {
		if c := strings.Compare(a.Version, b.Version); c != 0 {
			return c
		}
		if c := strings.Compare(a.Action, b.Action); c != 0 {
			return c
		}
		return a.Level - b.Level
	})
	head := d
	head.Rows = []Row{}
	body, err := json.Marshal(head)
	if err != nil {
		return nil, fmt.Errorf("encode document: %w", err)
	}
	body = bytes.TrimSuffix(body, []byte("]}"))
	for i, row := range rows {
		line, err := json.Marshal(row)
		if err != nil {
			return nil, fmt.Errorf("encode row: %w", err)
		}
		if i > 0 {
			body = append(body, ',')
		}
		body = append(append(body, '\n'), line...)
	}
	return append(body, "\n]}"...), nil
}

func CheckShape(kind string, body []byte) (Document, error) {
	if kind != KindSpeed {
		return Document{}, ErrUnknownKind
	}
	var doc Document
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return Document{}, fmt.Errorf("decode document: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Document{}, errors.New("data after the document")
	}
	switch {
	case doc.V != Version:
		return Document{}, errors.New("unknown format")
	case !idPattern.MatchString(doc.ID), !osPattern.MatchString(doc.OS), !chipPattern.MatchString(doc.Chip):
		return Document{}, errors.New("bad id, os or chip")
	case len(doc.Rows) == 0, len(doc.Rows) > MaxRows:
		return Document{}, errors.New("no rows or too many")
	}
	for i, row := range doc.Rows {
		if !ReleaseVersion(row.Version) || len(row.Action) > maxName || !actionPattern.MatchString(row.Action) {
			return Document{}, fmt.Errorf("row %d: bad version or action", i)
		}
	}
	if err := CheckRows(doc.Rows); err != nil {
		return Document{}, err
	}
	return doc, nil
}

func (r Row) MarshalJSON() ([]byte, error) {
	version, err := json.Marshal(r.Version)
	if err != nil {
		return nil, err
	}
	action, err := json.Marshal(r.Action)
	if err != nil {
		return nil, err
	}
	out := fmt.Appendf(nil, `{"version":%s,"action":%s,"level":%d`, version, action, r.Level)
	if len(r.Buckets) == 0 {
		return fmt.Appendf(out, `,"count":%d}`, r.Count), nil
	}
	out = append(out, `,"buckets":{`...)
	keys := make([]int, 0, len(r.Buckets))
	for i := range r.Buckets {
		keys = append(keys, i)
	}
	slices.Sort(keys)
	for i, key := range keys {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(strconv.AppendQuote(out, strconv.Itoa(key)), ':')
		out = strconv.AppendInt(out, int64(r.Buckets[key]), 10)
	}
	return append(out, "}}"...), nil
}

func (r Row) check() error {
	if r.Level < 0 || r.Level > MaxLevel {
		return errors.New("bad level")
	}
	if (len(r.Buckets) == 0) == (r.Count == 0) {
		return errors.New("needs either buckets or a count")
	}
	if r.Count < 0 || r.Count > maxCount {
		return errors.New("bad count")
	}
	for i, n := range r.Buckets {
		if i < 0 || i > MaxBucket || n < 1 || n > maxCount {
			return errors.New("bad bucket")
		}
	}
	return nil
}

//go:embed actions.json
var actionsJSON []byte

var actions = func() map[string]struct{} {
	var names []string
	if err := json.Unmarshal(actionsJSON, &names); err != nil {
		panic(err)
	}
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set
}()

func MacOf(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}
