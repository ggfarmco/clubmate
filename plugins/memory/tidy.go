package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

const (
	lastTidyKey      = "last-tidy"
	tidyHour         = 4
	tidyMaxSessions  = 3
	tidyStartTimeout = 10 * time.Second
	staleAge         = 30 * 24 * time.Hour
	tidyTitle        = "Memory tidy"
	tidyPrompt       = "Call memory_tidy_candidates. For each pair, merge into one fact with memory_write (keep the better key) and memory_forget the other. For each stale fact, memory_forget it only when it is wrong or no longer true; otherwise leave it. Report in at most 5 lines."
	pairItem         = "pair:"
	staleItem        = "stale:"
)

type brief struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Scope       string `json:"scope"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type tidyPair struct {
	A brief `json:"a"`
	B brief `json:"b"`
}

type tidyOut struct {
	Pairs []tidyPair `json:"pairs"`
	Stale []brief    `json:"stale"`
}

type review struct {
	Item  string
	At    time.Time
	Stamp string
}

type tidyMark struct {
	Date     string   `json:"date"`
	Repos    []string `json:"repos"`
	Sessions []string `json:"sessions,omitempty"`
}

type tidyPlace struct {
	workspace string
	folder    string
}

func briefOf(f Fact) brief {
	return brief{ID: f.ID, Key: f.Key, Scope: f.Scope, Title: f.Title, Description: f.Description}
}

func (a *app) tidyCandidatesCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	c, err := a.callerOf(ctx, cmd)
	if err != nil {
		return nil, err
	}
	out, items, err := a.candidates(ctx, readScopes(c))
	if err != nil {
		return nil, err
	}
	var mark tidyMark
	if _, err := a.h.StorageGet(ctx, lastTidyKey, &mark); err != nil {
		return nil, err
	}
	if c.Session == "" || !slices.Contains(mark.Sessions, c.Session) {
		return out, nil
	}
	if err := a.store.MarkReviewed(ctx, items); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *app) candidates(ctx context.Context, scopes []string) (tidyOut, []review, error) {
	facts, err := a.store.List(ctx, scopes)
	if err != nil {
		return tidyOut{}, nil, err
	}
	facts = slices.DeleteFunc(facts, func(f Fact) bool { return strings.HasPrefix(f.Scope, agentPrefix) })
	reviewed, err := a.store.Reviewed(ctx)
	if err != nil {
		return tidyOut{}, nil, err
	}
	now := a.now()
	out := tidyOut{Pairs: []tidyPair{}, Stale: []brief{}}
	var items []review
	slices.SortFunc(facts, func(x, y Fact) int { return strings.Compare(x.ID, y.ID) })
	words := make([]map[string]bool, len(facts))
	for i, f := range facts {
		words[i] = titleWords(f.Title)
	}
	for i, x := range facts {
		for j, y := range facts[i+1:] {
			if x.Scope != y.Scope || wordOverlap(words[i], words[i+1+j]) < dupOverlap {
				continue
			}
			item, stamp := pairItem+x.ID+":"+y.ID, stampOf(x)+"/"+stampOf(y)
			if r, ok := reviewed[item]; ok && r.Stamp == stamp {
				continue
			}
			out.Pairs = append(out.Pairs, tidyPair{A: briefOf(x), B: briefOf(y)})
			items = append(items, review{Item: item, At: now, Stamp: stamp})
		}
		if !stale(x, now) {
			continue
		}
		item := staleItem + x.ID
		if r, ok := reviewed[item]; ok && now.Sub(r.At) < staleAge {
			continue
		}
		out.Stale = append(out.Stale, briefOf(x))
		items = append(items, review{Item: item, At: now, Stamp: stampOf(x)})
	}
	return out, items, nil
}

func stampOf(f Fact) string {
	return strconv.FormatInt(ms(f.Updated), 10)
}

func stale(f Fact, now time.Time) bool {
	if f.Pinned || now.Sub(f.Created) < staleAge {
		return false
	}
	return f.LastRead.IsZero() || now.Sub(f.LastRead) >= staleAge
}

func (a *app) dailyTidy(ctx context.Context) {
	now := a.now()
	if !a.pluginOn() || now.Hour() < tidyHour {
		return
	}
	today := now.Format(time.DateOnly)
	var mark tidyMark
	if _, err := a.h.StorageGet(ctx, lastTidyKey, &mark); err != nil {
		logError("read last tidy", err)
		return
	}
	if mark.Date != today {
		mark = tidyMark{Date: today}
	}
	places, err := a.tidyPlaces(ctx)
	if err != nil {
		logError("tidy repos", err)
		return
	}
	repos := make([]string, 0, len(places))
	for repo := range places {
		repos = append(repos, repo)
	}
	slices.Sort(repos)
	total, lastWS, lastSession := 0, "", ""
	for i, repo := range repos {
		if len(mark.Repos) >= tidyMaxSessions {
			break
		}
		if slices.Contains(mark.Repos, repo) {
			continue
		}
		scopes := []string{repoPrefix + repo, pathPrefix + repo + ":*"}
		if i == 0 {
			scopes = append(scopes, scopeUser)
		}
		out, _, err := a.candidates(ctx, scopes)
		if err != nil {
			logError("tidy candidates", err)
			return
		}
		n := len(out.Pairs) + len(out.Stale)
		if n == 0 {
			continue
		}
		place := places[repo]
		session, err := a.startTidy(ctx, place)
		if err != nil {
			logError("start a memory tidy", err)
			continue
		}
		mark.Repos, mark.Sessions = append(mark.Repos, repo), append(mark.Sessions, session)
		if err := a.h.StorageSet(ctx, lastTidyKey, mark); err != nil {
			logError("store last tidy", err)
			return
		}
		total += n
		lastWS, lastSession = place.workspace, session
	}
	if total > 0 {
		a.notifyTidy(ctx, lastWS, lastSession, total)
	}
}

func (a *app) tidyPlaces(ctx context.Context) (map[string]tidyPlace, error) {
	list, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]tidyPlace{}
	for _, ws := range list {
		for _, f := range ws.Folders {
			repo, err := a.repoOf(ctx, f.Path)
			if err != nil || repo == "" || skippedRepo(repo) {
				continue
			}
			if _, ok := out[repo]; !ok {
				out[repo] = tidyPlace{workspace: ws.ID, folder: f.Path}
			}
		}
	}
	return out, nil
}

func (a *app) startTidy(ctx context.Context, p tidyPlace) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, tidyStartTimeout)
	defer cancel()
	var out struct {
		Session string `json:"session"`
	}
	args := map[string]any{"worktree": p.folder, "kind": "review", "size": "S", "title": tidyTitle, "background": true, "prompt": tidyPrompt}
	if err := a.h.RunCommand(ctx, cmdid.AgentsNew, p.workspace, args, &out); err != nil {
		return "", err
	}
	return out.Session, nil
}

func (a *app) notifyTidy(ctx context.Context, workspace, session string, n int) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	args := map[string]any{"workspaceId": workspace, "session": session, "title": tidyTitle, "message": fmt.Sprintf("Memory tidy: %d candidates", n), "kind": "info", "source": "memory"}
	logError("notify memory tidy", a.h.Call(ctx, "notify.post", args, nil))
}
