package main

import (
	"slices"
	"time"
)

const (
	gotReplied = "replied"
	gotFailed  = "failed"
	gotHanded  = "handed"

	movedByHandRun = "moved-by-hand"
	postTwice      = 10 * time.Second
	commentChars   = 12000
)

type delivery struct {
	Post     string      `json:"post"`
	Card     string      `json:"card"`
	Step     string      `json:"step"`
	Request  string      `json:"request,omitempty"`
	To       []recipient `json:"to,omitempty"`
	Included string      `json:"included,omitempty"`
	Pointed  string      `json:"pointed,omitempty"`
	At       time.Time   `json:"at"`
}

type recipient struct {
	Run     string    `json:"run"`
	Agent   Address   `json:"agent"`
	Outcome string    `json:"outcome,omitempty"`
	Got     bool      `json:"got,omitempty"`
	Why     string    `json:"why,omitempty"`
	At      time.Time `json:"at"`
}

func (d delivery) clone() delivery {
	d.To = slices.Clone(d.To)
	return d
}

func (d *delivery) to(run string) *recipient {
	if i := slices.IndexFunc(d.To, func(r recipient) bool { return r.Run == run }); i >= 0 {
		return &d.To[i]
	}
	return nil
}

// waiting are the runs that did not get the post yet: a repeat of a post that was cut asks only them.
func (d delivery) waiting() []wakeTarget {
	var out []wakeTarget
	for _, r := range d.To {
		if r.Outcome == "" {
			out = append(out, wakeTarget{agent: r.Agent, run: r.Run})
		}
	}
	return out
}

func (d *delivery) ask(t wakeTarget, now time.Time) {
	r := recipient{Run: t.run, Agent: t.agent, At: now}
	if old := d.to(t.run); old != nil {
		r.Got = old.Got
		*old = r
		return
	}
	d.To = append(d.To, r)
}

func (d *delivery) settle(run, outcome, why string, got bool, now time.Time) {
	r := d.to(run)
	switch {
	case r == nil, r.Outcome == gotReplied && outcome != gotReplied:
	case outcome == "" && !r.Got && !got:
		d.To = slices.DeleteFunc(d.To, func(r recipient) bool { return r.Run == run })
	default:
		if outcome == "" {
			outcome = gotHanded
		}
		r.Outcome, r.Why, r.Got, r.At = outcome, why, r.Got || got, now
	}
}

func (d delivery) got() bool {
	return slices.ContainsFunc(d.To, func(r recipient) bool { return r.Got })
}

func (d delivery) unread() bool {
	return !d.got() && d.Included == "" && d.Pointed == ""
}

func (d delivery) replied() bool {
	return slices.ContainsFunc(d.To, func(r recipient) bool { return r.Outcome == gotReplied })
}

func (d delivery) open(waits func(run string) bool) bool {
	return slices.ContainsFunc(d.To, func(r recipient) bool { return r.Outcome == "" && waits(r.Run) })
}

func (d delivery) waitsSince(newest time.Time) bool {
	return slices.ContainsFunc(d.To, func(r recipient) bool {
		asked := d.At
		if r.Outcome == "" {
			asked = r.At
		}
		answered := slices.ContainsFunc(d.To, func(o recipient) bool { return o.Outcome == gotReplied && o.At.After(asked) })
		return (r.Outcome == "" || r.Outcome == gotHanded) && !asked.Before(newest) && !answered
	})
}

func replyWord(asked []delivery) (time.Time, string) {
	var newest, at time.Time
	reply := ""
	for _, d := range asked {
		if d.At.After(newest) {
			newest = d.At
		}
		for _, to := range d.To {
			if word := replyWords[to.Outcome]; word != "" && to.At.After(at) {
				at, reply = to.At, word
			}
		}
	}
	if slices.ContainsFunc(asked, func(d delivery) bool { return d.waitsSince(newest) }) {
		reply = ""
	}
	return at, reply
}

func timerGoesOn(r Request, deliveries map[string]delivery, waits func(post, run string) bool) bool {
	for _, post := range r.WaitsOn {
		d := deliveries[post]
		if !d.replied() || d.open(func(run string) bool { return waits(post, run) }) {
			return false
		}
	}
	return true
}

type comments struct {
	In   []Entry
	Left []Entry
}

func unreadPosts(entries []Entry, have map[string]delivery, limit int) comments {
	var out comments
	for _, e := range slices.Backward(entries) {
		d, known := have[e.ID]
		if !known || !d.unread() || e.Kind != entryPost || !isUserAddress(e.By) {
			continue
		}
		if size := len([]rune(entryLine(e))); size <= limit {
			limit -= size
			out.In = append(out.In, e)
			continue
		}
		out.Left = append(out.Left, e)
	}
	slices.Reverse(out.In)
	slices.Reverse(out.Left)
	return out
}

func (c comments) without(entries []Entry) []Entry {
	return slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool {
		same := func(x Entry) bool { return x.ID == e.ID }
		return slices.ContainsFunc(c.In, same) || slices.ContainsFunc(c.Left, same)
	})
}
