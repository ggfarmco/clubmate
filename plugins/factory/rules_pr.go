package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	endsLand = "land"
	endsPR   = "pr"

	stuckConflict = "conflict"
	stuckChecks   = "checks"
	stuckChanges  = "changes"

	undoMainline = "mainline"
	undoRange    = "range"
	undoCommit   = "commit"
	undoNone     = "none"

	readSoon      = 5 * time.Minute
	readSlow      = time.Hour
	readKept      = time.Hour
	quietPR       = 24 * time.Hour
	maxHostPause  = 30 * time.Minute
	minBasePause  = 30 * time.Second
	maxBasePause  = 5 * time.Minute
	readOnOpenAge = time.Minute
)

var plainRef = regexp.MustCompile(`^[A-Za-z0-9._/+@#-]+$`)

type commitKey struct {
	Hash    string
	Author  string
	Email   string
	At      string
	Subject string
}

type mergeShape struct {
	Commit  string
	Parents int
	Own     []commitKey
	Top     []commitKey
	Fresh   int
}

type cardEnd struct {
	Ends    string
	Repo    string
	Account string
	Base    string
	Lost    string
}

type prStep struct {
	State  string
	Asked  bool
	Closed bool
	Done   bool
}

func (e cardEnd) mark() string {
	parts := []string{endsWord(e.Ends), e.Repo, e.Account, e.Base}
	if e.Lost != "" {
		parts = append(parts, e.Lost)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:6])
}

// endsOf says how a card ends. One that lands in the shared branch of its epic never opens a pull request: Accept and land opens the one of the epic.
func endsOf(b Board, c Card) string {
	if c.landsShared() {
		return ""
	}
	if prIsOpen(c.PR) || b.Ends == endsPR {
		return endsPR
	}
	return ""
}

func prIsOpen(p *PullRequest) bool {
	return p != nil && p.State == prOpen
}

func prBase(b Board, c Card) string {
	if prIsOpen(c.PR) && c.PR.Base != "" {
		return c.PR.Base
	}
	return landsIn(c, b)
}

func diffBase(b Board, c Card) string {
	if endsOf(b, c) != endsPR {
		return landsIn(c, b)
	}
	return remoteOrigin + "/" + prBase(b, c)
}

func (p PullRequest) stuck() []string {
	var out []string
	if p.State != prOpen {
		return nil
	}
	if p.Conflict {
		out = append(out, stuckConflict)
	}
	if p.Checks == checksFailed {
		out = append(out, stuckChecks)
	}
	if p.Review == reviewChanges && (p.ChangesAt.IsZero() || p.ChangesAt.After(p.PushedAt)) {
		out = append(out, stuckChanges)
	}
	return out
}

func (p PullRequest) remarks() []forgeSaid {
	if p.State != prOpen || slices.Contains(p.stuck(), stuckChanges) {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(p.Said), func(s forgeSaid) bool { return !s.At.After(p.PushedAt) })
}

func (p PullRequest) newProblem() bool {
	return p.Head != "" && p.Notified != p.Head && len(p.stuck()) > 0
}

func nextPR(c Card, was, read string) prStep {
	asked := c.Landing != nil && c.Landing.Go && c.Landing.Ends == endsPR
	out := prStep{State: c.State, Asked: asked && c.Landing.Asked}
	switch {
	case read == prMerged:
		out.Done = true
	case read == prClosed && was == prOpen && (c.State == statePullRequest || asked && !final(c)):
		out.State, out.Closed = statePRClosed, true
		out.Asked = c.State == statePullRequest
	case read == prOpen && c.State == statePRClosed:
		out.State = statePullRequest
		if asked && !c.Landing.Asked {
			out.State = stateQueued
		}
	}
	return out
}

func (p PullRequest) watched(c Card, revert bool) bool {
	switch p.State {
	case prOpen:
		return true
	case prClosed:
		return !revert && !final(c)
	}
	return false
}

func (p PullRequest) readEvery(c Card, revert bool, now time.Time) time.Duration {
	if (revert || final(c)) && now.Sub(p.ChangedAt) >= quietPR {
		return readSlow
	}
	return readSoon
}

func (p PullRequest) with(read forgePR, now time.Time) PullRequest {
	next := p
	if read.State != prOpen && p.State == prOpen && p.BaseTip != "" {
		read.BaseTip = p.BaseTip
	}
	next.forgePR, next.ReadAt, next.Unread = read, now, nil
	switch {
	case read.State == prOpen:
		next.EndedAt = time.Time{}
	case next.EndedAt.IsZero():
		next.EndedAt = now
	}
	if next.Review == reviewChanges && next.ChangesAt.IsZero() {
		next.ChangesAt = now
		if p.Review == reviewChanges && !p.ChangesAt.IsZero() {
			next.ChangesAt = p.ChangesAt
		}
	}
	if !sameForge(p.forgePR, next.forgePR) {
		next.ChangedAt = now
	}
	return next
}

func sameForge(x, y forgePR) bool {
	a, _ := json.Marshal(x)
	b, _ := json.Marshal(y)
	return string(a) == string(b)
}

func undoOf(m mergeShape) Undo {
	n := len(m.Own)
	same := func(x, y commitKey) bool {
		x.Hash, y.Hash = "", ""
		return x == y
	}
	switch {
	case m.Commit == "" || m.Parents == 0:
		return Undo{Kind: undoNone}
	case m.Parents > 1:
		return Undo{Kind: undoMainline, Commit: m.Commit}
	case n > 0 && slices.EqualFunc(m.Own, m.Top, same):
		if m.Fresh != n {
			return Undo{Kind: undoNone}
		}
		return Undo{Kind: undoRange, Commit: m.Commit, Count: n}
	case n > 0 && len(m.Top) > 0 && !slices.ContainsFunc(m.Own, func(k commitKey) bool { return same(k, m.Top[0]) }):
		return Undo{Kind: undoCommit, Commit: m.Commit}
	}
	return Undo{Kind: undoNone}
}

func mayDrop(p PullRequest, tipInHead, dirty bool) bool {
	return p.State == prMerged && p.Head != "" && tipInHead && !dirty
}

func doublePause(old, first, most time.Duration) time.Duration {
	return min(max(old*2, first), most)
}

func mustAct(kind string) bool {
	return slices.Contains([]string{failNoCLI, failSignedOut, failNoAccess, failAccount}, kind)
}

func originRef(base string) string {
	ref := remoteOrigin + "/" + base
	if plainRef.MatchString(ref) {
		return ref
	}
	return "'" + strings.ReplaceAll(ref, "'", `'\''`) + "'"
}

func passing(kind string) bool {
	return slices.Contains([]string{failOffline, failLimit, failSlow}, kind)
}

func (f PRFail) same(o PRFail) bool {
	return f.Kind == o.Kind && f.Host == o.Host && mustAct(f.Kind)
}

func ownPR(c *Card, revert bool) **PullRequest {
	if revert {
		return &c.RevertPR
	}
	return &c.PR
}
