package agentsapi

import (
	"strconv"
	"strings"
)

const (
	AskOther    = "Other…"
	AskAnswer   = "Your answer"
	AskSend     = "Send"
	AskSendSome = "Send {n} of {all}"
	AskNext     = "Next"
	AskHeading  = "A question"
	AskChange   = "change"

	AskInDoc             = "Ask in a doc"
	AskInDocHelp         = "Claude asks these {n} again in a doc, with the diff and the numbers."
	AskInDocHelpOne      = "Claude asks this again in a doc, with the diff and the numbers."
	AskInDocAnswered     = "Your answer to {title} goes with it"
	AskInDocAnsweredMany = "Your answers to {title} go with it"

	AskCountToken = "{n}"

	askLead = "Please answer the following questions."
)

type AskDocWords struct {
	Label        string
	Help         string
	HelpAnswered string
	HelpMany     string
}

func AskDocButtonWords(questions int) AskDocWords {
	help := AskInDocHelp
	if questions == 1 {
		help = AskInDocHelpOne
	}
	return AskDocWords{
		Label:        AskInDoc,
		Help:         strings.ReplaceAll(help, AskCountToken, strconv.Itoa(questions)),
		HelpAnswered: AskInDocAnswered,
		HelpMany:     AskInDocAnsweredMany,
	}
}

func AskLead(message string, fieldsHaveText bool) string {
	message = strings.TrimSpace(message)
	if fieldsHaveText && message == askLead {
		return ""
	}
	return message
}
