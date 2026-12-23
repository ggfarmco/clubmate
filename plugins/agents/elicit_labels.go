package main

import (
	"slices"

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

var (
	labelsEnglish = elicitLabels{
		Other:         "Other…",
		Answer:        "Your answer",
		Send:          "Send",
		Skip:          "Skip",
		SkipHint:      "Skip answers “none of these” and ends the turn",
		SkipHintShort: "Skip ends the turn",
		Next:          "Next",
		Back:          "Back",
		Skipped:       "Skipped",
		Cancelled:     "Cancelled",
		Answered:      "Answered",
		Open:          "Open",

		AskDoc:                 "Ask in a doc",
		AskDocHelp:             "Claude asks these {n} again in a doc, with the diff and the numbers.",
		AskDocHelpOne:          "Claude asks this again in a doc, with the diff and the numbers.",
		AskDocHelpAnswered:     "Your answer to {title} goes with it",
		AskDocHelpAnsweredMany: "Your answers to {title} go with it",
		Asked:                  "Asked for a doc",
		AnswersGoOne:           "{n} answer goes with it",
		AnswersGoFew:           "{n} answers go with it",
		AnswersGoMany:          "{n} answers go with it",
		Writing:                "Claude is writing the doc",
		NoDoc:                  "No doc came · Claude ended its turn without one",
		AskAgain:               agentsapi.AskDocAgain,
		AnswerHere:             agentsapi.AskDocHere,
		AnsweringHere:          "Answering here",
		Saved:                  "Your answer is saved.",
	}
	labelsRussian = elicitLabels{
		Other:         "Другое…",
		Answer:        "Ваш ответ",
		Send:          "Отправить",
		Skip:          "Пропустить",
		SkipHint:      "«Пропустить» отвечает «ничего из этого» и завершает ход",
		SkipHintShort: "«Пропустить» завершает ход",
		Next:          "Далее",
		Back:          "Назад",
		Skipped:       "Пропущено",
		Cancelled:     "Отменено",
		Answered:      "Отвечено",
		Open:          "Открыть",

		AskDoc:                 "Спросить в документе",
		AskDocHelp:             "Claude задаст эти вопросы ещё раз в документе, с диффом и цифрами.",
		AskDocHelpOne:          "Claude задаст этот вопрос ещё раз в документе, с диффом и цифрами.",
		AskDocHelpAnswered:     "Ваш ответ на «{title}» уйдёт с ним",
		AskDocHelpAnsweredMany: "Ваши ответы на {title} уйдут с ним",
		Asked:                  "Запрошен документ",
		AnswersGoOne:           "{n} ответ уходит с ним",
		AnswersGoFew:           "{n} ответа уходят с ним",
		AnswersGoMany:          "{n} ответов уходят с ним",
		Writing:                "Claude пишет документ",
		NoDoc:                  "Документа нет · Claude закончил ход без него",
		AskAgain:               "Спросить снова",
		AnswerHere:             "Ответить здесь",
		AnsweringHere:          "Отвечаете здесь",
		Saved:                  "Ваш ответ сохранён.",
	}
)

func (el elicitation) labels() elicitLabels {
	if el.Labels != nil {
		return *el.Labels
	}
	return labelsFor(el)
}

func labelsFor(el elicitation) elicitLabels {
	texts := []string{el.Message}
	for _, f := range el.Fields {
		if isCustom(el.Fields, f) {
			continue
		}
		texts = append(texts, f.Title, f.Description)
		for _, o := range f.Options {
			texts = append(texts, o.Label, o.Description)
		}
	}
	if agentsapi.MostlyCyrillic(texts...) {
		return labelsRussian
	}
	return labelsEnglish
}

func fieldsAsk(fields []elicitField) bool {
	return !slices.ContainsFunc(fields, func(f elicitField) bool { return f.Description == "" })
}
