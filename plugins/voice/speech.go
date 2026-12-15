package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
)

const (
	summaryTimeout  = 4 * time.Second
	fallbackRunes   = 300
	turnReplyLimit  = 4000
	entryAgentReply = "agent"
	statusDone      = "done"
)

var (
	//go:embed speech.md
	speechPrompt string

	mdLink    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdFence   = regexp.MustCompile("(?s)```.*?```")
	mdMarks   = regexp.MustCompile("[`*_#>|]+")
	mdBullet  = regexp.MustCompile(`(?m)^\s*(?:[-+]|\d+[.)])\s+`)
	blankLine = regexp.MustCompile(`\n\s*\n`)
	spaces    = regexp.MustCompile(`\s+`)
)

type turnSession struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Agent string `json:"agent"`
}

type wording struct {
	permission, options, choice string
}

var (
	russian = wording{permission: "Запрос разрешения", options: "Варианты", choice: "%d — %s"}
	english = wording{permission: "Permission request", options: "Options", choice: "%d — %s"}
)

func startSummarizer() cleaner {
	claude, err := claudecli.Find()
	if err != nil {
		return &claudeCleaner{err: err}
	}
	cmd := claudecli.Command(context.Background(), claude, claudecli.Haiku, speechPrompt, "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	c := newClaudeCleaner(cmd)
	c.tag = "reply"
	return c
}

func (v *voice) spokenText(ctx context.Context, workspace string, t agentsapi.Turn, sum cleaner) (string, bool) {
	switch {
	case t.Stopped:
		return "", false
	case t.Status == statusWaiting:
		return v.waitingText(ctx, workspace, t), true
	case t.Status == statusDone && t.Finished:
		return v.doneText(ctx, workspace, t, sum), true
	}
	return "", false
}

func (v *voice) waitingText(ctx context.Context, workspace string, t agentsapi.Turn) string {
	var sessions []agentSession
	if err := v.h.RunCommand(ctx, cmdid.AgentsSessions, workspace, struct{}{}, &sessions); err != nil {
		logError("speech sessions", err)
		return fallbackText(t.Reply)
	}
	info, err := sessionInfo(ctx, v.h, workspace, sessions, t.Session)
	logError("speech session info", err)
	if info == nil {
		return fallbackText(t.Reply)
	}
	if p := info.Permission; p != nil {
		w := wordingFor(p.Title + t.Reply)
		names := make([]string, 0, len(p.Options))
		for _, o := range p.Options {
			names = append(names, o.Name)
		}
		return sentence(w.permission+": "+p.Title) + " " + numbered(w, names)
	}
	if q := info.Question; q != nil {
		w := wordingFor(q.Text + t.Reply)
		parts := []string{sentence(q.Text)}
		for _, f := range q.Fields {
			if len(f.Options) == 0 {
				continue
			}
			labels := make([]string, 0, len(f.Options))
			for _, o := range f.Options {
				labels = append(labels, o.Label)
			}
			if f.Title != "" && f.Title != q.Text {
				parts = append(parts, sentence(f.Title))
			}
			parts = append(parts, numbered(w, labels))
		}
		return strings.TrimSpace(strings.Join(parts, " "))
	}
	return fallbackText(t.Reply)
}

func (v *voice) doneText(ctx context.Context, workspace string, t agentsapi.Turn, sum cleaner) string {
	reply := t.Reply
	if sum == nil {
		return fallbackText(reply)
	}
	if len([]rune(reply)) >= turnReplyLimit {
		reply = v.lastReply(ctx, workspace, t.Session, reply)
	}
	ctx, cancel := context.WithTimeout(ctx, summaryTimeout)
	defer cancel()
	began := v.now()
	text, err := sum.Clean(ctx, reply)
	if err == nil && strings.IndexFunc(text, isWordRune) < 0 {
		err = errCleanRejected
	}
	fmt.Fprintf(os.Stderr, "voice: speech text for %s turn %d summary=%dms fallback=%v\n", t.Session, t.Turn, v.now().Sub(began).Milliseconds(), err)
	if err != nil {
		return fallbackText(reply)
	}
	return text
}

func (v *voice) lastReply(ctx context.Context, workspace, session, reply string) string {
	var tr transcript
	if err := v.h.RunCommand(ctx, cmdid.AgentsTranscript, workspace, map[string]any{"session": session, "last": true}, &tr); err != nil {
		logError("speech transcript", err)
		return reply
	}
	for _, e := range slices.Backward(tr.Entries) {
		if e.Kind == entryAgentReply && strings.TrimSpace(e.Text) != "" {
			return e.Text
		}
	}
	return reply
}

func fallbackText(reply string) string {
	text := mdFence.ReplaceAllString(reply, "")
	paras := blankLine.Split(strings.TrimSpace(text), -1)
	last := ""
	for _, p := range slices.Backward(paras) {
		if strings.IndexFunc(p, isWordRune) >= 0 {
			last = p
			break
		}
	}
	last = mdLink.ReplaceAllString(last, "$1")
	last = mdBullet.ReplaceAllString(last, "")
	last = mdMarks.ReplaceAllString(last, "")
	last = strings.TrimSpace(spaces.ReplaceAllString(last, " "))
	return clip(last, fallbackRunes)
}

func wordingFor(text string) wording {
	if strings.IndexFunc(text, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) >= 0 {
		return russian
	}
	return english
}

func numbered(w wording, names []string) string {
	if len(names) == 0 {
		return ""
	}
	items := make([]string, 0, len(names))
	for i, n := range names {
		items = append(items, fmt.Sprintf(w.choice, i+1, strings.TrimSpace(n)))
	}
	return w.options + ": " + strings.Join(items, ", ") + "."
}

func sentence(s string) string {
	s = strings.TrimSpace(s)
	if last, _ := utf8.DecodeLastRuneInString(s); s == "" || strings.ContainsRune(".?!:…", last) {
		return s
	}
	return s + "."
}
