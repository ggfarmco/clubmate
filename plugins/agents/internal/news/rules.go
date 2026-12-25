package news

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/plugins/internal/agentsapi"
)

const (
	titleMax   = 110
	titleShort = 30
	titleKeep  = 40
	textMax    = 160

	OpenCard    = "card"
	OpenSession = "session"
	OpenRun     = "run"
	OpenCron    = "cron"
	OpenDiff    = "diff"
	OpenReport  = "report"

	KindRun     = "Graph run"
	KindSession = "Session"
	KindJob     = "Scheduled job"

	PrefixLand    = "land/"
	PrefixSession = "session/"
	PrefixRun     = "run/"
	PrefixNight   = "night/"
	PrefixCard    = "card/"
	PrefixCron    = "cron/"

	EndDone   = "done"
	EndFailed = "failed"

	statusDone  = "done"
	statusError = "error"

	refusedText = "the landing was refused, the review asks for changes"
)

var (
	commitType  = regexp.MustCompile(`^[a-z]+(\([^)]*\))?!?:\s*`)
	dash        = regexp.MustCompile(` [—–] `)
	lastBracket = regexp.MustCompile(`\s*\([^()]*\)$`)
	nextStart   = regexp.MustCompile(`\. [A-ZА-ЯЁ]`)
	plainWord   = regexp.MustCompile(`^[a-z]+[ ',]`)
	stepError   = regexp.MustCompile(`^(.+) error · (.+)$`)
)

type Landing struct {
	Commit     string
	Repo       string
	Named      string
	Subject    string
	Card       string
	CardNumber int
	CardTitle  string
	Session    string
	Sessions   []string
	Run        string
	At         time.Time
}

type Session struct {
	ID        string
	Head      string
	Title     string
	Skip      bool
	Quiet     bool
	Service   bool
	CronJob   string
	Trigger   string
	Working   bool
	NeedsYou  bool
	Paused    bool
	Dismissed bool
	Turn      int
	End       string
	Finished  bool
	Stopped   bool
	Continues bool
	At        time.Time
	Error     string
	Refused   string
}

type Run struct {
	ID      string
	Graph   string
	Title   string
	Input   string
	Dir     string
	Caller  string
	CronJob string
	End     string
	Reason  string
	At      time.Time
}

func LandRow(l Landing) Row {
	r := Row{ID: PrefixLand + l.Commit, Home: HomeOwn, Rev: l.Commit, Group: GroupLanded, Title: Title(l.Subject), At: l.At, Repo: l.Repo, Named: l.Named, Commit: l.Commit, Things: []string{thingSha + l.Commit}, Open: Open{Kind: OpenDiff, Ref: l.Session}}
	for _, id := range l.Sessions {
		if t := thingAgent + id; id != "" && !slices.Contains(r.Things, t) {
			r.Things = append(r.Things, t)
		}
	}
	if l.Run != "" {
		r.Things = append(r.Things, thingRun+l.Run)
	}
	if l.Card != "" {
		r.Things = append(r.Things, thingCard+l.Card)
		r.Open = Open{Kind: OpenCard, Ref: l.Card}
		r.Label, r.Title = CardTitle(l.CardNumber, l.CardTitle)
	}
	return r
}

func CardTitle(number int, title string) (string, string) {
	label := ""
	if number > 0 {
		label = fmt.Sprintf("#%d", number)
	}
	return label, strings.TrimSpace(label + " " + lastBracket.ReplaceAllString(oneLine(title), ""))
}

func SessionRow(s Session) (Row, bool) {
	if s.Skip || s.Working || s.NeedsYou || s.Dismissed || s.Paused || s.At.IsZero() {
		return Row{}, false
	}
	r := Row{ID: PrefixSession + s.Head, Home: HomeOwn, Title: oneLine(s.Title), Kind: KindSession, At: s.At, Things: []string{thingAgent + s.Head}, Open: Open{Kind: OpenSession, Ref: s.ID}}
	if s.ID != s.Head {
		r.Things = append(r.Things, thingAgent+s.ID)
	}
	if s.CronJob != "" {
		r.Things = append(r.Things, thingCron+s.CronJob)
		r.Series = thingCron + s.CronJob
	}
	result := ""
	switch {
	case Failed(s.End, s.Stopped, s.Continues) && !s.Service:
		result, r.Group, r.Text = "error", GroupBroken, "stopped with an error"
		if s.Error != "" {
			r.Text += ": " + clip(oneLine(s.Error), textMax)
		}
	case s.Refused != "" && !s.Service:
		result, r.Group, r.Text = "refused/"+s.Refused, GroupBroken, refusedText
	case s.End == statusDone && s.Finished:
		result, r.Group, r.Quiet = "finished", GroupFinished, s.Quiet || s.Service
	default:
		return Row{}, false
	}
	r.Rev = fmt.Sprintf("%s/%d/%s", s.ID, s.Turn, result)
	if strings.HasPrefix(result, "refused/") {
		r.Rev = s.ID + "/" + result
	}
	return r, true
}

