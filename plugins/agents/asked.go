package main

import (
	"hash/fnv"
	"slices"
	"strconv"
	"time"
)

func (q *askingSection) dropQuestion() {
	q.Asks, q.Question, q.QuestionID, q.QuestionAt, q.MayAsk = false, "", "", time.Time{}, false
}

func (q *askingSection) askInText(text, id string, at time.Time) {
	q.Asks, q.Question, q.QuestionID, q.QuestionAt = true, text, id, at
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
