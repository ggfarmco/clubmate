package dossier

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

const (
	FileNew     = "new"
	FileDeleted = "deleted"
	FileRenamed = "renamed"

	maxFileRows = 500
)

var errFilesRead = errors.New("the list of changed files could not be read")

// FileRow is one file of a change. The name of a renamed file is the new one.
type FileRow struct {
	Path    string `json:"path"`
	Old     string `json:"old,omitempty"`
	Status  string `json:"status,omitempty"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
	Binary  bool   `json:"binary,omitempty"`
}

// Span is the change of a landing: the commits from Back commits before Commit up to it.
type Span struct {
	Commit string `json:"commit"`
	Back   int    `json:"back"`
}

// FileList is the files of a change with their counts. Rest is how many files the rows leave out.
type FileList struct {
	Span
	Files   int       `json:"files"`
	Added   int       `json:"added"`
	Removed int       `json:"removed"`
	Rows    []FileRow `json:"rows,omitempty"`
	Rest    int       `json:"rest,omitempty"`
}

func (l FileList) clone() FileList {
	l.Rows = slices.Clone(l.Rows)
	return l
}

func (l FileList) Find(path string) (FileRow, bool) {
	i := slices.IndexFunc(l.Rows, func(r FileRow) bool { return r.Path == path })
	if i < 0 {
		return FileRow{}, false
	}
	return l.Rows[i], true
}

// capped keeps the record of a large change small. The counts stay those of all files.
func (l FileList) capped() FileList {
	if n := len(l.Rows); n > maxFileRows {
		l.Rest += n - maxFileRows
		l.Rows = l.Rows[:maxFileRows]
	}
	return l
}

// fileFields are the fields that git separates with a zero byte.
type fileFields []string

func (f *fileFields) next() (string, bool) {
	if len(*f) == 0 {
		return "", false
	}
	out := (*f)[0]
	*f = (*f)[1:]
	return out, true
}

// ParseFiles reads the output of git diff --raw --numstat -z: the kind of each change first, then its counts.
func ParseFiles(raw []byte) (FileList, error) {
	var out FileList
	fields := fileFields(strings.Split(string(raw), "\x00"))
	status := map[string]string{}
	for {
		head, ok := fields.next()
		if !ok || head == "" {
			return out, nil
		}
		if strings.HasPrefix(head, ":") {
			path, kind, ok := fields.kind(head)
			if !ok {
				return FileList{}, errFilesRead
			}
			status[path] = kind
			continue
		}
		row, ok := fields.counts(head)
		if !ok {
			return FileList{}, errFilesRead
		}
		if row.Status = status[row.Path]; row.Status != FileRenamed {
			row.Old = ""
		}
		out.Files++
		out.Added += row.Added
		out.Removed += row.Removed
		out.Rows = append(out.Rows, row)
	}
}

// kind reads one line of --raw with its paths. The path of a renamed file is the new one.
func (f *fileFields) kind(head string) (path, kind string, ok bool) {
	cols := strings.Fields(head)
	path, ok = f.next()
	if len(cols) != 5 || !ok {
		return "", "", false
	}
	switch cols[4][0] {
	case 'A':
		kind = FileNew
	case 'D':
		kind = FileDeleted
	case 'R':
		kind = FileRenamed
		path, ok = f.next()
	case 'C':
		kind = FileNew
		path, ok = f.next()
	}
	return path, kind, ok
}

// counts reads one line of --numstat. A renamed file has an empty path there, and its two paths follow.
func (f *fileFields) counts(head string) (FileRow, bool) {
	cols := strings.SplitN(head, "\t", 3)
	if len(cols) != 3 {
		return FileRow{}, false
	}
	row, ok := FileRow{Path: cols[2], Binary: cols[0] == "-"}, true
	if row.Path == "" {
		row.Old, _ = f.next()
		row.Path, ok = f.next()
	}
	row.Added, _ = strconv.Atoi(cols[0])
	row.Removed, _ = strconv.Atoi(cols[1])
	return row, ok
}
