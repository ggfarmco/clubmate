package main

import (
	"hash/fnv"
	"slices"
	"strconv"
)

func (q *askingSection) dropQuestion() {
	q.Asks, q.Question, q.QuestionID, q.MayAsk = false, "", "", false
}

func (q *askingSection) askInText(text, id string) {
	q.Asks, q.Question, q.QuestionID = true, text, id
}

func questionID(turn int, entries []*entry) string {
	id := ""
	for _, en := range slices.Backward(entries) {
		if en.Kind == entryAgent {
			id = en.ID
			break
		}
	}
	return strconv.Itoa(turn) + "-" + id
}

func (r record) askedID() string {
	switch {
	case !r.Asks || r.Question == "":
		return ""
	case r.QuestionID != "":
		return r.QuestionID
	}
	h := fnv.New64a()
	h.Write([]byte(r.Question))
	return "text-" + strconv.FormatUint(h.Sum64(), 36)
}
