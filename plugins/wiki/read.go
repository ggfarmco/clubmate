package main

import (
	"context"
	"errors"
	"time"
)

const (
	newCount      = 5
	readKeyPrefix = "read/"
)

var errReadState = errors.New("the read marks cannot be read")

type readState struct {
	Since  time.Time            `json:"since"`
	Opened map[string]time.Time `json:"opened"`
}

func readKey(workspaceID string) string {
	return readKeyPrefix + workspaceID
}

func (w *wiki) readState(ctx context.Context, workspaceID string) readState {
	w.mu.Lock()
	cached := w.read[workspaceID]
	w.mu.Unlock()
	if cached != nil {
		return *cached
	}
	var st readState
	ok, err := w.h.StorageGet(ctx, readKey(workspaceID), &st)
	if err != nil {
		logError("read state "+workspaceID, err)
		return readState{Since: w.now().UTC(), Opened: map[string]time.Time{}}
	}
	if !ok || st.Since.IsZero() {
		st.Since = w.now().UTC()
		logError("save read state "+workspaceID, w.h.StorageSet(ctx, readKey(workspaceID), st))
	}
	if st.Opened == nil {
		st.Opened = map[string]time.Time{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.read[workspaceID] == nil {
		w.read[workspaceID] = &st
	}
	return *w.read[workspaceID]
}

func (w *wiki) markOpened(ctx context.Context, workspaceID string, row recentRow, all []recentRow) error {
	w.readState(ctx, workspaceID)
	w.mu.Lock()
	read := w.read[workspaceID]
	if read == nil {
		w.mu.Unlock()
		return errReadState
	}
	if !row.Page.Updated.After(read.Opened[row.id()]) {
		w.mu.Unlock()
		return nil
	}
	opened := map[string]time.Time{}
	for _, r := range all {
		if t, ok := read.Opened[r.id()]; ok {
			opened[r.id()] = t
		}
	}
	opened[row.id()] = row.Page.Updated
	st := readState{Since: read.Since, Opened: opened}
	w.read[workspaceID] = &st
	w.mu.Unlock()
	return w.h.StorageSet(ctx, readKey(workspaceID), st)
}

func newToYou(all []recentRow, st readState) []recentRow {
	var out []recentRow
	for _, r := range all {
		if len(out) == newCount {
			break
		}
		if isNew(r, st) {
			out = append(out, r)
		}
	}
	return out
}

func isNew(r recentRow, st readState) bool {
	if r.Page.Shadow || r.Page.Report || r.Page.By == userName || r.Page.Updated.IsZero() {
		return false
	}
	seen, ok := st.Opened[r.id()]
	if !ok {
		seen = st.Since
	}
	return r.Page.Updated.After(seen)
}
