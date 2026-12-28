package reviews

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var errImport = errors.New("reviews-import: only the Neovim plugin hands over reviews")

func (s *Service) Import(ctx context.Context, in Import) error {
	if forAgent(in.Who) || in.Who.Via != "editor-nvim" {
		return errImport
	}
	past := map[string]people{}
	sends := map[string]sendRecord{}
	for key, raw := range in.Reviews {
		var err error
		if id, ok := strings.CutPrefix(key, recordPrefix); ok {
			var p people
			err = json.Unmarshal(raw, &p)
			past[id] = p
		} else if strings.HasPrefix(key, sendStorePrefix) {
			var rec sendRecord
			err = json.Unmarshal(raw, &rec)
			sends[key] = rec
		}
		if err != nil {
			return fmt.Errorf("reviews-import %s: %w", key, err)
		}
	}
	for id, p := range past {
		if p.At.IsZero() {
			p.At = s.records.now()
		}
		if expired(p.At, s.records.now()) {
			continue
		}
		if err := s.records.leave(ctx, id, p); err != nil {
			return err
		}
	}
	for key, rec := range sends {
		var known sendRecord
		if ok, err := s.ports.Host.StorageGet(ctx, key, &known); err != nil || ok {
			if err != nil {
				return err
			}
			continue
		}
		if err := s.ports.Host.StorageSet(ctx, key, rec); err != nil {
			return err
		}
	}
	return nil
}
