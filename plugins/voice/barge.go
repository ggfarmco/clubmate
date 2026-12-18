package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	bargeConfirmSpeech = 500 * time.Millisecond
	bargeConfirmEcho   = 400 * time.Millisecond
	bargeWarmUp        = time.Second
	bargeConfirmWords  = 2
	bargeResumeAfter   = 2 * time.Second
	cancelAnswerWait   = 5 * time.Second

	routeHeadphones = "headphones"
	routeSpeaker    = "speaker"
	inputMac        = "mac"
	inputHeadphones = "headphones"

	speechBytesPerMs = 48
)

var (
	stopWords    = []string{"стоп", "подожди", "подождите", "stop", "wait"}
	cancelWords  = []string{"останови агента", "останови", "остановить агента", "отмена", "отмени", "cancel", "stop the agent"}
	yesWords     = []string{"да", "yes", "конечно", "давай", "yeah"}
	muteWords    = []string{"выключи микрофон", "выключи микрофон пожалуйста", "микрофон выключи", "замьють", "замьють микрофон", "мьют", "mute", "mute the mic", "mute microphone", "mute the microphone"}
	quietWords   = []string{"только текстом", "не говори", "без голоса", "text only", "quiet"}
	speakWords   = []string{"говори", "можно говорить", "speak"}
	heardSpoken  = "[Clubmate voice] You were speaking to the user and they interrupted you."
	heardPrefix  = `They heard: "%s".`
	notHeardText = ` They did not hear: "%s".`
)

func bargeIn(st ConversationState) bool {
	return st.Owner == ownerPhone || st.Route == routeHeadphones || st.Input == inputHeadphones || st.Route == routeSpeaker && st.Echo && st.SpeakerBarge
}

func cancelEcho(st ConversationState) bool {
	return st.Owner != ownerPhone && st.Route == routeSpeaker && st.Input == inputMac && st.SpeakerBarge
}

func onEchoRoute(st ConversationState) bool {
	return st.Owner != ownerPhone && st.Route == routeSpeaker && st.Input != inputHeadphones
}

func micOpen(st ConversationState) bool {
	if st.Paused || st.Muted {
		return false
	}
	switch st.Phase {
	case convWaiting, convListening:
		return true
	case convSending:
		return st.SendAt != ""
	case convSpeaking:
		return st.Barge
	}
	return false
}

func normalized(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !isWordRune(r) })
	return strings.Join(words, " ")
}

func isStopWord(text string) bool {
	return slices.Contains(stopWords, normalized(text))
}

func isCancelWord(text string) bool {
	return slices.Contains(cancelWords, normalized(text))
}

const (
	modeMute  = "mute"
	modeQuiet = "quiet"
	modeSpeak = "speak"
)

func modeWord(text string) string {
	switch n := normalized(text); {
	case slices.Contains(muteWords, n):
		return modeMute
	case slices.Contains(quietWords, n):
		return modeQuiet
	case slices.Contains(speakWords, n):
		return modeSpeak
	}
	return ""
}

func isYesWord(text string) bool {
	return slices.Contains(yesWords, normalized(text))
}

func wordCount(text string) int {
	return len(strings.FieldsFunc(text, func(r rune) bool { return !isWordRune(r) }))
}

func splitSentences(text string) []string {
	var out []string
	var cur []rune
	runes := []rune(strings.TrimSpace(text))
	for i, r := range runes {
		cur = append(cur, r)
		end := strings.ContainsRune(".!?…", r) && (i+1 == len(runes) || unicode.IsSpace(runes[i+1]))
		if end {
			if s := strings.TrimSpace(string(cur)); s != "" {
				out = append(out, s)
			}
			cur = nil
		}
	}
	if s := strings.TrimSpace(string(cur)); s != "" {
		out = append(out, s)
	}
	return out
}

func heardSplit(text string, position, total time.Duration) (heard, notHeard string) {
	sentences := splitSentences(text)
	if len(sentences) == 0 {
		return "", ""
	}
	if total <= 0 {
		return "", strings.Join(sentences, " ")
	}
	all := 0
	for _, s := range sentences {
		all += len([]rune(s)) + 1
	}
	frac := float64(position) / float64(total)
	var h, n []string
	seen := 0
	for _, s := range sentences {
		mid := float64(seen) + float64(len([]rune(s))+1)/2
		seen += len([]rune(s)) + 1
		if mid/float64(all) <= frac {
			h = append(h, s)
		} else {
			n = append(n, s)
		}
	}
	return strings.Join(h, " "), strings.Join(n, " ")
}

func interruptLine(text string, position, total time.Duration) string {
	heard, notHeard := heardSplit(text, position, total)
	line := heardSpoken
	if heard == "" {
		line += " They heard nothing of it."
	} else {
		line += " " + fmt.Sprintf(heardPrefix, heard)
	}
	if notHeard != "" {
		line += fmt.Sprintf(notHeardText, notHeard)
	}
	return line
}