func Failed(end string, stopped, continues bool) bool {
	return end == statusError && !stopped && !continues
}

func RunRow(run Run) (Row, bool) {
	if run.Caller != "" || run.End != EndDone && run.End != EndFailed {
		return Row{}, false
	}
	title := run.Title
	if title == "" {
		title = run.Graph
	}
	r := Row{ID: PrefixRun + run.ID, Home: HomeOwn, Rev: run.ID + "/" + run.At.UTC().Format(time.RFC3339), Group: GroupFinished, Title: oneLine(title), Kind: KindRun, At: run.At, Things: []string{thingRun + run.ID}, Series: runSeries(run), Open: Open{Kind: OpenRun, Ref: run.ID}, Quiet: run.CronJob != ""}
	if run.CronJob != "" {
		r.Things = append(r.Things, thingCron+run.CronJob)
	}
	if run.End == EndFailed {
		r.Group, r.Quiet, r.Text = GroupBroken, false, reasonWords(run.Reason)
	}
	return r, true
}

func runSeries(run Run) string {
	sum := sha256.Sum256([]byte(run.Graph + "\x00" + run.Input + "\x00" + run.Dir))
	return "graph:" + hex.EncodeToString(sum[:8])
}

func reasonWords(reason string) string {
	reason = oneLine(reason)
	if m := stepError.FindStringSubmatch(reason); m != nil {
		if m[2] == "timed out" {
			return "the step " + m[1] + " timed out"
		}
		return clip("the step "+m[1]+" failed: "+m[2], textMax)
	}
	return clip(reason, textMax)
}

func NightRow(date, workspace, session string, changes int, at time.Time) (Row, bool) {
	if changes == 0 {
		return Row{}, false
	}
	word := "instructions"
	if changes == 1 {
		word = "instruction"
	}
	return Row{ID: PrefixNight + date, Home: HomeOwn, Rev: date, Group: GroupDecided, Title: "Night review", Text: fmt.Sprintf("Changed %d %s of the agents", changes, word), At: at, Open: Open{Kind: OpenReport, Ref: session, Workspace: workspace}}, true
}

func CardThings(card, commit string) []string {
	out := []string{thingCard + card}
	if commit != "" {
		out = append(out, thingSha+commit)
	}
	return out
}

func CronThings(job string) []string {
	return []string{thingCron + job}
}

func HomeRow(home string, e agentsapi.NewsEntry) Row {
	r := Row{Home: home, Rev: e.Rev, Group: e.Group, Text: clip(oneLine(e.Text), textMax), At: e.At, Commit: e.Commit, Acts: e.Acts}
	if home == agentsapi.HomeCron {
		r.ID, r.Title, r.Kind = PrefixCron+e.ID, oneLine(e.Title), KindJob
		r.Things, r.Open = CronThings(e.ID), Open{Kind: OpenCron, Ref: e.ID}
		return r
	}
	r.ID, r.Things, r.Open = PrefixCard+e.ID, CardThings(e.ID, e.Commit), Open{Kind: OpenCard, Ref: e.ID}
	r.Label, r.Title = CardTitle(e.Number, e.Title)
	return r
}

func Title(subject string) string {
	s := commitType.ReplaceAllString(oneLine(subject), "")
	parts := dash.Split(s, 3)
	s = parts[0]
	if utf8.RuneCountInString(s) < titleShort && len(parts) > 1 {
		s += ": " + parts[1]
	}
	s = lastBracket.ReplaceAllString(s, "")
	for _, at := range nextStart.FindAllStringIndex(s, -1) {
		if utf8.RuneCountInString(s[:at[0]]) >= titleShort {
			s = s[:at[0]]
			break
		}
	}
	s = cutTitle(s)
	if plainWord.MatchString(s) {
		s = string(unicode.ToUpper(rune(s[0]))) + s[1:]
	}
	return s
}

func cutTitle(s string) string {
	runes := []rune(s)
	if len(runes) <= titleMax {
		return s
	}
	c := string(runes[:titleMax-1])
	at := max(strings.LastIndex(c, "; "), strings.LastIndex(c, ", "))
	if utf8.RuneCountInString(c[:max(at, 0)]) <= titleKeep {
		at = strings.LastIndex(c, " ")
	}
	if at > 0 {
		c = c[:at]
	}
	if open := strings.LastIndex(c, "("); open > strings.LastIndex(c, ")") && open > 0 {
		c = strings.TrimSpace(c[:open])
	}
	return strings.TrimRight(c, ",;: ") + "…"
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func clip(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return strings.TrimSpace(string(runes[:n-1])) + "…"
}
