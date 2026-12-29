package news

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"clubmate/internal/notify"
	"clubmate/pkg/contract"
)

const noticesKey = "notices/inbox"
const noticeLimit = 200

type Notice struct {
	contract.Notification
	ID        string    `json:"id"`
	Workspace string    `json:"workspace"`
	Owner     string    `json:"owner,omitempty"`
	Agent     bool      `json:"agent,omitempty"`
	At        time.Time `json:"ts"`
	Read      bool      `json:"read,omitempty"`
}

type SavedNotice struct {
	Notice
	Readers []string `json:"readers,omitempty"`
}

func (s *Store) recent() []SavedNotice {
	now := s.now()
	end := slices.IndexFunc(s.notices, func(n SavedNotice) bool { return now.Sub(n.At) >= Keep })
	if end < 0 {
		end = len(s.notices)
	}
	return s.notices[:end]
}

// capped keeps the newest notices of each person, so the ones of one person never push out those of another.
func capped(rows []SavedNotice) []SavedNotice {
	kept := map[string]int{}
	return slices.DeleteFunc(rows, func(n SavedNotice) bool {
		kept[n.To]++
		return kept[n.To] > noticeLimit
	})
}

// Notices gives the notices that are for this person.
func (s *Store) Notices(person string) []Notice {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []Notice{}
	for _, n := range s.recent() {
		if !notify.For(n.To, person) {
			continue
		}
		row := n.Notice
		row.Read = slices.Contains(n.Readers, person)
		out = append(out, row)
	}
	return out
}

func (s *Store) Post(ctx context.Context, raw json.RawMessage, at time.Time) (bool, error) {
	var n Notice
	if json.Unmarshal(raw, &n) != nil || n.ID == "" || n.Workspace == "" {
		return false, nil
	}
	if n.At.IsZero() {
		n.At = at
	}
	return s.editNotices(ctx, func(rows []SavedNotice) ([]SavedNotice, bool) {
		if s.now().Sub(n.At) >= Keep || slices.ContainsFunc(rows, func(row SavedNotice) bool { return row.ID == n.ID }) {
			return rows, false
		}
		i := 0
		for i < len(rows) && rows[i].At.After(n.At) {
			i++
		}
		rows = capped(slices.Insert(rows, i, SavedNotice{Notice: n}))
		return rows, slices.ContainsFunc(rows, func(row SavedNotice) bool { return row.ID == n.ID })
	})
}

func (s *Store) Opened(ctx context.Context, person string, ids []string) (bool, error) {
	return s.editNotices(ctx, func(rows []SavedNotice) ([]SavedNotice, bool) {
		changed := false
		for i, n := range rows {
			if notify.For(n.To, person) && slices.Contains(ids, n.ID) && !slices.Contains(n.Readers, person) {
				rows[i].Readers = append(slices.Clone(n.Readers), person)
				changed = true
			}
		}
		return rows, changed
	})
}

func (s *Store) editNotices(ctx context.Context, edit func([]SavedNotice) ([]SavedNotice, bool)) (bool, error) {
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.RLock()
	rows := slices.Clone(s.recent())
	s.mu.RUnlock()
	next, changed := edit(rows)
	if !changed {
		return false, nil
	}
	if err := s.kv.StorageSet(ctx, noticesKey, next); err != nil {
		return false, err
	}
	s.mu.Lock()
	s.notices = next
	s.mu.Unlock()
	return true, nil
}
