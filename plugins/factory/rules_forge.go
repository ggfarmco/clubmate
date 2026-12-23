package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"clubmate/pkg/texts"
)

const (
	forgeGitHub = "github"
	forgeGitLab = "gitlab"

	hostGitHub = "github.com"
	hostGitLab = "gitlab.com"

	failNoCLI     = "noCLI"
	failSignedOut = "signedOut"
	failNoAccess  = "noAccess"
	failOtherHost = "otherHost"
	failAccount   = "account"
	failMoved     = "moved"
	failUnseen    = "unseen"
	failBase      = "base"
	failOffline   = "offline"
	failLimit     = "limit"
	failSlow      = "slow"
	failOther     = "other"

	prOpen   = "open"
	prClosed = "closed"
	prMerged = "merged"

	checksNone    = "none"
	checksRunning = "running"
	checksPassed  = "passed"
	checksFailed  = "failed"

	reviewNone     = "none"
	reviewChanges  = "changes"
	reviewApproved = "approved"

	maxForgeChecks  = 10
	maxForgeSaid    = 5
	maxForgeAuthors = 10
	maxForgeText    = 300
	maxCheckName    = 80
	maxForgeDetail  = 400
	maxForgeTitle   = 256

	gitlabDeveloper = 30
	ghNeedsAuth     = 4
)

var (
	forgeNumber = regexp.MustCompile(`/(?:pull|merge_requests)/(\d+)`)
	loginForm   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	scpURL      = regexp.MustCompile(`^(?:[^@/:]+@)?([^/:]+):(.+)$`)

	sshAliases = map[string]string{"ssh.github.com": hostGitHub, "altssh.gitlab.com": hostGitLab}

	failureWords = []struct {
		kind  string
		words []string
	}{
		{failLimit, []string{"rate limit", "http 429", "429 too many", "abuse detection"}},
		{failOffline, []string{"could not resolve host", "no such host", "dial tcp", "error connecting to", "network is unreachable", "connection refused", "connection reset", "no route to host", "check your internet connection", "tls handshake timeout", "i/o timeout"}},
		{failSignedOut, []string{"auth login", "http 401", "401 unauthorized", "bad credentials", "not logged in", "not logged into", "authentication required", "invalid_token", "token was revoked", "token is expired"}},
		{failNoAccess, []string{"http 403", "403 forbidden", "http 404", "404 not found", "404 project not found", "could not resolve to a repository", "resource not accessible", "must have admin", "must be a collaborator", "saml enforcement"}},
	}
)

type repoRef struct {
	Kind string
	Host string
	Path string
	Dir  string
}

type forgeAccess struct {
	Account string
	CanPush bool
}

type forgeNew struct {
	Head  string
	Base  string
	Title string
	Body  string
	Draft bool
}

type forgeCheck struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type forgeSaid struct {
	By   string    `json:"by"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

type forgePR struct {
	Number    int          `json:"number"`
	URL       string       `json:"url"`
	State     string       `json:"state"`
	Title     string       `json:"title,omitempty"`
	Head      string       `json:"head,omitempty"`
	Base      string       `json:"base,omitempty"`
	BaseTip   string       `json:"baseTip,omitempty"`
	Draft     bool         `json:"draft,omitempty"`
	Ready     bool         `json:"ready,omitempty"`
	Conflict  bool         `json:"conflict,omitempty"`
	Checks    string       `json:"checks,omitempty"`
	Failed    []forgeCheck `json:"failed,omitempty"`
	Optional  int          `json:"optional,omitempty"`
	Review    string       `json:"review,omitempty"`
	ChangesAt time.Time    `json:"changesAt,omitzero"`
	Said      []forgeSaid  `json:"said,omitempty"`
	Others    int          `json:"others,omitempty"`
	Commit    string       `json:"commit,omitempty"`
	Fork      bool         `json:"fork,omitempty"`
}

type forgeError struct {
	Kind    string
	Host    string
	Tool    string
	Account string
	Detail  string
}

type checkRun struct {
	forgeCheck
	State string
}

type ghCheck struct {
	Type       string    `json:"__typename"`
	Name       string    `json:"name"`
	Workflow   string    `json:"workflowName"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	DetailsURL string    `json:"detailsUrl"`
	StartedAt  time.Time `json:"startedAt"`
	Context    string    `json:"context"`
	State      string    `json:"state"`
	TargetURL  string    `json:"targetUrl"`
}

