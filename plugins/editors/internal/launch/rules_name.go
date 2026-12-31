package launch

import (
	"cmp"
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
	return untaken(taken, func(mark string) string { return head + oldMark + mark + place })
}

func nvimTitle(branch, folder, project string, taken []string) string {
	title := nvimProgram + titleDot + cmp.Or(branch, folder)
	if !slices.Contains(taken, title) {
		return title
	}
	if project != cmp.Or(branch, folder) {
		title += titleDot + project
	}
	return untaken(taken, func(mark string) string { return title + mark })
}

func renamesNvim(title, branch, folder string) bool {
	now := nvimProgram + titleDot + cmp.Or(branch, folder)
	return strings.HasPrefix(title, nvimProgram+titleDot) && title != now && !strings.HasPrefix(title, now+titleDot) && !strings.HasPrefix(title, now+" ")
}

func untaken(taken []string, title func(mark string) string) string {
	mark := ""
	for n := 2; slices.Contains(taken, title(mark)); n++ {
		mark = " " + strconv.Itoa(n)
	}
	return title(mark)
}

func terminalTitle(name, file string) string {
	return name + " " + filepath.Join(filepath.Base(filepath.Dir(file)), filepath.Base(file))
}
