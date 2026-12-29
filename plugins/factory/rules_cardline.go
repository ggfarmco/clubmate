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
	lineShow   = "Show session"
	lineHide   = "Hide session"
	lineReview = "Review in session"
	lineOpen   = "Open session"

	needPermission = "permission"
	needAskDoc     = "askDoc"
	needConnect    = "connect"
	needLand       = "land"
	needTaskFailed = "failed"

	noOpenSession = "No open session"
	landingWord   = "Merge"
)

type lineInput struct {
	State  string
	Step   string
	Role   string
	Why    string
	Waits  string
	Listed bool
	Wait   string
	Mac    string
	Commit string
	Whom   string
	Remote bool
	Narrow bool
	Since  time.Time
	Back   time.Time
	Now    time.Time

	Session *CardSession
	Of      lineOwner
	Aside   bool
	Doc     *agentsapi.AskWait
	PR      *stateWords
	Parts   *stateWords
	Held    *lineWords
	Council *lineWords
	Talk    *lineTalk
	Vote    string
	Closing bool
	People  []string
	Asked   time.Time
}

type lineOwner struct {
	Step string
	Role string
}

type lineTalk struct {
	Words string
	At    time.Time
	Timer bool
}

type lineWords struct {
	Icon    string
	Tone    string
	Text    string
	Detail  string
	Button  string
	Primary bool
	People  bool
	Until   time.Time
	Total   time.Duration
}

func firstLine(in lineInput) lineWords {
	w := in.words()
	switch {
	case in.Session == nil || in.Mac != "" || w.Icon == agentsapi.TalkIcon:
		w.Button, w.Primary = "", false
	case w.Button == "":
		w.Button = lineShow
	}
	return w
}

func (in lineInput) asks() lineWords {
	in.Session, in.Council, in.Parts, in.PR, in.Held = nil, nil, nil, nil, nil
	return in.words()
}

func (s *CardSession) blocked() bool {
	return s != nil && s.Needs && slices.Contains([]string{needPermission, needConnect, needLand, needTaskFailed}, s.Kind)
}

func (in lineInput) words() lineWords {
	s := in.Session
	if in.Mac != "" {
		s = nil
	}
	switch {
	case in.Doc != nil && in.Mac == "" && !s.blocked():
		return in.doc(*in.Doc)
	case in.Talk != nil && !s.blocked() && !(s != nil && in.Aside):
		return in.talk(*in.Talk)
	case s != nil && s.Needs:
		return in.needs(*s)
	case len(in.People) > 0:
		return lineWords{Icon: "clock", Text: peopleWords(in.People), Detail: in.since(in.Asked), People: true}
	case in.Council != nil:
		return *in.Council
	case s != nil && s.Failure != "" && (in.State == stateWorking || in.State == stateBlocked):
		return lineWords{Icon: "exclamationmark.triangle", Tone: "danger", Text: joinRow(in.Step, "session failed"), Detail: s.Failure}
	case s != nil && s.Limit.After(in.Now) && in.State == stateWorking:
		in.State, in.Back = stateWaitsForLimit, s.Limit
	}
	if in.Held != nil {
		return *in.Held
	}
	if in.PR != nil {
		return in.pullRequest(*in.PR)
	}
	if in.Parts != nil {
		return in.parts(*in.Parts)
	}
	whom := cmp.Or(in.Whom, "you")
	switch in.State {
	case stateQueued:
		none := noOpenSession
		if in.Listed {
			none = ""
		}
		return lineWords{Icon: "clock", Text: joinRow(in.Step, "queued"), Detail: joinRow(in.Waits, in.elsewhere(none))}
	case stateCouncil:
		return lineWords{Icon: "play.circle", Text: "Experts at work", Detail: joinRow(in.Waits, in.elsewhere(""))}
	case stateWorking:
		return lineWords{Icon: "play.circle", Text: joinRow(in.Step, "working"), Detail: cmp.Or(in.elsewhere(""), joinRow(in.Vote, in.since(in.Since), in.more()))}
	case stateAsksYou:
		asks := "asks " + whom
		if in.Closing {
			asks = "suggests closing"
		}
		return lineWords{Icon: "questionmark.bubble", Tone: "warning", Text: joinRow(in.Role, asks), Detail: joinRow(in.since(in.Since), in.Wait, in.elsewhere(""))}
	case stateWaitsForApproval:
		return lineWords{Icon: "checkmark.seal", Tone: "warning", Text: joinRow(in.Step, in.approval()), Detail: joinRow(in.since(in.Since), in.Wait)}
	case stateWaitsForLimit:
		w := lineWords{Icon: "clock", Text: joinRow(in.Step, "at usage limit")}
		if !in.Back.IsZero() {
			w.Detail = "Resumes at " + whenText(in.Back, in.Now)
		}
		return w
	case stateBlocked:
		return lineWords{Icon: "exclamationmark.triangle", Tone: "danger", Text: joinRow(in.Step, "stuck"), Detail: cmp.Or(in.Why, "no reason given")}
	case stateCapReached:
		return lineWords{Icon: "exclamationmark.triangle", Tone: "danger", Text: joinRow(in.Step, "stuck"), Detail: joinRow(whyOutOfRounds, in.Why)}
	case stateDone:
		w := lineWords{Icon: "checkmark", Tone: "success", Text: "Done"}
		if in.Commit != "" {
			w.Detail = "Merged " + short(in.Commit)
		}
		if s == nil && !in.Remote {
			w.Detail = joinRow(w.Detail, "sessions closed")
		}
		return w
	}
	return lineWords{Icon: "minus.circle", Text: in.Why}
}

