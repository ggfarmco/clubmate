package docrender

import (
	"bytes"
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

const MaxAskQuestions = 8

type AskOptions struct {
	Path    string
	Allowed func(abs string) bool
	Excerpt func(src, ref string, from, to int) (Excerpt, error)
	Board   func(abs string, width, height, maxBytes int) (Board, error)
}

type Board struct {
	PNG    []byte
	Broken int
}

type Excerpt struct {
	Path   string
	Abs    string
	Commit string
	From   int
	Lines  []string
}

type AskDoc struct {
	Title     string
	Body      string
	Blocks    []AskBlock
	Questions []AskQuestion
	Figures   []AskFigure
	Excerpts  []AskExcerpt
	Warnings  []string
}

type AskBlock struct {
	ID    string
	Kind  string
	Quote string
	Label string
}

type AskQuestion struct {
	ID      string
	Number  int
	Header  string
	Text    string
	Kind    string
	About   string
	Block   string
	Options []AskOption
}

type AskOption struct {
	Label       string
	Description string
	Recommended bool
}

type AskFigure struct {
	ID      string
	Ref     string
	Number  int
	Label   string
	Kind    string
	Title   string
	Caption string
	Block   string
	Chart   *AskChart
}

type AskChart struct {
	Type       string      `json:"type"`
	Unit       string      `json:"unit,omitempty"`
	Series     []string    `json:"series"`
	Categories []string    `json:"categories"`
	Values     [][]float64 `json:"values"`
}

type AskExcerpt struct {
	ID      string
	Title   string
	Block   string
	Path    string
	Abs     string
	Ref     string
	Commit  string
	From    int
	To      int
	Lines   []string
	Missing string
	Reason  string
}

type AskError struct {
	Problems []string
}

func (e *AskError) Error() string {
	return "the ask doc has problems:\n- " + strings.Join(e.Problems, "\n- ")
}

func ParseAsk(src []byte, opts AskOptions) (AskDoc, error) {
	if len(src) > MaxAskBytes {
		return AskDoc{}, &AskError{Problems: []string{fmt.Sprintf("the file is %d bytes; the limit is %d", len(src), MaxAskBytes)}}
	}
	root, err := html.Parse(bytes.NewReader(src))
	if err != nil {
		return AskDoc{}, &AskError{Problems: []string{"the HTML cannot be parsed: " + err.Error()}}
	}
	return newAskParser(src, root, opts).run(root)
}
