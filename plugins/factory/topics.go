package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"clubmate/docs"
	"clubmate/pkg/pluginsdk"
)

const (
	shortRules   = "The rules in short"
	screenTopic  = "Screen"
	maxRulesPart = 20000

	headingMark = "## "
	fenceMark   = "```"
)

type rulesArgs struct {
	Topic string `json:"topic"`
	Part  int    `json:"part"`
}

type rulesReply struct {
	Text   string   `json:"text"`
	Topics []string `json:"topics,omitempty"`
	Part   int      `json:"part,omitempty"`
	Parts  int      `json:"parts,omitempty"`
}

type topic struct {
	Title, Text string
}

func rulesCommand(_ *app, _ context.Context, _ pluginsdk.CommandRun, args rulesArgs) (any, error) {
	sections := splitTopics(docs.Factory)
	var titles []string
	for _, t := range sections {
		if t.Title != shortRules && t.Title != screenTopic {
			titles = append(titles, t.Title)
		}
	}
	want := strings.TrimSpace(args.Topic)
	i := slices.IndexFunc(sections, func(t topic) bool {
		return want == "" && t.Title == shortRules || slices.Contains(titles, t.Title) && strings.EqualFold(t.Title, want)
	})
	if i < 0 {
		return nil, fmt.Errorf("invalid_params: no topic %q: the topics are %s", want, strings.Join(titles, ", "))
	}
	parts := cutParts(sections[i].Text, maxRulesPart)
	part := max(args.Part, 1)
	if part > len(parts) {
		return nil, fmt.Errorf("invalid_params: the topic %s has %d parts", sections[i].Title, len(parts))
	}
	reply := rulesReply{Text: parts[part-1]}
	if want == "" {
		reply.Topics = titles
	}
	if len(parts) > 1 {
		reply.Part, reply.Parts = part, len(parts)
	}
	return reply, nil
}

func splitTopics(doc string) []topic {
	var out []topic
	fenced := false
	for line := range strings.Lines(doc) {
		if strings.HasPrefix(line, fenceMark) {
			fenced = !fenced
		}
		if title, ok := strings.CutPrefix(line, headingMark); ok && !fenced {
			out = append(out, topic{Title: strings.TrimSpace(title)})
		}
		if len(out) > 0 {
			out[len(out)-1].Text += line
		}
	}
	return out
}

func cutParts(text string, most int) []string {
	var parts []string
	for utf8.RuneCountInString(text) > most {
		head := string([]rune(text)[:most])
		cut := strings.LastIndex(head, "\n\n")
		if cut <= 0 {
			cut = strings.LastIndex(head, "\n")
		}
		if cut <= 0 {
			cut = len(head)
		}
		parts = append(parts, strings.TrimSpace(text[:cut]))
		text = strings.TrimSpace(text[cut:])
	}
	return append(parts, strings.TrimSpace(text))
}
