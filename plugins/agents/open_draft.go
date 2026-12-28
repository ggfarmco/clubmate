package main

import (
	"maps"
	"slices"
	"strings"
)

const (
	openNode      = "open"
	openNextNode  = "next"
	openOtherNode = "other"
)

func openFormNode(sid string) string {
	return sid + "/" + openNode
}

func openItemNode(sid, item string) string {
	return openFormNode(sid) + "/" + item
}

func openOtherID(sid, item string) string {
	return openItemNode(sid, item) + "/" + openOtherNode
}

func offerItems(items []openItem) []openItem {
	return slices.DeleteFunc(slices.Clone(items), func(it openItem) bool { return it.Kind != itemOffer })
}

// Decode the submitted ids, including stale ones. Never reassign a pick to a newer question.
func openValues(sid string, values map[string]any) openAnswerArgs {
	args := openAnswerArgs{Session: sid}
	ids := map[string]bool{}
	for name := range values {
		if rest, ok := strings.CutPrefix(name, openFormNode(sid)+"/"); ok {
			id, _, _ := strings.Cut(rest, "/")
			if id != openNextNode {
				ids[id] = true
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		ans := openAnswer{Item: id}
		switch v := values[openItemNode(sid, id)].(type) {
		case string:
			ans.Option = v
		case []any:
			ans.Options = stringValues(v)
		}
		ans.Other, _ = values[openOtherID(sid, id)].(string)
		if ans.picked() {
			args.Answers = append(args.Answers, ans)
		}
	}
	raw, _ := values[openItemNode(sid, openNextNode)].([]any)
	args.Offers = stringValues(raw)
	return args
}

func stringValues(values []any) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (ans openAnswer) picked() bool {
	return ans.Option != "" || len(ans.Options) > 0 || strings.TrimSpace(ans.Other) != ""
}

func (args openAnswerArgs) picked() int {
	return len(args.Answers) + len(args.Offers)
}
