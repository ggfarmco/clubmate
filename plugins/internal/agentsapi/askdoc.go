package agentsapi

import (
	"slices"
	"strings"
	"time"
)

const (
	AskDocOpen    = "Open the doc"
	AskDocUndo    = "Undo"
	AskDocSendNow = "Send now"
	AskDocReopen  = "Reopen doc"
	AskDocAgain   = "Ask again"
	AskDocHere    = "Answer here"
	AskDocWhy     = "Write why"
	AskDocWhyLine = "write why"
	AskDocMissing = "No doc came"
	AskDocSending = "Sending your answers in %d s"

	AskDocPageKind = "doc"
)

func AskHoldLeft(until, now time.Time) int {
	return max(0, int((until.Sub(now)+time.Second-1)/time.Second))
}

func AskDocPage(card, run, request string) string {
	return strings.Join([]string{AskDocPageKind, card, run, request}, ":")
}

func CutAskDocPage(id string) (card, run, request string, ok bool) {
	base, _, _ := strings.Cut(id, "?")
	parts := strings.Split(base, ":")
	if len(parts) != 4 || parts[0] != AskDocPageKind || slices.Contains(parts, "") {
		return "", "", "", false
	}
	return parts[1], parts[2], parts[3], true
}
