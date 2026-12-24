package reviews

import (
	"slices"
	"time"

	"clubmate/pkg/contract"
)

const (
	ended state = iota
	kept
	shown
)

const (
	noted sign = iota
	pressed
	opened
	closed
	unlisted
	unlinked
	missed
	ran
	left
	checked
	dropped
)

const (
	keptFor   = 30 * 24 * time.Hour
	orphanFor = 30 * time.Second
)

type state int

type sign int

type standing struct {
	rec     Record
	state   state
	showing int
	program program
	lost    time.Time
}

type program struct {
	running bool
	since   time.Time
}

type happening struct {
	what   sign
	by     string
	noTree bool
	now    time.Time
}

func next(s standing, h happening) state {
	mine := h.by == s.rec.ShownBy && !s.inTool()
	switch h.what {
	case pressed:
		return max(s.state, kept)
	case opened:
		return shown
	case closed:
		if mine {
			return ended
		}
	case unlisted:
		if mine && s.showing == 0 {
			return ended
		}
	case unlinked:
		if mine {
			return min(s.state, kept)
		}
	case missed:
		return min(s.state, kept)
	case ran:
		return kept
	case left:
		if s.inTool() && h.by == s.rec.Terminal && !s.rec.fromEditor() {
			return ended
		}
	case checked:
		if h.noTree || s.state == kept && s.showing == 0 && !s.inTool() && (expired(s.rec.UsedAt, h.now) || s.orphan(h.now)) {
			return ended
		}
	case dropped:
		return ended
	}
	return s.state
}

func (r Record) heldAfter(h happening) Record {
	switch {
	case h.what == opened:
		r.ShownBy, r.WasShown = h.by, true
	case h.what == ran, h.what == missed && h.by == r.ShownBy:
		r.ShownBy = ""
	}
	return r
}

func reconcile(id string, open []contract.EditorReview, known bool) sign {
	switch {
	case slices.ContainsFunc(open, func(r contract.EditorReview) bool { return r.ID == id }):
		return opened
	case known:
		return unlisted
	}
	return noted
}

func (s standing) inTool() bool {
	return s.rec.Terminal != "" && s.state != shown
}

func (r Record) fromEditor() bool {
	return r.WasShown || r.Recipient != "" || r.Sent > 0
}

func (p program) seen(running bool, now time.Time) program {
	if !running && now.Sub(p.since) >= ToolEvery {
		p.running = false
	}
	p.running = p.running || running
	return p
}

func (s standing) orphan(now time.Time) bool {
	alone := s.rec.Opener == "" && s.rec.Card == nil && s.rec.Sent == 0
	return alone && !s.lost.IsZero() && now.Sub(s.lost) >= orphanFor
}

func expired(at, now time.Time) bool {
	return now.Sub(at) > keptFor
}
