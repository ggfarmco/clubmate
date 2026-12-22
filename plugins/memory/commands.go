package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
)

const (
	dupOverlap    = 0.6
	dupCandidates = 5
	staleAfter    = 90 * 24 * time.Hour
	maxTitle      = 200
	maxDesc       = 1000
	maxBody       = 64 << 10
	maxReason     = 500
)

var (
	keyRE     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)
	factTypes = []string{"user", "feedback", "project", "reference"}
	stopWords = map[string]bool{"the": true, "and": true, "for": true, "with": true, "from": true, "into": true, "that": true, "this": true, "are": true, "not": true, "its": true, "when": true, "how": true, "what": true, "why": true, "use": true, "was": true, "has": true, "have": true, "only": true, "all": true, "one": true, "per": true, "after": true, "before": true}
)

type searchArgs struct {
	Query string `json:"query"`
	Scope string `json:"scope"`
	Type  string `json:"type"`
	Limit int    `json:"limit"`
}

type hitOut struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Scope       string `json:"scope"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Snippet     string `json:"snippet"`
}

type searchOut struct {
	Hits []hitOut `json:"hits"`
	Next string   `json:"next,omitempty"`
}

type getArgs struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Scope string `json:"scope"`
}

type writeArgs struct {
	Key         string `json:"key"`
	Scope       string `json:"scope"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Body        string `json:"body"`
	Replace     *bool  `json:"replace"`
}