func (in lineInput) talk(t lineTalk) lineWords {
	line := lineWords{Icon: agentsapi.TalkIcon, Tone: "warning", Text: joinRow(in.Step, "Discussion open"), Detail: joinRow(agentsapi.AgeText(t.At, in.Now), t.Words)}
	if in.Narrow {
		line.Text, line.Detail = t.Words, agentsapi.TalkOpen(t.At, in.Now)
		if t.Timer {
			line.Detail = joinRow(line.Detail, "Timer paused")
		}
	}
	return line
}

func (in lineInput) pullRequest(w stateWords) lineWords {
	line := lineWords{Icon: iconPR, Tone: w.Tone, Text: w.line()}
	switch why, stuck := strings.CutPrefix(w.Reason, stuckWords("")); {
	case stuck:
		line.Icon, line.Text, line.Detail = "exclamationmark.triangle", joinRow(in.Step, "stuck"), why
	case w.Plain != "":
		line.Icon = "minus.circle"
	case w.Who != "":
		line.Icon, line.Detail = "play.circle", in.elsewhere("")
	}
	return line
}

func (in lineInput) parts(w stateWords) lineWords {
	line := lineWords{Icon: "play.circle", Tone: w.Tone, Text: w.line()}
	if strings.HasPrefix(line.Text, leadWaitsCard) {
		line.Icon = "clock"
	}
	switch w.Tone {
	case toneWarning:
		line.Icon = "questionmark.bubble"
	case toneDanger:
		line.Icon = "exclamationmark.triangle"
	}
	return line
}

func (in lineInput) needs(s CardSession) lineWords {
	in.Step, in.Role = in.Of.Step, in.Of.Role
	since := in.since(s.Since)
	w := lineWords{Tone: "warning", Detail: since, Button: lineReview, Primary: true}
	switch s.Kind {
	case pendingQuestion:
		w.Icon, w.Text, w.Button, w.Primary = "questionmark.bubble", joinRow(in.Role, "asks you"), lineShow, in.Aside
		if !in.Aside {
			w.Detail = joinRow(since, in.Wait)
		}
	case needPermission:
		w.Icon, w.Text = "exclamationmark.circle", joinRow(in.Step, "needs permission")
	case needAskDoc:
		return in.doc(agentsapi.AskWait{State: agentsapi.AskWaitWaits, Since: s.Since})
	case needConnect:
		w.Icon, w.Text = "book.closed", joinRow(in.Role, "connect a repository?")
	case needLand, needTaskFailed:
		w.Icon, w.Text = "arrow.down.to.line", joinRow(landingWord, "it needs your decision")
	default:
		w.Icon, w.Text = "exclamationmark.circle", joinRow(in.Step, "needs you")
	}
	return w
}

func (in lineInput) approval() string {
	if in.Whom == "" {
		return "waits for your approval"
	}
	return "waits for " + in.Whom
}

func (in lineInput) since(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return "since " + whenText(at, in.Now)
}

func (in lineInput) elsewhere(none string) string {
	switch {
	case in.Mac != "":
		return "Session on " + in.Mac
	case in.Session == nil && !in.Remote:
		return none
	}
	return ""
}

func (in lineInput) more() string {
	switch {
	case in.Session == nil || in.Session.More <= 0:
		return ""
	case in.Session.More == 1:
		return "1 more session in Agents"
	}
	return strconv.Itoa(in.Session.More) + " more sessions in Agents"
}
