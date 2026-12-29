package main

import (
	"time"

	"clubmate/plugins/internal/landgate"
)

const (
	verdictKeep    = outcomesKeep
	verdictKeepEnv = "CLUBMATE_AGENTS_VERDICT_KEEP"
)

type verdictRefs struct {
	pairs map[string]bool
	keys  map[string]bool
}

func (a *app) pruneVerdictsLoop(keep time.Duration) {
	if keep <= 0 {
		return
	}
	a.pruneVerdicts(keep)
	t := time.NewTicker(max(min(deleteTick, keep/2), time.Millisecond))
	defer t.Stop()
	for {
		select {
		case <-a.quit:
			return
		case <-t.C:
			a.pruneVerdicts(keep)
		}
	}
}

func (a *app) liveVerdictRefs() verdictRefs {
	refs := verdictRefs{pairs: map[string]bool{}, keys: map[string]bool{}}
	pair := func(old, tree string) {
		if old != "" && tree != "" {
			refs.pairs[old+"-"+tree] = true
		}
	}
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		for _, st := range rec.LandReviews {
			pair(st.Old, st.Tree)
			pair(st.ReqOld, st.ReqTree)
			pair(st.DocsOld, st.DocsTree)
		}
		if h := rec.Held; h != nil {
			refs.keys[turnVerdictPath(h.Gate, h.Key)] = true
		}
		for _, c := range rec.Calls {
			if c.Hold != nil {
				refs.keys[toolVerdictKey+c.Hold.Gate+"/"+c.Hold.Key] = true
			}
		}
	}
	for _, q := range a.queues.all() {
		for _, e := range q.Entries {
			pair(e.Old, e.Tree)
		}
	}
	return refs
}

func (a *app) pruneVerdicts(keep time.Duration) {
	ctx := a.host.Own("delete old verdicts")
	cutoff := time.Now().Add(-keep)
	refs := a.liveVerdictRefs()
	for _, prefix := range []string{verdictKey, verdictTreeKey} {
		keys, err := a.host.StorageList(ctx, prefix)
		logError("list gate verdicts to prune", err)
		for _, key := range keys {
			var v landgate.Verdict
			if found, err := a.host.StorageGet(ctx, key, &v); err != nil || !found || !oldVerdict(v, cutoff) || refs.pairs[v.Old+"-"+v.Tree] {
				continue
			}
			logError("prune land verdict", a.host.StorageDelete(ctx, key))
			if prefix == verdictKey {
				logError("prune land verdict file", landgate.Remove(a.verdictsDir(), v))
			}
		}
	}
	for _, prefix := range []string{turnVerdictKey, toolVerdictKey} {
		keys, err := a.host.StorageList(ctx, prefix)
		logError("list hold verdicts to prune", err)
		for _, key := range keys {
			var v landgate.Verdict
			if found, err := a.host.StorageGet(ctx, key, &v); err != nil || !found || !oldVerdict(v, cutoff) || refs.keys[key] {
				continue
			}
			logError("prune hold verdict", a.host.StorageDelete(ctx, key))
		}
	}
}

func oldVerdict(v landgate.Verdict, cutoff time.Time) bool {
	return !v.At.IsZero() && v.At.Before(cutoff)
}
