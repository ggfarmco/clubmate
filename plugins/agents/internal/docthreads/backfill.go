package docthreads

import (
	"context"
	"fmt"
)

// backfillKey stands when the whole pass is over. Without it the next start begins again.
const backfillKey = "docthreads-backfill"

// backfill reads the logs of the sessions once, to find who showed each document before this module kept it. It reads one log at a time.
func (s *Service) backfill(ctx context.Context) error {
	var done bool
	if _, err := s.ports.Store.StorageGet(ctx, backfillKey, &done); err != nil || done {
		return err
	}
	journals, err := s.ports.Journals.List()
	if err != nil {
		return err
	}
	for _, journal := range journals {
		if s.quits() {
			return nil
		}
		var kept error
		err := s.ports.Journals.Shown(journal, func(d Shown) {
			if kept == nil {
				kept = s.Shown(ctx, d)
			}
		})
		if kept != nil {
			return kept
		}
		if err != nil {
			s.ports.Log(fmt.Sprintf("read who showed a document in %s", journal), err)
		}
	}
	return s.ports.Store.StorageSet(ctx, backfillKey, true)
}
