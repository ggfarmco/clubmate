package docthreads

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// filePath is a full path after the start of the text or a sign that no path has before its first slash.
var filePath = regexp.MustCompile("(^|[^\\w/.~%-])((?:file://)?~?/(?:\\\\ |[^\\s\"'<>()\\[\\]{}|,;*`])+)")

// fileRoots are the first folders of a full path of this computer. Another word after a slash is a command or a part of an address.
var fileRoots = []string{"Applications", "Library", "System", "Users", "Volumes", "bin", "cores", "dev", "etc", "home", "mnt", "opt", "private", "root", "sbin", "srv", "tmp", "usr", "var"}

// withoutPaths makes each full path of this computer short: from its root when it is in one of them, else the name of the file.
func withoutPaths(text string, roots []string) string {
	roots = slices.DeleteFunc(slices.Clone(roots), func(r string) bool { return len(r) < 2 || r[0] != '/' })
	slices.SortFunc(roots, func(a, b string) int { return len(b) - len(a) })
	for _, root := range roots {
		text = withoutRoot(text, strings.TrimSuffix(root, "/"))
	}
	return filePath.ReplaceAllStringFunc(text, func(found string) string {
		m := filePath.FindStringSubmatch(found)
		name := strings.TrimRight(m[2], ".:!?")
		tail := m[2][len(name):]
		bare := strings.TrimPrefix(name, "file://")
		first, _, _ := strings.Cut(strings.TrimPrefix(bare, "/"), "/")
		if bare == name && !strings.HasPrefix(bare, "~") && !slices.Contains(fileRoots, first) {
			return found
		}
		if rest := strings.TrimPrefix(bare, "/"+first+"/"); (first == "Users" || first == "home") && !strings.Contains(strings.TrimSuffix(rest, "/"), "/") {
			// The name of the folder of a person is the name of the person.
			return m[1] + "~" + tail
		}
		return m[1] + strings.TrimPrefix(path.Base(bare), "/") + tail
	})
}

// withoutRoot finds the root by its letters, since a folder can have a space in its name.
func withoutRoot(text, root string) string {
	var b strings.Builder
	for {
		i := strings.Index(text, root)
		if i < 0 {
			break
		}
		before, after := text[:i], text[i+len(root):]
		text = after
		switch {
		case before != "" && partOfName(before[len(before)-1]) && !strings.HasSuffix(before, "file://"):
			b.WriteString(before + root)
		case strings.HasPrefix(after, "/") && len(after) > 1 && !strings.ContainsRune(" \n\t)", rune(after[1])):
			b.WriteString(strings.TrimSuffix(before, "file://"))
			text = after[1:]
		case after == "" || !partOfName(after[0]) || after[0] == '/' || after[0] == '.':
			b.WriteString(strings.TrimSuffix(before, "file://") + path.Base(root))
		default:
			b.WriteString(before + root)
		}
	}
	return b.String() + text
}

func partOfName(c byte) bool {
	return c == '/' || c == '.' || c == '-' || c == '_' || c == '~' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= 0x80
}