type factLine struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Scope       string `json:"scope"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type writeOut struct {
	Fact        *Fact      `json:"fact,omitempty"`
	Created     bool       `json:"created,omitempty"`
	DuplicateOf []factLine `json:"duplicateOf,omitempty"`
	Next        string     `json:"next,omitempty"`
}

type forgetArgs struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type forgetOut struct {
	ID string `json:"id"`
}

func (a *app) searchCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var args searchArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Query) == "" {
		return nil, errors.New("query is empty")
	}
	if args.Type != "" && !slices.Contains(append(factTypes, "note"), args.Type) {
		return nil, fmt.Errorf("unknown type %q: want %s", args.Type, strings.Join(factTypes, ", "))
	}
	if args.Limit < 0 {
		return nil, errors.New("limit is negative")
	}
	c, err := a.callerOf(ctx, cmd)
	if err != nil {
		return nil, err
	}
	scopes := readScopes(c)
	if args.Scope != "" {
		scope, err := c.resolveScope(args.Scope)
		if err != nil {
			return nil, err
		}
		if !c.mayRead(scope) {
			return nil, errReadScope
		}
		scopes = []string{scope}
		if scope == repoPrefix+c.Repo && c.Repo != "" {
			scopes = append(scopes, pathPrefix+c.Repo+":*")
		}
	}
	hits, err := a.store.Search(ctx, Query{Text: args.Query, Scopes: scopes, Type: args.Type, Limit: min(cmp.Or(args.Limit, defaultSearchLimit), maxSearchLimit)})
	if err != nil {
		return nil, err
	}
	out := searchOut{Hits: []hitOut{}}
	ids := make([]string, 0, len(hits))
	for _, h := range hits {
		if !c.mayRead(h.Scope) {
			continue
		}
		out.Hits = append(out.Hits, hitOut{ID: h.ID, Key: h.Key, Scope: h.Scope, Type: h.Type, Title: h.Title, Description: h.Description, Snippet: h.Snippet})
		ids = append(ids, h.ID)
	}
	if len(hits) > 0 && a.now().Sub(hits[0].Updated) > staleAfter {
		out.Next = "this fact is 90+ days old: check it, then memory_write with its key"
	}
	logError("journal search", a.store.Journal(ctx, Entry{Workspace: c.Workspace, Session: c.Session, Kind: "search", Query: args.Query, Channel: args.Scope, IDs: ids}))
	return out, nil
}

func (a *app) getCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var args getArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	if args.ID == "" && (args.Key == "" || args.Scope == "") {
		return nil, errors.New("give id, or key and scope")
	}
	c, err := a.callerOf(ctx, cmd)
	if err != nil {
		return nil, err
	}
	var f Fact
	var ok bool
	if args.ID != "" {
		f, ok, err = a.store.Get(ctx, args.ID)
	} else {
		scope, serr := c.resolveScope(args.Scope)
		if serr != nil {
			return nil, serr
		}
		f, ok, err = a.store.ByKey(ctx, scope, args.Key)
	}
	if err != nil {
		return nil, err
	}
	if !ok || !c.mayRead(f.Scope) || f.Deleted && !c.User {
		return nil, errNotFound
	}
	if err := a.store.MarkRead(ctx, []string{f.ID}); err != nil {
		return nil, err
	}
	logError("journal read", a.store.Journal(ctx, Entry{Workspace: c.Workspace, Session: c.Session, Kind: "read", IDs: []string{f.ID}}))
	f.ReadCount++
	f.LastRead = a.now()
	return f, nil
}

func (a *app) writeCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var args writeArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	if err := checkWrite(args); err != nil {
		return nil, err
	}
	if err := a.maskTexts(ctx, &args.Title, &args.Description, &args.Body); err != nil {
		return nil, err
	}
	c, err := a.callerOf(ctx, cmd)
	if err != nil {
		return nil, err
	}
	scope, err := c.resolveScope(args.Scope)
	if err != nil {
		return nil, err
	}
	if !c.mayWrite(scope) || strings.HasPrefix(scope, agentPrefix) {
		return nil, errWriteScope
	}
	if strings.HasPrefix(scope, pathPrefix) {
		if _, glob, ok := pathScopeParts(scope); !ok || !validGlob(glob) {
			return nil, fmt.Errorf("scope %q: the glob is not valid", scope)
		}
	}
	existing, exists, err := a.store.ByKey(ctx, scope, args.Key)
	if err != nil {
		return nil, err
	}
	if args.Replace != nil && *args.Replace && !exists {
		return nil, fmt.Errorf("no fact with key %q in %s; leave replace out to add one", args.Key, scope)
	}
	if !exists && args.Replace == nil {
		dups, err := a.duplicates(ctx, scope, args.Title, args.Description, "")
		if err != nil {
			return nil, err
		}
		if len(dups) > 0 {
			ids := make([]string, 0, len(dups))
			for _, d := range dups {
				ids = append(ids, d.ID)
			}
			logError("journal dedupe", a.store.Journal(ctx, Entry{Workspace: c.Workspace, Session: c.Session, Kind: "dedupe", Query: args.Key, IDs: ids}))
			return writeOut{DuplicateOf: dups, Next: "update one of these with memory_write and its key, or call again with replace: false to add a new fact"}, nil
		}
	}
	f := Fact{Scope: scope, Key: args.Key, Type: args.Type, Title: strings.TrimSpace(args.Title), Description: strings.TrimSpace(args.Description), Body: args.Body, Author: c.author()}
	if exists {
		f.Pinned = existing.Pinned
	}
	stored, created, err := a.store.Upsert(ctx, f)
	if err != nil {
		return nil, err
	}
	note := "updated"
	if created {
		note = "created"
	}
	logError("journal write", a.store.Journal(ctx, Entry{Workspace: c.Workspace, Session: c.Session, Kind: "write", Query: args.Key, IDs: []string{stored.ID}, Note: note}))
	a.factsChanged(scope)
	return writeOut{Fact: &stored, Created: created}, nil
}

func checkWrite(args writeArgs) error {
	switch {
	case !keyRE.MatchString(args.Key):
		return fmt.Errorf("key %q: want a kebab-case slug of a-z, 0-9 and -, at most 80 characters", args.Key)
	case !slices.Contains(factTypes, args.Type):
		return fmt.Errorf("type %q: want %s", args.Type, strings.Join(factTypes, ", "))
	case strings.TrimSpace(args.Title) == "":
		return errors.New("title is empty")
	case strings.ContainsAny(args.Title, "\n\r"):
		return errors.New("title must be one line")
	case utf8.RuneCountInString(args.Title) > maxTitle:
		return fmt.Errorf("title is longer than %d characters", maxTitle)
	case strings.TrimSpace(args.Description) == "":
		return errors.New("description is empty")
	case strings.ContainsAny(args.Description, "\n\r"):
		return errors.New("description must be one line")
	case utf8.RuneCountInString(args.Description) > maxDesc:
		return fmt.Errorf("description is longer than %d characters", maxDesc)
	case len(args.Body) > maxBody:
		return fmt.Errorf("body is larger than %d bytes", maxBody)
	case !utf8.ValidString(args.Title + args.Description + args.Body):
		return errors.New("text is not valid UTF-8")
	}
	return nil
}

func (a *app) duplicates(ctx context.Context, scope, title, description, except string) ([]factLine, error) {
	hits, err := a.store.Search(ctx, Query{Text: title + " " + description, Scopes: []string{scope}, Limit: dupCandidates})
	if err != nil {
		return nil, err
	}
	var out []factLine
	for _, h := range hits {
		if h.ID != except && titleOverlap(title, h.Title) >= dupOverlap {
			out = append(out, factLine{ID: h.ID, Key: h.Key, Scope: h.Scope, Title: h.Title, Description: h.Description})
		}
	}
	return out, nil
}

func titleWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range wordRE.FindAllString(strings.ToLower(s), -1) {
		if !stopWords[w] {
			out[w] = true
		}
	}
	return out
}

func titleOverlap(a, b string) float64 {
	return wordOverlap(titleWords(a), titleWords(b))
}

func wordOverlap(wa, wb map[string]bool) float64 {
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	shared := 0
	for w := range wa {
		if wb[w] {
			shared++
		}
	}
	return float64(shared) / float64(max(len(wa), len(wb)))
}

func (a *app) forgetCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var args forgetArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	switch {
	case args.ID == "":
		return nil, errors.New("id is empty")
	case strings.TrimSpace(args.Reason) == "":
		return nil, errors.New("reason is empty")
	case utf8.RuneCountInString(args.Reason) > maxReason:
		return nil, fmt.Errorf("reason is longer than %d characters", maxReason)
	}
	c, err := a.callerOf(ctx, cmd)
	if err != nil {
		return nil, err
	}
	f, ok, err := a.store.Get(ctx, args.ID)
	if err != nil {
		return nil, err
	}
	if !ok || !c.mayRead(f.Scope) {
		return nil, errNotFound
	}
	if !c.mayWrite(f.Scope) || !c.User && strings.HasPrefix(f.Scope, agentPrefix) {
		return nil, errWriteScope
	}
	if err := a.store.Tombstone(ctx, f.ID, args.Reason); err != nil {
		return nil, err
	}
	logError("journal forget", a.store.Journal(ctx, Entry{Workspace: c.Workspace, Session: c.Session, Kind: "forget", IDs: []string{f.ID}, Note: args.Reason}))
	a.factsChanged(f.Scope)
	return forgetOut{ID: f.ID}, nil
}
