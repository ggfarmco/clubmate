package editorapi

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	UnsavedUnknown = "Clubmate couldn’t check for unsaved changes."

	unsavedMarker = "unsaved buffers: "
	unknownFiles  = "unknown"
	nameSep       = ", "
	refusalSep    = "; "
)

// UnsavedError refuses to end an editor: it names the unsaved files, and unknown stands for an editor that did not say.
func UnsavedError(files []string, unknown bool) error {
	names := slices.Clone(files)
	if unknown {
		names = append(names, unknownFiles)
	}
	return errors.New(unsavedMarker + strings.Join(names, nameSep))
}

// UnsavedIn reads each UnsavedError in the refusals that the core joined into one text; ok is false when there is none.
func UnsavedIn(refusal string) (files []string, unknown, ok bool) {
	for reason := range strings.SplitSeq(refusal, refusalSep) {
		_, names, found := strings.Cut(reason, unsavedMarker)
		if !found {
			continue
		}
		ok = true
		for name := range strings.SplitSeq(names, nameSep) {
			switch {
			case name == unknownFiles:
				unknown = true
			case !slices.Contains(files, name):
				files = append(files, name)
			}
		}
	}
	return files, unknown, ok
}

// LostText says what the user loses when an editor ends: the number of its unsaved files, and unknown when an editor did not say.
func LostText(files int, unknown bool) string {
	text := ""
	switch {
	case files == 1:
		text = "You’ll lose changes to this file."
	case files > 1:
		text = fmt.Sprintf("You’ll lose changes to these %d files.", files)
	}
	if !unknown {
		return text
	}
	if text != "" {
		text += " "
	}
	return text + UnsavedUnknown + " You may lose changes."
}
