package editorbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"clubmate/pkg/contract"
)

var errBadRoots = errors.New("roots must be absolute paths")

type present struct {
	open contract.EditorLinkOpen
}

func (p *present) apply(method string, params json.RawMessage) error {
	switch method {
	case contract.EditorRoots:
		var changed struct {
			Roots []string `json:"roots"`
		}
		if err := json.Unmarshal(params, &changed); err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		if err := checkRoots(changed.Roots); err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		p.open.Roots = changed.Roots
	case contract.EditorActiveFile:
		var active contract.EditorActive
		if err := json.Unmarshal(params, &active); err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		p.open.Active = active
	case contract.EditorReviewState:
		var r contract.EditorReview
		if err := json.Unmarshal(params, &r); err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		p.review(r)
	}
	return nil
}

func (p *present) review(r contract.EditorReview) {
	others := slices.DeleteFunc(slices.Clone(p.open.Reviews), func(o contract.EditorReview) bool { return o.ID == r.ID })
	if r.State != contract.EditorReviewClosed && p.open.Reviews != nil {
		others = append(others, r)
	}
	p.open.Reviews = others
}

func reported(method string) bool {
	return method == contract.EditorRoots || method == contract.EditorActiveFile || method == contract.EditorReviewState
}

func checkRoots(roots []string) error {
	if slices.ContainsFunc(roots, func(root string) bool { return !filepath.IsAbs(root) }) {
		return errBadRoots
	}
	return nil
}
