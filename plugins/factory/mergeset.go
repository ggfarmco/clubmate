package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	minMergeAfter = time.Minute
	maxMergeAfter = 30 * 24 * time.Hour
)

var (
	errUserOnlyMerge = errors.New("only the user can change the merge settings: propose them with factory_board_write")
	errNoFinalGate   = errors.New("invalid_params: this board has no final gate")
	errMergeDecider  = errors.New("invalid_params: the user does not decide at the final gate of this board, so nobody can decide instead")
	errMergeTo       = errors.New("invalid_params: to is model:…, agent:… or empty for nobody")
	errMergeAfter    = errors.New("invalid_params: after is from 60 seconds to 30 days")
	errEndsWord      = errors.New("invalid_params: ends is land or pr")
	errMergeStale    = errors.New("the merge settings changed: read them again")
)

type mergeSettings struct {
	After int64      `json:"after"`
	To    Address    `json:"to"`
	Risk  []RiskRule `json:"risk"`
	Ends  string     `json:"-"`
}

type mergeSetArgs struct {
	Board string `json:"board"`
	mergeSettings
	Ends        *string    `json:"ends,omitempty"`
	ExpectAfter int64      `json:"expectAfter,omitempty"`
	ExpectTo    *Address   `json:"expectTo,omitempty"`
	ExpectRisk  []RiskRule `json:"expectRisk,omitempty"`
	ExpectEnds  *string    `json:"expectEnds,omitempty"`
}

func mergeSetCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args mergeSetArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyMerge
	}
	next := args.clean()
	if err := next.check(); err != nil {
		return nil, err
	}
	ends, err := readEnds(args.Ends)
	if err != nil {
		return nil, err
	}
	expectEnds, err := readEnds(args.ExpectEnds)
	if err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	b, ok := a.store.board(ws, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if next.To != "" && next.To != mergeOf(b).To {
		if err := a.checkFiller(ctx, ws, b.Repo, next.To); err != nil {
			return nil, err
		}
	}
	b, err = a.store.mutateBoard(ctx, ws, args.Board, a.editorOf(cmd), func(b *Board) error {
		s, ok := finalStep(*b)
		switch {
		case !ok:
			return errNoFinalGate
		case next.To != "" && !isUserAddress(s.Gate.Decider):
			return errMergeDecider
		case args.ExpectTo != nil && !args.expected(b.Ends).equal(mergeOf(*b)):
			return errMergeStale
		case args.ExpectEnds != nil && expectEnds != b.Ends:
			return errMergeStale
		}
		next := next
		next.Ends = b.Ends
		if args.Ends != nil {
			next.Ends, b.EndsProposed = ends, nil
		}
		next.set(b)
		if b.Pending != nil {
			next.set(b.Pending)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.pokeSettle(ws)
	return b, nil
}

func readEnds(s *string) (string, error) {
	switch {
	case s == nil || *s == endsLand || *s == "":
		return "", nil
	case *s == endsPR:
		return endsPR, nil
	}
	return "", errEndsWord
}

func endsWord(ends string) string {
	return cmp.Or(ends, endsLand)
}

func (args mergeSetArgs) expected(ends string) mergeSettings {
	return mergeSettings{After: args.ExpectAfter, To: *args.ExpectTo, Risk: args.ExpectRisk, Ends: ends}.clean()
}

func (args *mergeSetArgs) expect(m mergeSettings) {
	ends := endsWord(m.Ends)
	args.ExpectAfter, args.ExpectTo, args.ExpectRisk, args.ExpectEnds = m.After, &m.To, m.Risk, &ends
}

func mergeOf(b Board) mergeSettings {
	m := mergeSettings{Risk: slices.Clone(b.Risk), Ends: b.Ends}
	if s, ok := finalStep(b); ok && s.Gate.Fallback != nil {
		m.After, m.To = int64(s.Gate.Fallback.After/time.Second), s.Gate.Fallback.To
	}
	return m
}

func (m mergeSettings) clean() mergeSettings {
	m.To, m.Risk = Address(strings.TrimSpace(string(m.To))), cleanRisk(m.Risk)
	if m.To == "" {
		m.After = 0
	}
	return m
}

func (m mergeSettings) equal(o mergeSettings) bool {
	return m.After == o.After && m.To == o.To && m.Ends == o.Ends && slices.Equal(m.Risk, o.Risk)
}

func (m mergeSettings) check() error {
	if m.To != "" {
		kind, _, err := ParseAddress(string(m.To))
		if err != nil || kind != addrModel && kind != addrAgent {
			return errMergeTo
		}
		if m.After < int64(minMergeAfter/time.Second) || m.After > int64(maxMergeAfter/time.Second) {
			return errMergeAfter
		}
	}
	return checkRisk(m.Risk)
}

func (m mergeSettings) set(b *Board) {
	b.Risk, b.Ends = slices.Clone(m.Risk), m.Ends
	s, ok := finalStep(*b)
	if !ok || !isUserAddress(s.Gate.Decider) {
		return
	}
	i := slices.IndexFunc(b.Steps, func(o Step) bool { return o.ID == s.ID })
	gate := s.Gate.clone()
	gate.Fallback = nil
	if m.To != "" {
		gate.Fallback = &Fallback{After: time.Duration(m.After) * time.Second, To: m.To}
	}
	b.Steps[i].Gate = gate
}