type ghRequired struct {
	Bucket string `json:"bucket"`
	Link   string `json:"link"`
	Name   string `json:"name"`
}

type ghSaid struct {
	Author struct {
		Login string `json:"login"`
	} `json:"author"`
	Association string    `json:"authorAssociation"`
	Body        string    `json:"body"`
	State       string    `json:"state"`
	SubmittedAt time.Time `json:"submittedAt"`
	CreatedAt   time.Time `json:"createdAt"`
}

type ghPull struct {
	Number      int       `json:"number"`
	URL         string    `json:"url"`
	State       string    `json:"state"`
	Title       string    `json:"title"`
	Head        string    `json:"headRefOid"`
	Base        string    `json:"baseRefName"`
	BaseTip     string    `json:"baseRefOid"`
	Draft       bool      `json:"isDraft"`
	Fork        bool      `json:"isCrossRepository"`
	Mergeable   string    `json:"mergeable"`
	MergeState  string    `json:"mergeStateStatus"`
	Checks      []ghCheck `json:"statusCheckRollup"`
	Reviews     []ghSaid  `json:"reviews"`
	Comments    []ghSaid  `json:"comments"`
	MergeCommit struct {
		OID string `json:"oid"`
	} `json:"mergeCommit"`
}

type glUser struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

type glPipeline struct {
	ID      int    `json:"id"`
	Project int    `json:"project_id"`
	Status  string `json:"status"`
	URL     string `json:"web_url"`
}

type glMerge struct {
	Number   int    `json:"iid"`
	URL      string `json:"web_url"`
	State    string `json:"state"`
	Title    string `json:"title"`
	Draft    bool   `json:"draft"`
	Head     string `json:"sha"`
	Base     string `json:"target_branch"`
	Source   int    `json:"source_project_id"`
	Target   int    `json:"target_project_id"`
	Conflict bool   `json:"has_conflicts"`
	Detailed string `json:"detailed_merge_status"`
	Merge    string `json:"merge_commit_sha"`
	Squash   string `json:"squash_commit_sha"`
	Notes    int    `json:"user_notes_count"`
	Diff     struct {
		Start string `json:"start_sha"`
	} `json:"diff_refs"`
	Pipeline *glPipeline `json:"head_pipeline"`
}

type glJob struct {
	Name    string `json:"name"`
	URL     string `json:"web_url"`
	Allowed bool   `json:"allow_failure"`
}

type glNote struct {
	Body   string    `json:"body"`
	Author glUser    `json:"author"`
	System bool      `json:"system"`
	At     time.Time `json:"created_at"`
}

type glReviewer struct {
	User  glUser `json:"user"`
	State string `json:"state"`
}

