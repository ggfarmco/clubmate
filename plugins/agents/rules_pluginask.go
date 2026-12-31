package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

const (
	askNoSession  = "this session is gone"
	askClosed     = "this session is closed"
	askJob        = "a session of a cron job, a trigger, a graph run or a night run can't ask for this: nobody is there to answer"
	askCard       = "a session of a Factory card, or one below it, can't ask for this: only a session the user talks to can"
	askChild      = "a child session can't ask for this: tell the session that started you to ask the user"
	askService    = "a service session, a gate reviewer or an aside can't ask for this: only a session the user talks to can"
	askSaidNo     = "the user said no to this. Do not ask again until the user writes about it"
	askCallID     = "ask-"
	askCaptionKey = "caption"
)

var (
	errAskArgs   = errors.New("session, request, kind, title, text and at least two options with an id and a label are required")
	errAskOwner  = errors.New("only the owner of this computer answers this request")
	errAskOnCard = errors.New("only the user answers this request, on its card")
)

type pluginAsk struct {
	Entry   string    `json:"entry"`
	Request string    `json:"request"`
	Plugin  string    `json:"plugin"`
	Kind    string    `json:"kind"`
	Title   string    `json:"title"`
	At      time.Time `json:"at"`
	Answer  string    `json:"answer,omitempty"`
	Gone    bool      `json:"gone,omitempty"`
}

type movedAsk struct {
	ask    pluginAsk
	params json.RawMessage
}

type askFacts struct {
	Closed   bool
	Job      bool
	Card     bool
	Child    bool
	Service  bool
	Declined bool
}

func askRefusal(f askFacts) string {
	switch {
	case f.Closed:
		return askClosed
	case f.Job:
		return askJob
	case f.Card:
		return askCard
	case f.Service:
		return askService
	case f.Child:
		return askChild
	case f.Declined:
		return askSaidNo
	}
	return ""
}

func mayAnswerAsk(via string, agent bool, caller string) bool {
	return via == remotePlugin && !agent && caller == ""
}

func checkAsk(args agentsapi.PluginAskArgs) error {
	unnamed := slices.ContainsFunc(args.Options, func(o agentsapi.AskOption) bool { return o.ID == "" || o.Label == "" })
	if args.Session == "" || args.Request == "" || args.Kind == "" || args.Title == "" || args.Text == "" || len(args.Options) < 2 || unnamed {
		return errAskArgs
	}
	return nil
}

func (p pluginAsk) open() bool {
	return p.Answer == "" && !p.Gone
}

func (p pluginAsk) sort() string {
	return p.Plugin + "/" + p.Kind
}

func (p pluginAsk) summary() *pendingSummary {
	return &pendingSummary{Kind: entryPermission, Text: clipRunes(p.Title, summaryRunes), At: p.At}
}

func (r record) openAsks() []pluginAsk {
	if r.closed() {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(r.PluginAsks), func(p pluginAsk) bool { return !p.open() })
}

func (r record) askWaits() bool {
	return len(r.openAsks()) > 0
}

func (r record) openAsk(entry string) (pluginAsk, bool) {
	asks := r.openAsks()
	i := slices.IndexFunc(asks, func(p pluginAsk) bool { return p.Entry == entry })
	if i < 0 {
		return pluginAsk{}, false
	}
	return asks[i], true
}

func (r record) askByRequest(plugin, request string) (pluginAsk, bool) {
	i := slices.IndexFunc(r.PluginAsks, func(p pluginAsk) bool { return p.Plugin == plugin && p.Request == request })
	if i < 0 {
		return pluginAsk{}, false
	}
	return r.PluginAsks[i], true
}

func (r record) askReply(p pluginAsk) agentsapi.PluginAskReply {
	out := agentsapi.PluginAskReply{State: agentsapi.AskWaiting, Answer: p.Answer, Session: r.ID, Agent: r.Agent}
	switch {
	case p.Answer != "":
		out.State = agentsapi.AskAnswered
	case p.Gone || r.closed():
		out.State = agentsapi.AskGone
	}
	return out
}

func withAsk(asks []pluginAsk, ask pluginAsk) []pluginAsk {
	out := slices.Clone(asks)
	if i := slices.IndexFunc(out, func(p pluginAsk) bool { return p.Plugin == ask.Plugin && p.Request == ask.Request }); i >= 0 {
		out[i] = ask
		return out
	}
	return append(out, ask)
}

func withoutAsk(asks []pluginAsk, ask pluginAsk) []pluginAsk {
	return slices.DeleteFunc(slices.Clone(asks), func(p pluginAsk) bool { return p.Plugin == ask.Plugin && p.Request == ask.Request })
}

func askParams(args agentsapi.PluginAskArgs) (json.RawMessage, error) {
	input := map[string]string{"command": args.Text}
	if args.Caption != "" {
		input[askCaptionKey] = args.Caption
	}
	call, err := json.Marshal(secretCall{ToolCallID: askCallID + args.Request, Title: args.Title, Kind: "other", RawInput: input})
	if err != nil {
		return nil, err
	}
	options := make([]harness.PermissionOption, 0, len(args.Options))
	for _, o := range args.Options {
		options = append(options, harness.PermissionOption{OptionID: o.ID, Name: o.Label, Kind: o.Kind})
	}
	return json.Marshal(harness.PermissionRequest{ToolCall: call, Options: options})
}

func rejects(options []harness.PermissionOption, id string) bool {
	i := slices.IndexFunc(options, func(o harness.PermissionOption) bool { return o.OptionID == id })
	return i >= 0 && strings.HasPrefix(options[i].Kind, rejectPrefix)
}
