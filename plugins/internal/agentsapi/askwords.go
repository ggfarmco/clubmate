package agentsapi

import (
	"strconv"
	"strings"
	"unicode"
)

const askLead = "Please answer the following questions."

type AskWords struct {
	Other    string
	Answer   string
	Send     string
	Next     string
	Asks     string
	Change   string
	SendSome string
	Picked   string
	Multi    string
	Reply    string
	Yours    string

	russian bool
}

var (
	askEnglish = AskWords{
		Other: "Other…", Answer: "Your answer", Send: "Send", Next: "Next", Asks: "A question", Change: "change",
		SendSome: "Send {n} of {all}", Picked: "{n} picked", Multi: "pick any", Reply: "Answer", Yours: "your answer",
	}
	askRussian = AskWords{
		Other: "Другое…", Answer: "Ваш ответ", Send: "Отправить", Next: "Далее", Asks: "Вопрос", Change: "изменить",
		SendSome: "Отправить {n} из {all}", Picked: "Выбрано {n}", Multi: "можно несколько", Reply: "Ответить", Yours: "ваш ответ", russian: true,
	}
)

func AskWordsIn(russian bool) AskWords {
	if russian {
		return askRussian
	}
	return askEnglish
}

func AskWordsOf(send string) AskWords {
	return AskWordsIn(send == askRussian.Send)
}

func (w AskWords) Questions(n int) string {
	word := "questions"
	switch {
	case !w.russian && n == 1:
		word = "question"
	case !w.russian:
	case n%100 >= 11 && n%100 <= 14:
		word = "вопросов"
	case n%10 == 1:
		word = "вопрос"
	case n%10 >= 2 && n%10 <= 4:
		word = "вопроса"
	default:
		word = "вопросов"
	}
	return strconv.Itoa(n) + " " + word
}

func AskLead(message string, fieldsHaveText bool) string {
	message = strings.TrimSpace(message)
	if fieldsHaveText && message == askLead {
		return ""
	}
	return message
}

func MostlyCyrillic(texts ...string) bool {
	var cyrillic, latin int
	for _, s := range texts {
		for _, r := range s {
			switch {
			case unicode.Is(unicode.Cyrillic, r):
				cyrillic++
			case unicode.Is(unicode.Latin, r):
				latin++
			}
		}
	}
	return cyrillic > latin
}
