package main

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/automation"
)

const (
	cardIDPrefix = "fc"
	entryPrefix  = "fe"
	heldPrefix   = "fw"
	actPrefix    = "act"
)

// acts is what a card knows of the requests that changed it. Owed are the entries of an act that is not in the timeline yet: a repeat after a cut writes them.
type acts struct {
	Applied []pluginsdk.Applied `json:"applied,omitempty"`
	Owed    map[string][]Entry  `json:"owed,omitempty"`
}

func hashID(prefix string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "/")))
	return prefix + "_" + hex.EncodeToString(sum[:8])
}

func councilEntryID(council, part string) string { return hashID(entryPrefix, council, part) }

// wakeID is the key of a wake: the same for each try of one post to one run. Two acts on one post (the user asks the run again) differ by act.
func wakeID(entry, run, act string) string {
	if entry == "" {
		return id.New(heldPrefix)
	}
	return hashID(heldPrefix, entry, run, act)
}

// madeBy names what a request makes: the same request gives the same id. A caller without a request id gets none, and nothing is remembered.
func madeBy(prefix string, cmd pluginsdk.CommandRun) string {
	if cmd.RequestID == "" {
		return ""
	}
	return automation.NewID(prefix, cmd)
}

func actOf(cmd pluginsdk.CommandRun) string { return madeBy(actPrefix, cmd) }

func (x acts) state(act string) string { return pluginsdk.AppliedState(x.Applied, act) }

func (x acts) start(act string, entries []Entry, now time.Time) (acts, []Entry) {
	if act == "" {
		return x, entries
	}
	entries = slices.Clone(entries)
	for i := range entries {
		if entries[i].ID == "" {
			entries[i].ID = hashID(entryPrefix, act, strconv.Itoa(i))
		}
	}
	out := acts{Applied: pluginsdk.StartApplied(x.Applied, act, now), Owed: maps.Clone(x.Owed)}
	if out.Owed == nil {
		out.Owed = map[string][]Entry{}
	}
	out.Owed[act] = entries
	maps.DeleteFunc(out.Owed, func(act string, _ []Entry) bool { return out.state(act) == "" })
	return out, entries
}

// owed are the entries of an act that was cut, with the time of the act.
func (x acts) owed(act string) []Entry {
	out := slices.Clone(x.Owed[act])
	i := slices.IndexFunc(x.Applied, func(a pluginsdk.Applied) bool { return a.ID == act })
	for n := range out {
		if out[n].At.IsZero() && i >= 0 {
			out[n].At = x.Applied[i].At
		}
	}
	return out
}

func (x acts) finish(act string, now time.Time) acts {
	out := acts{Applied: pluginsdk.FinishApplied(pluginsdk.StartApplied(x.Applied, act, now), act), Owed: maps.Clone(x.Owed)}
	delete(out.Owed, act)
	return out
}

func (x acts) clone() acts {
	return acts{Applied: slices.Clone(x.Applied), Owed: maps.Clone(x.Owed)}
}
