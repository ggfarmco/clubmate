package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

const (
	maxRiskRules = 50
	maxRiskLabel = 40
	maxRiskPath  = 300

	holdNone    = ""
	holdLabel   = "label"
	holdReading = "reading"
	holdUnread  = "unread"
	holdPR      = "pr"
)

type RiskRule struct {
	Path  string `json:"path,omitempty"`
	Label string `json:"label"`
}

type RiskMark struct {
	Label string `json:"label"`
	Path  string `json:"path,omitempty"`
}

type CardRisk struct {
	Tip   string     `json:"tip,omitempty"`
	Rules string     `json:"rules,omitempty"`
	Marks []RiskMark `json:"marks,omitempty"`
	Err   string     `json:"err,omitempty"`
	At    time.Time  `json:"at,omitzero"`
}

type hold struct {
	Kind  string
	Marks []RiskMark
	Err   string
}

func holdOf(b Board, c Card) hold {
	if endsOf(b, c) == endsPR {
		return hold{Kind: holdPR}
	}
	if len(b.Risk) == 0 || c.landsShared() {
		return hold{}
	}
	scanned := c.Risk != nil && c.Risk.Rules == rulesHash(b.Risk)
	var marks []RiskMark
	if scanned {
		marks = slices.Clone(c.Risk.Marks)
	}
	marks = withConditions(b.Risk, marks, c.Conditions)
	switch {
	case len(marks) > 0:
		return hold{Kind: holdLabel, Marks: marks}
	case !scanned:
		return hold{Kind: holdReading}
	case c.Risk.Err != "":
		return hold{Kind: holdUnread, Err: c.Risk.Err}
	}
	return hold{}
}

func riskMarks(rules []RiskRule, files []string) []RiskMark {
	var out []RiskMark
	for _, r := range rules {
		if r.Path == "" || hasMark(out, r.Label) {
			continue
		}
		if i := slices.IndexFunc(files, func(f string) bool { return riskMatch(r.Path, f) }); i >= 0 {
			out = append(out, RiskMark{Label: r.Label, Path: files[i]})
		}
	}
	return out
}

func withConditions(rules []RiskRule, marks []RiskMark, conditions []string) []RiskMark {
	for _, r := range rules {
		if !hasMark(marks, r.Label) && slices.ContainsFunc(conditions, func(c string) bool { return strings.EqualFold(c, r.Label) }) {
			marks = append(marks, RiskMark{Label: r.Label})
		}
	}
	return marks
}

func keepLabels(rules []RiskRule, old, next []string) []string {
	next = slices.Clone(next)
	for _, m := range withConditions(rules, nil, old) {
		if !slices.ContainsFunc(next, func(c string) bool { return strings.EqualFold(c, m.Label) }) {
			next = append(next, m.Label)
		}
	}
	return next
}

func riskLabels(rules []RiskRule) []string {
	var out []string
	for _, r := range rules {
		if !slices.ContainsFunc(out, func(l string) bool { return strings.EqualFold(l, r.Label) }) {
			out = append(out, r.Label)
		}
	}
	return out
}

func riskMatch(pattern, file string) bool {
	pattern, file = strings.ToLower(pattern), strings.ToLower(file)
	below := strings.HasSuffix(pattern, "/")
	segs := strings.Split(file, "/")
	at := make([]bool, len(segs)+1)
	at[0] = true
	for _, p := range strings.Split(strings.TrimSuffix(pattern, "/"), "/") {
		next := make([]bool, len(at))
		for i := range at {
			if p == "**" {
				next[i] = at[i] || i > 0 && next[i-1]
				continue
			}
			if i > 0 && at[i-1] {
				next[i], _ = path.Match(p, segs[i-1])
			}
		}
		at = next
	}
	return slices.Contains(at[:len(segs)], true) || !below && at[len(segs)]
}

func rulesHash(rules []RiskRule) string {
	if len(rules) == 0 {
		return ""
	}
	raw, _ := json.Marshal(rules)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func cleanRisk(rules []RiskRule) []RiskRule {
	var out []RiskRule
	for _, r := range rules {
		out = append(out, RiskRule{Path: strings.TrimSpace(r.Path), Label: strings.TrimSpace(r.Label)})
	}
	return out
}

func checkRisk(rules []RiskRule) error {
	if len(rules) > maxRiskRules {
		return fmt.Errorf("invalid_params: risk has at most %d rules", maxRiskRules)
	}
	for _, r := range rules {
		if n := len([]rune(r.Label)); n < 1 || n > maxRiskLabel || strings.ContainsAny(r.Label, "\n\r") {
			return fmt.Errorf("invalid_params: risk: a label has 1 to %d characters on one line: %q", maxRiskLabel, r.Label)
		}
		if err := checkRiskPath(r.Path); err != nil {
			return err
		}
	}
	return nil
}

func checkRiskPath(p string) error {
	if p == "" {
		return nil
	}
	if len(p) > maxRiskPath {
		return fmt.Errorf("invalid_params: risk: a path has at most %d characters", maxRiskPath)
	}
	for _, seg := range strings.Split(strings.TrimSuffix(p, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid_params: risk: %q must be a path inside the repo, such as plugins/secrets/", p)
		}
		if _, err := path.Match(seg, ""); err != nil {
			return fmt.Errorf("invalid_params: risk: %q is not a valid pattern", p)
		}
	}
	return nil
}

func hasMark(marks []RiskMark, label string) bool {
	return slices.ContainsFunc(marks, func(m RiskMark) bool { return strings.EqualFold(m.Label, label) })
}

// giveConditions hands on what an agent said about this card: of a part to its card, of a card in a shared branch its risk labels to Accept and land, which asks the user for all of them. It runs before the landing is stored, so a failure loses no label.
func (s *store) giveConditions(ctx context.Context, ws, id string) error {
	from, ok := s.card(ws, id)
	if !ok || from.State == stateDone {
		return nil
	}
	to, with := s.labelsTo(ws, from)
	if to == "" {
		return nil
	}
	_, err := s.mutateCard(ctx, ws, to, func(c *Card) error {
		next := with(*c)
		if len(next) == len(c.Conditions) {
			return errNoChange
		}
		c.Conditions = next
		return nil
	})
	return ignoreNoChange(err)
}