func (e forgeError) Error() string {
	host := cmp.Or(e.Host, "the host")
	switch e.Kind {
	case failNoCLI:
		return e.Tool + " is not installed"
	case failSignedOut:
		return fmt.Sprintf("%s is signed out of %s", e.Tool, host)
	case failNoAccess:
		if e.Account != "" {
			return fmt.Sprintf("%s can't push to this repo on %s", e.Account, host)
		}
		return fmt.Sprintf("no access to this repo on %s", host)
	case failAccount:
		return fmt.Sprintf("%s is signed in to %s as %s; you approved for %s", e.Tool, host, e.Account, e.Detail)
	case failMoved:
		return fmt.Sprintf("origin points to %s now, not to %s", cmp.Or(e.Account, "another repo"), e.Detail)
	case failUnseen:
		return fmt.Sprintf("it goes to %s as %s, which Clubmate could not show when you approved", e.Detail, e.Account)
	case failBase:
		return fmt.Sprintf("the pull request goes into %s now; you approved it into %s", e.Account, e.Detail)
	case failOtherHost:
		if e.Host == "" {
			return "this repo has no origin on GitHub or GitLab"
		}
		return e.Host + " is not GitHub or GitLab"
	case failOffline:
		return "no connection to " + host
	case failLimit:
		return host + " limits the requests now"
	case failSlow:
		return host + " did not answer in time"
	}
	return cmp.Or(e.Detail, host+" answered with an error")
}

func (e forgeError) definite() bool {
	switch e.Kind {
	case failNoCLI, failSignedOut, failNoAccess, failOtherHost, failAccount, failMoved, failUnseen, failBase:
		return true
	}
	return false
}

func (e forgeError) temporary() bool {
	return passing(e.Kind)
}

func (r repoRef) pull(number int) string {
	part := "/pull/"
	if r.Kind == forgeGitLab {
		part = "/-/merge_requests/"
	}
	return "https://" + r.full() + part + strconv.Itoa(number)
}

func (r repoRef) sameRepo(want string) error {
	if strings.EqualFold(r.full(), want) {
		return nil
	}
	return forgeError{Kind: failMoved, Host: r.Host, Account: r.full(), Detail: want}
}

func (r repoRef) full() string {
	return r.Host + "/" + r.Path
}

func (r repoRef) escaped() string {
	return "projects/" + url.PathEscape(r.Path)
}

func parseRemote(raw string) (host, path string, ok bool) {
	raw = strings.TrimSpace(raw)
	if scheme, _, long := strings.Cut(raw, "://"); long {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || scheme == "file" {
			return "", "", false
		}
		host, path = u.Hostname(), u.Path
	} else {
		m := scpURL.FindStringSubmatch(raw)
		if m == nil {
			return "", "", false
		}
		host, path = m[1], m[2]
	}
	host = strings.ToLower(host)
	host = cmp.Or(sshAliases[host], host)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	return host, path, strings.Contains(path, "/")
}

func namedForge(host string) string {
	switch {
	case host == hostGitHub:
		return forgeGitHub
	case host == hostGitLab:
		return forgeGitLab
	}
	return ""
}

func likelyForge(host string) string {
	switch {
	case strings.Contains(host, forgeGitHub):
		return forgeGitHub
	case strings.Contains(host, forgeGitLab):
		return forgeGitLab
	}
	return ""
}

func failureOf(tool, host, said string, exit int) forgeError {
	low := strings.ToLower(said)
	out := forgeError{Kind: failOther, Tool: tool, Host: host, Detail: cleanLine(said, maxForgeDetail)}
	for _, f := range failureWords {
		if slices.ContainsFunc(f.words, func(w string) bool { return strings.Contains(low, w) }) {
			out.Kind = f.kind
			return out
		}
	}
	if tool == toolGitHub && exit == ghNeedsAuth {
		out.Kind = failSignedOut
	}
	return out
}

