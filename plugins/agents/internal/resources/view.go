package resources

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/agents/internal/hostload"
)

const (
	lineFormat  = "%s · %d of %d in use · CPU %.0f %%"
	lineWaiting = " · %d waiting"
	waitWords   = "waits for %s slot"
)

type WaitView struct {
	Kind    string        `json:"kind"`
	Place   int           `json:"place"`
	Of      int           `json:"of"`
	Why     string        `json:"why,omitempty"`
	Words   string        `json:"words"`
	Since   time.Time     `json:"since"`
	Calls   []string      `json:"-"`
	Held    *HeldView     `json:"-"`
	MaxWait time.Duration `json:"-"`
}

type HeldView struct {
	Session   string
	Workspace string
	Title     string
	Command   string
	Since     time.Time
}

type HoldView struct {
	Kind  string    `json:"kind"`
	Since time.Time `json:"since"`
}

type View struct {
	Enabled   bool       `json:"enabled"`
	MaxWait   Seconds    `json:"maxWait"`
	CPU       float64    `json:"cpu"`
	MemFreeGB float64    `json:"memFreeGB"`
	Booted    []string   `json:"booted"`
	Paused    *PauseView `json:"paused,omitempty"`
	Kinds     []KindView `json:"kinds"`
}

type PauseView struct {
	Label string    `json:"label"`
	PID   int       `json:"pid"`
	Since time.Time `json:"since"`
}

type KindView struct {
	Kind
	InUse   int          `json:"inUse"`
	Line    string       `json:"line"`
	Holders []HolderView `json:"holders"`
	Waiters []WaiterView `json:"waiters"`
}

type HolderView struct {
	ID      string    `json:"id"`
	Session string    `json:"session,omitempty"`
	Title   string    `json:"title"`
	Command string    `json:"command,omitempty"`
	PID     int       `json:"pid,omitempty"`
	Since   time.Time `json:"since"`
}

type WaiterView struct {
	Request string    `json:"request"`
	Session string    `json:"session,omitempty"`
	Title   string    `json:"title"`
	Command string    `json:"command,omitempty"`
	Place   int       `json:"place"`
	Why     string    `json:"why,omitempty"`
	Since   time.Time `json:"since"`
}

func (b *Board) View(session string) (*WaitView, *HoldView) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.cfg.Enabled {
		return nil, nil
	}
	var wait *WaitView
	for _, w := range b.st.Waiters {
		if w.Session != session {
			continue
		}
		if wait == nil {
			place, of := b.placeLocked(w.ID)
			wait = &WaitView{Kind: w.Kind, Place: place, Of: of, Why: w.Why, Words: fmt.Sprintf(waitWords, w.Kind), Since: w.Since, MaxWait: b.maxWaitLocked(), Held: b.heldLocked(w.Kind)}
		}
		if w.Call != "" {
			wait.Calls = append(wait.Calls, w.Call)
		}
	}
	var hold *HoldView
	for _, h := range b.st.Holders {
		if h.Session == session && (hold == nil || h.Since.Before(hold.Since)) {
			hold = &HoldView{Kind: h.Kind, Since: h.Since}
		}
	}
	return wait, hold
}

func (b *Board) heldLocked(kind string) *HeldView {
	var first *Holder
	for i, h := range b.st.Holders {
		if h.Kind == kind && (first == nil || h.Since.Before(first.Since)) {
			first = &b.st.Holders[i]
		}
	}
	if first == nil {
		return nil
	}
	v := &HeldView{Title: b.title(*first), Command: first.Command, Since: first.Since}
	if _, workspace, known := b.sessions.Title(first.Session); known && !first.Step {
		v.Session, v.Workspace = first.Session, workspace
	}
	return v
}

func (b *Board) minuteMovedLocked(now time.Time) bool {
	var shown []string
	for _, w := range b.st.Waiters {
		shown = append(shown, w.ID+"="+strconv.Itoa(int(now.Sub(w.Since)/time.Minute)))
	}
	if len(shown) > 0 {
		for _, h := range b.st.Holders {
			shown = append(shown, h.ID+"="+strconv.Itoa(int(now.Sub(h.Since)/time.Minute)))
		}
	}
	key := strings.Join(shown, ",")
	moved := key != b.minutes && len(shown) > 0
	b.minutes = key
	return moved
}

func (b *Board) Snapshot() View {
	b.mu.Lock()
	defer b.mu.Unlock()
	cpu := b.host.CPU()
	b.shown = cpu
	booted := hostload.AgentSims(b.host.BootedSims())
	out := View{Enabled: b.cfg.Enabled, MaxWait: b.cfg.MaxWait, CPU: cpu, MemFreeGB: b.host.MemFreeGB(), Booted: booted, Kinds: []KindView{}}
	if out.Booted == nil {
		out.Booted = []string{}
	}
	if p := b.pausedLocked(); p != nil {
		out.Paused = &PauseView{Label: p.Label, PID: p.PID, Since: p.Since}
	}
	for _, k := range b.cfg.Kinds {
		v := KindView{Kind: k, InUse: b.inUseLocked(k), Holders: []HolderView{}, Waiters: []WaiterView{}}
		for _, h := range b.st.Holders {
			if h.Kind == k.ID {
				v.Holders = append(v.Holders, HolderView{ID: h.ID, Session: h.Session, Title: b.title(h), Command: h.Command, PID: h.PID, Since: h.Since})
			}
		}
		for _, w := range b.st.Waiters {
			if w.Kind == k.ID {
				place, _ := b.placeLocked(w.ID)
				v.Waiters = append(v.Waiters, WaiterView{Request: w.ID, Session: w.Session, Title: b.title(Holder{Session: w.Session, Step: w.Step, Label: w.Label, Command: w.Command}), Command: w.Command, Place: place, Why: w.Why, Since: w.Since})
			}
		}
		v.Line = fmt.Sprintf(lineFormat, k.ID, v.InUse, k.Max, cpu)
		if len(v.Waiters) > 0 {
			v.Line += fmt.Sprintf(lineWaiting, len(v.Waiters))
		}
		out.Kinds = append(out.Kinds, v)
	}
	return out
}
