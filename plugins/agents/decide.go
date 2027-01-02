package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	flowPermission = "permission"
	flowQuestion   = "question"
	flowAskDoc     = "askDoc"
	flowConnect    = "connect"
	flowLand       = "land"
	flowRun        = "run"
	flowText       = "text"
	flowBrowser    = "browser"
	flowTrust      = "trust"
	flowGate       = "gate"
	flowCap        = "cap"
	flowCard       = "card"
	flowJoin       = "request"
	flowEntry      = "entry"
	flowOther      = "other"
	flowOpenItems  = "openItems"

	flowNeedsPart   = "needs"
	flowAskPart     = "ask/"
	flowBrowserPart = "browser/"
	flowTrustLead   = "trust/"
	flowRunLead     = "run/"
	flowOpenLead    = "open/"
)

type flowStep struct {
	Answered bool
	Key      string
	RowKey   string // the key of the row that shows this request, when that is the row of a card
	Kind     string
	Session  string
	Request  string
	Since    time.Time
	Home     string
	Entry    *needEntry
	Need     *runNeed
	Row      sessionInfo
}

func flowSteps(infos []sessionInfo, current string) []flowStep {
	cards, talks := map[string]sessionInfo{}, map[string]bool{}
	for _, info := range infos {
		if talk := info.talkSession(); talk != "" {
			talks[talk] = true
		}
		if info.waits() && info.Kind == kindCard && info.askedBy != "" {
			cards[info.askedBy] = info
		}
	}
	rows := slices.DeleteFunc(slices.Clone(infos), func(info sessionInfo) bool { return !info.waits() || talks[info.ID] })
	slices.SortStableFunc(rows, func(x, y sessionInfo) int {
		return cmp.Or(compareSince(needSince(x), needSince(y)), cmp.Compare(x.ID, y.ID))
	})
	var out []flowStep
	asked := map[string]bool{}
	for _, info := range rows {
		if info.Kind != "" {
			continue
		}
		for _, st := range sessionSteps(info, current) {
			if !onlyOnCard(st, cards[info.ID].entry) {
				asked[info.ID], asked[st.Key] = true, true
			}
		}
	}
	for _, info := range rows {
		switch info.Kind {
		case kindCard:
			if st, ok := cardStep(info, asked); ok {
				out = append(out, st)
			}
		case kindRun:
			out = append(out, runStep(info))
		case kindGate:
			out = append(out, flowStep{Key: flowTrustLead + info.ID, Kind: flowTrust, Request: info.ID, Since: needSince(info), Row: info})
		default:
			for _, st := range sessionSteps(info, current) {
				if onlyOnCard(st, cards[info.ID].entry) {
					continue
				}
				out = append(out, st.askedBy(cards[info.ID]))
			}
		}
	}
	return out
}

// askedBy adds the card that asks through this session.
func (st flowStep) askedBy(card sessionInfo) flowStep {
	st.Entry = card.entry
	if e := st.Entry; e != nil && (e.Request == "" || e.Request == st.Request) {
		st.RowKey = waitingKey(card)
	}
	return st
}

// needsKey is the needsKey of the row in the Inbox that this step answers.
func (st flowStep) needsKey() string { return cmp.Or(st.RowKey, st.Key) }

// rowKeyOf is the key of the card's row that shows a request of this session. A row of the session itself has the key that a client knows.
func rowKeyOf(infos []sessionInfo, session, request string) string {
	for _, st := range flowSteps(infos, "") {
		if st.Session == session && st.Request == request {
			return st.RowKey
		}
	}
	return ""
}

func onlyOnCard(st flowStep, e *needEntry) bool {
	return e != nil && e.Doc == agentsapi.AskWaitNone && (st.Kind == flowOther || st.Kind == flowText)
}

// cardStepOf gives the request of a card that the user can answer on the page of the decisions. A card with no such request opens in its own plugin.
func cardStepOf(steps []flowStep, card string) (flowStep, bool) {
	i := slices.IndexFunc(steps, func(st flowStep) bool {
		return st.Entry != nil && st.Entry.ID == card && !slices.Contains([]string{flowCard, flowEntry, flowOther}, st.Kind)
	})
	if i < 0 {
		return flowStep{}, false
	}
	return steps[i], true
}