func numberOf(text string) int {
	m := forgeNumber.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func (g ghPull) pr(writes map[string]bool) forgePR {
	out := forgePR{
		Number:   g.Number,
		URL:      safeURL(g.URL),
		State:    prState(g.State),
		Title:    cleanLine(g.Title, maxForgeTitle),
		Head:     g.Head,
		Base:     g.Base,
		BaseTip:  g.BaseTip,
		Draft:    g.Draft,
		Fork:     g.Fork,
		Conflict: g.Mergeable == "CONFLICTING",
		Ready:    !g.Draft && slices.Contains([]string{"CLEAN", "HAS_HOOKS"}, g.MergeState),
		Commit:   g.MergeCommit.OID,
	}
	out.setChecks(ghRuns(g.Checks), nil)
	out.Review, out.ChangesAt = ghReview(g.Reviews, writes)
	var said []forgeSaid
	for _, s := range slices.Concat(g.Reviews, g.Comments) {
		if strings.TrimSpace(s.Body) == "" {
			continue
		}
		if !writes[s.Author.Login] {
			out.Others++
			continue
		}
		at := s.SubmittedAt
		if at.IsZero() {
			at = s.CreatedAt
		}
		said = append(said, forgeSaid{By: s.Author.Login, Text: cleanLine(s.Body, maxForgeText), At: at})
	}
	out.Said = lastSaid(said)
	return out
}

func (g ghPull) insiders() []string {
	var out []string
	for _, s := range slices.Concat(g.Reviews, g.Comments) {
		if slices.Contains([]string{"OWNER", "MEMBER", "COLLABORATOR"}, s.Association) && !slices.Contains(out, s.Author.Login) && loginForm.MatchString(s.Author.Login) {
			out = append(out, s.Author.Login)
		}
	}
	return out[max(0, len(out)-maxForgeAuthors):]
}

func ghReview(reviews []ghSaid, writes map[string]bool) (string, time.Time) {
	last := map[string]ghSaid{}
	for _, r := range reviews {
		if !writes[r.Author.Login] || !slices.Contains([]string{"APPROVED", "CHANGES_REQUESTED", "DISMISSED"}, r.State) {
			continue
		}
		if old, ok := last[r.Author.Login]; !ok || !r.SubmittedAt.Before(old.SubmittedAt) {
			last[r.Author.Login] = r
		}
	}
	review := reviewNone
	var at time.Time
	for _, r := range last {
		switch r.State {
		case "CHANGES_REQUESTED":
			review = reviewChanges
			if r.SubmittedAt.After(at) {
				at = r.SubmittedAt
			}
		case "APPROVED":
			if review == reviewNone {
				review = reviewApproved
			}
		}
	}
	return review, at
}

func ghRuns(checks []ghCheck) []checkRun {
	last := map[string]ghCheck{}
	for _, c := range checks {
		key := c.Workflow + "\x00" + cmp.Or(c.Name, c.Context)
		if old, ok := last[key]; !ok || !c.StartedAt.Before(old.StartedAt) {
			last[key] = c
		}
	}
	out := make([]checkRun, 0, len(last))
	for _, key := range slices.Sorted(maps.Keys(last)) {
		c := last[key]
		run := checkRun{forgeCheck: forgeCheck{Name: cmp.Or(c.Name, c.Context), URL: cmp.Or(c.DetailsURL, c.TargetURL)}, State: checksRunning}
		switch cmp.Or(c.Conclusion, c.State) {
		case "SUCCESS", "NEUTRAL", "SKIPPED":
			run.State = checksPassed
		case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
			run.State = checksFailed
		}
		out = append(out, run)
	}
	return out
}

func requiredRuns(checks []ghRequired) []checkRun {
	out := make([]checkRun, 0, len(checks))
	for _, c := range checks {
		run := checkRun{forgeCheck: forgeCheck{Name: c.Name, URL: c.Link}, State: checksRunning}
		switch c.Bucket {
		case "pass", "skipping":
			run.State = checksPassed
		case "fail", "cancel":
			run.State = checksFailed
		}
		out = append(out, run)
	}
	return out
}

func (p *forgePR) setChecks(all, required []checkRun) {
	failed := func(runs []checkRun) []forgeCheck {
		var out []forgeCheck
		for _, r := range runs {
			if r.State == checksFailed {
				out = append(out, forgeCheck{Name: cleanLine(r.Name, maxForgeText), URL: safeURL(r.URL)})
			}
		}
		return out
	}
	counted := all
	p.Optional = 0
	if len(required) > 0 {
		counted = required
		p.Optional = max(0, len(failed(all))-len(failed(required)))
	}
	p.Failed = failed(counted)
	running := slices.ContainsFunc(counted, func(r checkRun) bool { return r.State == checksRunning })
	switch {
	case len(counted) == 0:
		p.Checks = checksNone
	case len(p.Failed) > 0:
		p.Checks = checksFailed
	case running:
		p.Checks = checksRunning
	default:
		p.Checks = checksPassed
	}
	p.Failed = p.Failed[:min(len(p.Failed), maxForgeChecks)]
}

func (g glMerge) pr() forgePR {
	out := forgePR{
		Number:   g.Number,
		URL:      safeURL(g.URL),
		State:    prState(g.State),
		Title:    cleanLine(g.Title, maxForgeTitle),
		Head:     g.Head,
		Base:     g.Base,
		BaseTip:  g.Diff.Start,
		Draft:    g.Draft,
		Fork:     g.Source != g.Target,
		Conflict: g.Conflict || g.Detailed == "conflict",
		Ready:    !g.Draft && g.Detailed == "mergeable",
		Review:   reviewNone,
		Checks:   checksNone,
		Commit:   cmp.Or(g.Merge, g.Squash),
	}
	if out.State == prMerged && out.Commit == "" {
		out.Commit = g.Head
	}
	if g.Detailed == "requested_changes" {
		out.Review = reviewChanges
	}
	if g.Pipeline == nil {
		return out
	}
	switch g.Pipeline.Status {
	case "success", "skipped", "manual":
		out.Checks = checksPassed
	case "failed", "canceled":
		out.Checks = checksFailed
		out.Failed = []forgeCheck{{Name: "pipeline", URL: safeURL(g.Pipeline.URL)}}
	default:
		out.Checks = checksRunning
	}
	return out
}

func (p *forgePR) setJobs(jobs []glJob) {
	var failed []forgeCheck
	for _, j := range jobs {
		if j.Allowed {
			p.Optional++
			continue
		}
		failed = append(failed, forgeCheck{Name: cleanLine(j.Name, maxForgeText), URL: safeURL(j.URL)})
	}
	if len(failed) > 0 {
		p.Failed = failed[:min(len(failed), maxForgeChecks)]
	}
}

func (p *forgePR) setReviewers(reviewers []glReviewer, writes map[int]bool) {
	for _, r := range reviewers {
		switch {
		case !writes[r.User.ID]:
		case r.State == "requested_changes":
			p.Review = reviewChanges
		case r.State == "approved" && p.Review == reviewNone:
			p.Review = reviewApproved
		}
	}
}

func (p *forgePR) setNotes(notes []glNote, writes map[int]bool) {
	var said []forgeSaid
	for _, n := range notes {
		switch {
		case n.System || strings.TrimSpace(n.Body) == "":
		case !writes[n.Author.ID]:
			p.Others++
		default:
			said = append(said, forgeSaid{By: n.Author.Username, Text: cleanLine(n.Body, maxForgeText), At: n.At})
		}
	}
	p.Said = lastSaid(said)
}

func lastSaid(said []forgeSaid) []forgeSaid {
	slices.SortStableFunc(said, func(a, b forgeSaid) int { return a.At.Compare(b.At) })
	return said[max(0, len(said)-maxForgeSaid):]
}

func prState(word string) string {
	switch strings.ToLower(word) {
	case "merged":
		return prMerged
	case "closed":
		return prClosed
	}
	return prOpen
}

func safeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	return u.String()
}

func cleanLine(text string, limit int) string {
	return texts.OneLine(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, "")), limit)
}

func decodeForge[T any](host, tool string, raw []byte) (T, error) {
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, forgeError{Kind: failOther, Host: host, Tool: tool, Detail: "an answer that Clubmate can't read"}
	}
	return out, nil
}
