package backlogapi

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MaxCardText = 20000

	maxNoteText   = 9000
	maxLineText   = 8000
	maxCardPath   = 300
	maxCardTitle  = 200
	cutLineBudget = 120

	CutDescription = "description"
	CutNote        = "note"
	CutLines       = "lines"

	kindFile     = "file"
	kindArtifact = "artifact"
	kindImage    = "image"

	cardDoc       = "doc"
	cardPrototype = "prototype"
	cardImage     = "image"
)

type Source struct {
	ID          int          `json:"id"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Note        string       `json:"note"`
	Links       []Link       `json:"links"`
	Attachments []Attachment `json:"attachments"`
}

type Link struct {
	Kind   string `json:"kind"`
	Task   int    `json:"task"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

type Attachment struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

type CardAttachment struct {
	Kind  string
	Path  string
	Title string
}

type Cut struct {
	What string
	Kept int
	Of   int
}

func CardText(s Source) (string, []Cut) {
	full := fmt.Sprintf("Full task: #%d (`backlog_get %d`)", s.ID, s.ID)
	_, refs := CardAttachments(s)
	lines, cuts := lineBlock(s.Links, refs)
	room := MaxCardText - utf8.RuneCountInString(full)
	if lines != "" {
		room -= utf8.RuneCountInString(lines) + 2
	}
	desc, note := strings.TrimSpace(s.Description), strings.TrimSpace(s.Note)
	descLen := utf8.RuneCountInString(desc)
	var parts []string
	noteBlock := ""
	if note != "" {
		budget := max(maxNoteText, room-descLen-4)
		noteBlock = "Note on the task:\n"
		body, cut := cutText(note, budget-utf8.RuneCountInString(noteBlock), CutNote)
		noteBlock += body
		cuts = append(cut, cuts...)
		room -= utf8.RuneCountInString(noteBlock) + 2
	}
	if desc != "" {
		body, cut := cutText(desc, room-2, CutDescription)
		parts = append(parts, body)
		cuts = append(cut, cuts...)
	}
	for _, p := range []string{noteBlock, lines, full} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "\n\n"), cuts
}

func CardAttachments(s Source) ([]CardAttachment, []string) {
	var fit []CardAttachment
	var lines []string
	for _, a := range s.Attachments {
		kind := map[string]string{kindFile: cardDoc, kindArtifact: cardPrototype, kindImage: cardImage}[a.Kind]
		path := a.Path
		if kind != "" && path != "" && utf8.RuneCountInString(path) <= maxCardPath && !hasParent(path) {
			title := a.Title
			if title == "" {
				title = filepath.Base(path)
			}
			fit = append(fit, CardAttachment{Kind: kind, Path: path, Title: firstRunes(title, maxCardTitle)})
			continue
		}
		line := "- " + a.Kind + " " + a.Ref
		if a.Title != "" {
			line += " (" + a.Title + ")"
		}
		lines = append(lines, line)
	}
	return fit, lines
}

func Count(n int) string {
	digits := strconv.Itoa(n)
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func lineBlock(links []Link, refs []string) (string, []Cut) {
	var lines []string
	if len(links) > 0 {
		lines = append(lines, "Links:")
	}
	for _, l := range links {
		line := fmt.Sprintf("- %s #%d", strings.ReplaceAll(l.Kind, "_", " "), l.Task)
		if l.Title != "" {
			line += fmt.Sprintf(" %s (%s)", l.Title, strings.ReplaceAll(l.Status, "_", " "))
		}
		lines = append(lines, line)
	}
	if len(refs) > 0 {
		lines = append(lines, "Attachments that stay on the task:")
		lines = append(lines, refs...)
	}
	total := len(links) + len(refs)
	if total == 0 {
		return "", nil
	}
	used, kept := 0, 0
	for i, line := range lines {
		used += utf8.RuneCountInString(line) + 1
		if used <= maxLineText-cutLineBudget {
			if strings.HasPrefix(line, "- ") {
				kept++
			}
			continue
		}
		lines = append(lines[:i:i], fmt.Sprintf("- and %d more in the full task", total-kept))
		return strings.Join(lines, "\n"), []Cut{{What: CutLines, Kept: kept, Of: total}}
	}
	return strings.Join(lines, "\n"), nil
}

func cutText(text string, budget int, what string) (string, []Cut) {
	of := utf8.RuneCountInString(text)
	if of <= budget {
		return text, nil
	}
	kept := max(0, budget-cutLineBudget)
	return firstRunes(text, kept) + fmt.Sprintf("\n\n(The %s is cut here: the first %s of %s characters.)", what, Count(kept), Count(of)), []Cut{{What: what, Kept: kept, Of: of}}
}

func firstRunes(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	return string([]rune(text)[:n])
}

func hasParent(path string) bool {
	for part := range strings.SplitSeq(path, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}
