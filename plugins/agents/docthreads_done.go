package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/docthreads"
)

const (
	maxDoneText = 2000
	doneNote    = "The person sees your answer under the passage. Go on with your other work, if you have any."
)

var (
	requestID      = regexp.MustCompile(`^[eb]_[A-Za-z0-9_-]{1,64}$`)
	errDoneSession = errors.New("only an agent session ends a document request")
	errDoneRequest = errors.New("invalid_params: request is the id from the first line of the document request")
	errDoneText    = fmt.Errorf("invalid_params: text is your answer to the person, 1 to %d characters", maxDoneText)
)

type doneArgs struct {
	Request string `json:"request"`
	Text    string `json:"text"`
}

type doneReply struct {
	Note string `json:"note"`
}

// threadDone hears from the author that a request is complete.
type threadDone struct{ threads *docthreads.Service }

func (t threadDone) command(ctx context.Context, cmd pluginsdk.CommandRun, args doneArgs) (any, error) {
	if !cmd.Agent || cmd.Caller == "" {
		return nil, errDoneSession
	}
	if !requestID.MatchString(args.Request) {
		return nil, errDoneRequest
	}
	if strings.TrimSpace(args.Text) == "" || utf8.RuneCountInString(args.Text) > maxDoneText {
		return nil, errDoneText
	}
	if err := t.threads.Done(ctx, cmd.WorkspaceID, cmd.Caller, args.Request, args.Text); err != nil {
		return nil, err
	}
	return doneReply{Note: doneNote}, nil
}
