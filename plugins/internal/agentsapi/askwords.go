package agentsapi

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	AskOther    = "Other"
	AskAnswer   = "Your answer"
	AskSend     = "Send"
	AskSendSome = "Send {n} of {all}"
	AskNext     = "Next"
	AskHeading  = "A question"
	AskChange   = "change"

	AskInDoc             = "Ask in a doc"
	AskInDocHelp         = "{agent} asks these {n} again in a doc, with the diff and the numbers."
	AskInDocHelpOne      = "{agent} asks this again in a doc, with the diff and the numbers."
	AskInDocAnswered     = "Your answer to {title} goes with it"
	AskInDocAnsweredMany = "Your answers to {title} go with it"

	AskCountToken = "{n}"
	AskAgentToken = "{agent}"

	// AskSeveral is the message of a card with several questions. The card leaves it out when each question has its own text.
	AskSeveral = "Please answer the following questions."
)

type AskDocWords struct {
	Label        string
	Help         string
	HelpAnswered string
	HelpMany     string
}

// InAgentName puts the name of the agent of the session in a text of a question or of an ask doc.
func InAgentName(text, agent string) string {
	return strings.ReplaceAll(text, AskAgentToken, agent)
}

func AskDocWordsOf(agent string, questions int) AskDocWords {
	help := AskInDocHelp
	if questions == 1 {
		help = AskInDocHelpOne
	}
	return AskDocWords{
		Label:        AskInDoc,
		Help:         strings.ReplaceAll(InAgentName(help, agent), AskCountToken, strconv.Itoa(questions)),
		HelpAnswered: AskInDocAnswered,
		HelpMany:     AskInDocAnsweredMany,
	}
}

func AskLead(message string, fieldsHaveText bool) string {
	message = strings.TrimSpace(message)
	if fieldsHaveText && message == AskSeveral {
		return ""
	}
	return message
}

const (
	PersonTakeBack = "Take back"

	personClock = "15:04"
	personDay   = "Jan 2 15:04"

	personWaits     = "Waiting for @%s since %s"
	personReplied   = "@%s replied at %s"
	personTakenBack = "The question to @%s was taken back"
	personGone      = "@%s is no longer here"

	personYouReplied  = "You replied at %s"
	personYouTookBack = "You took this question back."
	personTheyTook    = "%s took this question back."
	personRepliedTo   = "%s replied to %s"
	personRepliedYou  = "%s replied"
)

// PersonLine says how a question to a person stands: on the session, on the page of the question and on the card.
// The time is in the zone of now.
func PersonLine(q Question, now time.Time) string {
	switch q.State {
	case QuestionOpen:
		return fmt.Sprintf(personWaits, q.Handle, personTime(q.At, now))
	case QuestionAnswered, QuestionClosed:
		return fmt.Sprintf(personReplied, q.Handle, personTime(q.Ended, now))
	case QuestionWithdrawn:
		return fmt.Sprintf(personTakenBack, q.Handle)
	case QuestionReturned:
		return fmt.Sprintf(personGone, q.Handle)
	}
	return ""
}

// PersonEnd is the heading of the page of a question that ended, for the reader. Name is the one who was asked, and asker the one who
// asked. An answer to a session came to the reader in its place.
func PersonEnd(q Question, reader, name, asker string, now time.Time) string {
	asked := reader == q.To
	switch {
	case q.Answers() && asked:
		return fmt.Sprintf(personYouReplied, personTime(q.Ended, now))
	case q.Answers() && q.From.Session != "":
		return fmt.Sprintf(personRepliedTo, name, asker)
	case q.Answers():
		return fmt.Sprintf(personRepliedYou, name)
	case q.State == QuestionWithdrawn && asked:
		return fmt.Sprintf(personTheyTook, asker)
	case q.State == QuestionWithdrawn:
		return personYouTookBack
	}
	return PersonLine(q, now) + "."
}

func personTime(at, now time.Time) string {
	at = at.In(now.Location())
	if at.Format(time.DateOnly) == now.Format(time.DateOnly) {
		return at.Format(personClock)
	}
	return at.Format(personDay)
}

const (
	personAnswerPrompt = "[Clubmate] @%s answered your question.\n\nYou asked: %s\n\nTheir answer: %s\n\nThis is advice, not an approval of the owner."
	personBackPrompt   = "[Clubmate] The question to @%s was taken back. Go on without it or ask another person.\n\nYou asked: %s"
	personGonePrompt   = "[Clubmate] @%s is no longer here. Go on without the answer or ask another person.\n\nYou asked: %s"
)

// PersonPrompt is what the session that asked gets when its question ends.
func PersonPrompt(q Question) string {
	switch q.State {
	case QuestionAnswered, QuestionClosed:
		return fmt.Sprintf(personAnswerPrompt, q.Handle, q.Text, q.Answer)
	case QuestionWithdrawn:
		return fmt.Sprintf(personBackPrompt, q.Handle, q.Text)
	case QuestionReturned:
		return fmt.Sprintf(personGonePrompt, q.Handle, q.Text)
	}
	return ""
}

// PersonNews is the title and the text of the notification about the end of a question.
func PersonNews(q Question) (title, text string) {
	if q.State == QuestionReturned {
		return fmt.Sprintf(personGone, q.Handle), q.Text
	}
	return "@" + q.Handle + " replied", q.Answer
}

const (
	personYouRead  = "Read only until you answer"
	personTheyRead = "Read only until they answer"
)

// PersonAccess says how long the document of an open question can be read, to the one who was asked and to the one who asked.
func PersonAccess(q Question, reader string) string {
	if reader == q.To {
		return personYouRead
	}
	return personTheyRead
}

const askedTitle = "%s asks you"

// AskedTitle names who asks: the title of the notification and of the page that the asked person gets.
func AskedTitle(asker string) string {
	return fmt.Sprintf(askedTitle, asker)
}