func cardStepKey(steps []flowStep, request string) string {
	if request == "" {
		return ""
	}
	key := ""
	for _, st := range steps {
		switch {
		case st.Entry == nil || st.Entry.FactoryRequest != request:
		case st.Entry.Request == "" || st.Request == st.Entry.Request || st.Request == request:
			return st.Key
		case key == "":
			key = st.Key
		}
	}
	return key
}

func sessionSteps(info sessionInfo, current string) []flowStep {
	step := func(kind, part, request string) flowStep {
		return flowStep{Key: info.ID + "/" + part, Kind: kind, Session: info.ID, Request: request, Since: needSince(info), Row: info}
	}
	var out []flowStep
	for _, id := range flowRequests(info) {
		out = append(out, step(flowKindOf(*info.record, id), id, id))
	}
	if info.browserWaits() {
		out = append(out, step(flowBrowser, flowBrowserPart+strconv.FormatInt(info.BrowserUntil.Unix(), 10), ""))
	}
	if id := info.askedID(); id != "" {
		if text := step(flowText, flowAskPart+id, id); len(out) == 0 || text.Key == current {
			return append(out, text)
		}
	}
	if len(out) == 0 {
		return []flowStep{step(flowOther, flowNeedsPart, "")}
	}
	return out
}

// askedKey is the key of a question that stands in the text of a session.
func askedKey(session, id string) string {
	return session + "/" + flowAskPart + id
}

func flowRequests(info sessionInfo) []string {
	ids := slices.DeleteFunc(slices.Clone(info.Pending), func(id string) bool { return info.AsksParent && asksInTurn(id) })
	slices.SortStableFunc(ids, func(x, y string) int { return cmp.Compare(turnNumber(x), turnNumber(y)) })
	return slices.Compact(ids)
}

func asksInTurn(id string) bool {
	return strings.HasPrefix(id, entryPermission+"-") || strings.HasPrefix(id, entryElicitation+"-")
}

func turnNumber(id string) int {
	if !asksInTurn(id) {
		return 0
	}
	n, _ := strconv.Atoi(id[strings.LastIndexByte(id, '-')+1:])
	return n
}

func flowKindOf(rec record, id string) string {
	switch {
	case strings.HasPrefix(id, entryPermission+"-"):
		return flowPermission
	case strings.HasPrefix(id, entryElicitation+"-"):
		return flowQuestion
	case slices.Contains(rec.AskDocs, id):
		return flowAskDoc
	case slices.Contains(rec.connectIDs(), id):
		return flowConnect
	case slices.Contains(rec.gateRequests(), id), rec.Task != nil && slices.Contains(rec.Task.requests(), id):
		return flowLand
	}
	return flowOther
}

func runStep(info sessionInfo) flowStep {
	n := info.need
	return flowStep{
		Key:     flowRunLead + strings.Join([]string{n.Run, n.Request, strconv.Itoa(n.Move)}, "/"),
		Kind:    flowRun,
		Request: n.Request,
		Since:   needSince(info),
		Need:    n,
		Row:     info,
	}
}

func cardStep(info sessionInfo, asked map[string]bool) (flowStep, bool) {
	e := info.entry
	st := flowStep{Kind: flowEntry, Request: e.FactoryRequest, Session: e.Session, Since: needSince(info), Home: info.Home, Entry: e, Row: info}
	st.Key = agentsapi.NeedKey(info.Home, *e)
	if info.Home != factoryPlugin {
		return st, true
	}
	switch e.Kind {
	case agentsapi.DecideGate, agentsapi.DecideGivenBack:
		if e.FactoryRequest != "" {
			st.Kind = flowGate
		}
	case agentsapi.DecideCap:
		if e.FactoryRequest != "" {
			st.Kind = flowCap
		}
	case agentsapi.DecideQuestion:
		if asked[e.Session+"/"+e.Request] || e.Request == "" && asked[e.Session] {
			return flowStep{}, false
		}
		st.Kind = flowCard
	}
	return st, true
}

func openSteps(infos []sessionInfo) []flowStep {
	var out []flowStep
	for _, info := range infos {
		if info.Kind == "" && info.OpenCount > 0 {
			out = append(out, flowStep{Key: flowOpenLead + info.ID, Kind: flowOpenItems, Session: info.ID, Since: openSince(info), Row: info})
		}
	}
	slices.SortStableFunc(out, func(x, y flowStep) int { return cmp.Or(compareSince(x.Since, y.Since), cmp.Compare(x.Key, y.Key)) })
	return out
}
