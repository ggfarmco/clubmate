package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProposedKind(t *testing.T) {
	board := []string{kindCard, kindTask, kindSession}
	noBoard := []string{kindTask, kindSession}
	for _, tc := range []struct {
		text  string
		kinds []string
		want  string
	}{
		{"does it build?", board, kindSession},
		{"собирается?  \n", board, kindSession},
		{"собирается？", board, kindSession},
		{"(он спросил «собирается?»)", board, kindSession},
		{"how does it build", board, kindSession},
		{"What now", board, kindSession},
		{"why, though", board, kindSession},
		{"  Как это собрать", board, kindSession},
		{"«Почему упало» посмотри", board, kindSession},
		{"зачем\nнам это", board, kindSession},
		{"how", board, kindCard},
		{"how-to page for boards", board, kindCard},
		{"however it builds", board, kindCard},
		{"какой-то фон у строки", board, kindCard},
		{"why2 is a name", board, kindCard},
		{"почини ссылку https://x.dev/?a=1 в шапке", board, kindCard},
		{"fix the header", board, kindCard},
		{"", board, kindCard},
		{"fix the header", noBoard, kindTask},
		{"", noBoard, kindTask},
		{"does it build?", noBoard, kindSession},
		{"does it build?", []string{kindCard, kindTask}, kindCard},
		{"fix the header", []string{kindSession}, kindSession},
		{"fix the header", nil, ""},
	} {
		assert.Equal(t, tc.want, propose(tc.text, tc.kinds), "%q %v", tc.text, tc.kinds)
	}
}
