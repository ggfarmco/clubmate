package launch

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	nameLimit = 20
	pagerSet  = "core.pager="
	titleDot  = " · "
	oldMark   = ", old"
)

var (
	pagers   = []string{"delta", "diff-so-fancy"}
	openFlag = regexp.MustCompile(`^-n?a$`)
	inBundle = regexp.MustCompile(`([^/]+)\.app(/|$)`)
)

func (c command) name() string {
	words := c.words[c.program:]
	if filepath.Base(words[0]) == "git" {
		if pager := pagerOf(words); pager != "" {
			return pager
		}
	}
	if filepath.Base(words[0]) == "open" {
		if i := slices.IndexFunc(words, openFlag.MatchString); i > 0 && i+1 < len(words) {
			return clipName(programName(words[i+1]))
		}
	}
	return clipName(programName(words[0]))
}

func (c command) comparesItself() bool {
	return !c.has(putRange, putBase, putHead)
}

func pagerOf(words []string) string {
	for _, w := range words {
		value, ok := strings.CutPrefix(w, pagerSet)
		if fields := strings.Fields(value); ok && len(fields) > 0 && slices.Contains(pagers, filepath.Base(fields[0])) {
			return filepath.Base(fields[0])
		}
	}
	return ""
}

func programName(path string) string {
	if m := inBundle.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return filepath.Base(path)
}

func clipName(name string) string {
	if utf8.RuneCountInString(name) <= nameLimit {
		return name
	}
	return string([]rune(name)[:nameLimit-1]) + "…"
}

func reviewTitle(name, subject, worktree string) string {
	if subject != "" {
		name += " " + subject
	}
	return name + titleDot + filepath.Base(worktree)
}

func oldTitle(title string, taken []string) string {
	head, place, ok := strings.Cut(title, titleDot)
	if ok {
		place = titleDot + place
	}
	old := head + oldMark + place
	for n := 2; slices.Contains(taken, old); n++ {
		old = head + oldMark + " " + strconv.Itoa(n) + place
	}
	return old
}

func terminalTitle(name, file string) string {
	return name + " " + filepath.Join(filepath.Base(filepath.Dir(file)), filepath.Base(file))
}
