package main

import (
	"slices"
	"strconv"

	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

type elicitLabels struct {
	Other         string `json:"other"`
	Answer        string `json:"answer"`
	Send          string `json:"send"`
	Skip          string `json:"skip"`
	SkipHint      string `json:"skipHint"`
	SkipHintShort string `json:"skipHintShort"`
	Next          string `json:"next"`
	Back          string `json:"back"`
	Skipped       string `json:"skipped"`
	Cancelled     string `json:"cancelled"`
	Answered      string `json:"answered"`
	Open          string `json:"open"`

	AskDoc                 string `json:"askDoc,omitempty"`
	AskDocHelp             string `json:"askDocHelp,omitempty"`
	AskDocHelpOne          string `json:"askDocHelpOne,omitempty"`
	AskDocHelpAnswered     string `json:"askDocHelpAnswered,omitempty"`
	AskDocHelpAnsweredMany string `json:"askDocHelpAnsweredMany,omitempty"`
	Asked                  string `json:"asked,omitempty"`
	AnswersGoOne           string `json:"answersGoOne,omitempty"`
	AnswersGoFew           string `json:"answersGoFew,omitempty"`
	AnswersGoMany          string `json:"answersGoMany,omitempty"`
	Writing                string `json:"writing,omitempty"`
	NoDoc                  string `json:"noDoc,omitempty"`
	AskAgain               string `json:"askAgain,omitempty"`
	AnswerHere             string `json:"answerHere,omitempty"`
	AnsweringHere          string `json:"answeringHere,omitempty"`
	Saved                  string `json:"saved,omitempty"`
}

var formLabels = elicitLabels{
	Other:         agentsapi.AskOther,
	Answer:        agentsapi.AskAnswer,
	Send:          agentsapi.AskSend,
	Skip:          "Skip",
	SkipHint:      "Skip answers “none of these” and ends the turn",
	SkipHintShort: "Skip ends the turn",
	Next:          agentsapi.AskNext,
	Back:          "Back",
	Skipped:       "Skipped",
	Cancelled:     "Cancelled",
	Answered:      "Answered",
	Open:          "Open",

	AskDoc:                 agentsapi.AskInDoc,
	AskDocHelp:             agentsapi.AskInDocHelp,
	AskDocHelpOne:          agentsapi.AskInDocHelpOne,
	AskDocHelpAnswered:     agentsapi.AskInDocAnswered,
	AskDocHelpAnsweredMany: agentsapi.AskInDocAnsweredMany,
	Asked:                  "Asked for a doc",
	AnswersGoOne:           "{n} answer goes with it",
	AnswersGoFew:           "{n} answers go with it",
	AnswersGoMany:          "{n} answers go with it",
	Writing:                "{agent} is writing the doc",
	NoDoc:                  "No doc came · {agent} ended its turn without one",
	AskAgain:               agentsapi.AskDocAgain,
	AnswerHere:             agentsapi.AskDocHere,
	AnsweringHere:          "Answering here",
	Saved:                  "Your answer is saved.",
}

func sentLabels(agent string) *elicitLabels {
	l := formLabels
	for _, text := range []*string{&l.AskDocHelp, &l.AskDocHelpOne, &l.Writing, &l.NoDoc} {
		*text = agentsapi.InAgentName(*text, agent)
	}
	return &l
}

func (el elicitation) asked() []elicitField {
	return slices.DeleteFunc(slices.Clone(el.Fields), func(f elicitField) bool { return isCustom(el.Fields, f) })
}

func (el elicitation) firstQuestion() (string, int) {
	fields := el.asked()
	if len(fields) == 0 || fields[0].Description == "" {
		return "", 0
	}
	if !isChoice(fields[0]) && agentsapi.AskLead(el.Message, fieldsAsk(fields)) != "" {
		return "", 0
	}
	return fields[0].Description, len(fields) - 1
}

// asks is the question in one line. Several questions show the first one and how many more there are.
func (el elicitation) asks() string {
	first, more := el.firstQuestion()
	if agentsapi.AskLead(el.Message, fieldsAsk(el.asked())) != "" || first == "" {
		first, more = el.Message, 0
	}
	line := texts.FirstLine(first)
	if more > 0 {
		line += " +" + strconv.Itoa(more)
	}
	return line
}

func fieldsAsk(fields []elicitField) bool {
	return !slices.ContainsFunc(fields, func(f elicitField) bool { return f.Description == "" })
}
