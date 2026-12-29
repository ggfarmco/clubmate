package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// workFields are the fields of a reply that tell about code or sessions. The page of a person with no right to see the work hides the same.
var workFields = []string{
	"run", "runs", "ran", "deciderRun", "resultRun", "stepEndedRun", "revertRun", "landRuns", "askRuns", "execRequest", "session", "sessions",
	"repo", "branch", "base", "where", "worktree", "folder", "account", "landing", "landsIn", "commit", "pr", "revertPR",
	"path", "files", "diff", "patch", "reviews",
}

var (
	sessionAddress = regexp.MustCompile(`^` + addrSession + `:.+$`)
	markedFile     = regexp.MustCompile(` · [^,]+`)
)

// withoutWork takes the code and the sessions out of the reply of a command. It works on the reply alone: the stored card keeps them for the gate.
func withoutWork(reply any) (any, error) {
	if reply == nil {
		return nil, nil
	}
	raw, err := json.Marshal(reply)
	if err != nil {
		return nil, fmt.Errorf("read the reply: %w", err)
	}
	in := json.NewDecoder(bytes.NewReader(raw))
	in.UseNumber()
	var out any
	if err := in.Decode(&out); err != nil {
		return nil, fmt.Errorf("read the reply: %w", err)
	}
	return dropWork(out), nil
}

func dropWork(v any) any {
	switch v := v.(type) {
	case []any:
		for i := range v {
			v[i] = dropWork(v[i])
		}
	case map[string]any:
		for key, field := range v {
			text, _ := field.(string)
			switch {
			case key == "path" && strings.HasPrefix(text, paperPrefix):
			case slices.Contains(workFields, key), key == "ref" && strings.HasPrefix(text, "{"):
				delete(v, key)
			case key == "text" && v["kind"] == entryMark:
				v[key] = markWithoutFiles(text)
			default:
				v[key] = dropWork(field)
			}
		}
	case string:
		return sessionAddress.ReplaceAllString(v, addrSession)
	}
	return v
}

// markWithoutFiles leaves the labels of a risk mark and takes out the file that each one was found in.
func markWithoutFiles(text string) string {
	rest, ok := strings.CutPrefix(text, markOnlyYou)
	if !ok {
		return text
	}
	return markOnlyYou + markedFile.ReplaceAllString(rest, "")
}
