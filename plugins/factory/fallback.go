package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	wordsNoFallback = "no fallback · waits for you"
	wordsDeciding   = "fallback deciding now"
)

var errNoRuntime = errors.New("its runtime cannot run here")

func (a *app) availableDecider(ctx context.Context, ws, repo string, who participant) (participant, string, error) {
	infos := a.exec.Runtimes(ctx, ws, repo)
	if len(infos) == 0 {
		return who, "", nil
	}
	runtime := cmpOr(who.Runtime, defaultRuntime)
	i := slices.IndexFunc(infos, func(r RuntimeInfo) bool { return r.Name == runtime })
	if i < 0 {
		return who, "", nil
	}
	info := infos[i]
	if !deciderRuntimeRuns(info) {
		return who, "", fmt.Errorf("%w (%s: %s)", errNoRuntime, runtime, cmpOr(info.Why, info.State))
	}
	if who.Model == "" || len(info.Models) == 0 || slices.Contains(info.Models, who.Model) || info.Default == "" {
		return who, "", nil
	}
	who.Model = info.Default
	return who, info.Default, nil
}

func deciderRuntimeRuns(info RuntimeInfo) bool {
	switch info.State {
	case runtimeHard, runtimeSignIn:
		return false
	case runtimeInstall, runtimeReady:
		return true
	}
	return info.Usable
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (a *app) wishName(ws string, to Address) string {
	who, err := a.participantOf(ws, to)
	if err != nil {
		return string(to)
	}
	if who.Model != "" {
		return titleCase(who.Model)
	}
	return who.Name
}

func (a *app) substituteWords(ws string, r Request) string {
	if r.Ran == "" {
		return ""
	}
	words := a.wishName(ws, r.To) + " not available · " + titleCase(r.Ran)
	if r.Verdict == nil {
		return words + " is deciding"
	}
	return words + " decided"
}

func (a *app) deciding(ws string, c Card) (Request, bool) {
	for _, r := range slices.Backward(a.store.requestsOf(ws, c.ID)) {
		if r.Verdict == nil && r.Started && !isUserAddress(r.To) {
			return r, true
		}
	}
	return Request{}, false
}

func (a *app) substituteLine(ws string, c Card) string {
	for _, r := range slices.Backward(a.store.requestsOf(ws, c.ID)) {
		if r.Ran != "" && (r.Verdict == nil || r.Verdict.ByFallback) {
			return a.substituteWords(ws, r)
		}
	}
	return ""
}

func shortWho(addr Address, name string) string {
	if kind, _, err := ParseAddress(string(addr)); err == nil && kind == addrModel {
		return strings.TrimSuffix(name, " (model)")
	}
	return name
}
