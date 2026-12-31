package hub

import (
	"fmt"
	"strconv"
	"strings"
)

// Authored gives the words of the sender in a prompt that WakeText or Message made, and how they start without the address that a
// post in a channel begins with. Indent puts four spaces before each line of the sender after the first, so a line with none is
// Clubmate's, whatever it says. Prompts of one sender can wait as one text with an empty line between them. Another text stays whole.
func Authored(text string) (words, start string) {
	var parts, starts []string
	for rest := text; rest != ""; {
		body, after, address := unframe(rest)
		parts = append(parts, body)
		if address {
			body = addressRe.ReplaceAllString(body, "")
		}
		starts = append(starts, body)
		rest = after
	}
	return strings.Join(parts, "\n\n"), strings.Join(starts, "\n\n")
}

func unframe(text string) (body, rest string, channel bool) {
	if after, ok := strings.CutPrefix(text, wakeMark); ok {
		kind, after, _ := strings.Cut(after, " · ")
		title, _ := quoted(after)
		if said, ok := strings.CutPrefix(text, fmt.Sprintf(wakeHead, kind, title)); ok {
			body, after := indented(said)
			if after, ok := strings.CutPrefix(after, fmt.Sprintf(wakeTail, kind)); ok && next(after) {
				return body, strings.TrimPrefix(after, "\n\n"), true
			}
		}
	}
	if after, ok := strings.CutPrefix(text, messageMark); ok {
		title, after := quoted(after)
		id, after, _ := strings.Cut(strings.TrimPrefix(after, " ("), ") of the workspace ")
		place, _ := quoted(after)
		if said, ok := strings.CutPrefix(text, fmt.Sprintf(messageHead, title, id, place, id)); ok {
			if body, after := indented(said); next(after) {
				return body, strings.TrimPrefix(after, "\n\n"), false
			}
		}
	}
	return text, "", false
}

func quoted(text string) (value, rest string) {
	q, err := strconv.QuotedPrefix(text)
	if err != nil {
		return "", text
	}
	value, _ = strconv.Unquote(q)
	return value, text[len(q):]
}

// indented splits the text before the first line that has not the four spaces, and takes them off the lines before it.
func indented(text string) (body, rest string) {
	end := 0
	for {
		i := strings.IndexByte(text[end:], '\n')
		if i < 0 {
			end = len(text)
			break
		}
		end += i
		if !strings.HasPrefix(text[end:], indent) {
			break
		}
		end += len(indent)
	}
	return strings.ReplaceAll(text[:end], indent, "\n"), text[end:]
}

func next(rest string) bool {
	return rest == "" || strings.HasPrefix(rest, "\n\n")
}
