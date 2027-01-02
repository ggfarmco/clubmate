package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitrepo"
)

const noticeTopic = "notify.posted"

const (
	gitLandedTopic  = "git.landed"
	returnedTopic   = "remote.returned"
	newsPassEvery   = time.Hour
	awayFrom        = time.Hour
	newsChainHops   = 1000
	newsBatchBudget = time.Minute
)

var (
	newsSources = map[string]string{gitLandedTopic: "plugin:git", returnedTopic: "plugin:" + remotePlugin}
	newsID      = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	newsGroups  = map[string][]string{
		agentsapi.HomeFactory: {agentsapi.NewsBroken, agentsapi.NewsDecided, agentsapi.NewsFinished},
		agentsapi.HomeCron:    {agentsapi.NewsBroken},
	}

	errNewsHome  = errors.New("invalid_params: only the factory and cron plugins set their own news")
	errNewsEntry = errors.New("invalid_params: every news entry has a unique id, a rev, a title, at and a group that its home may use")
)

type turnMark struct {
	Turn      int       `json:"turn"`
	Status    string    `json:"status"`
	Finished  bool      `json:"finished,omitempty"`
	Stopped   bool      `json:"stopped,omitempty"`
	Continues bool      `json:"continues,omitempty"`
	At        time.Time `json:"at"`
}

func turnMarkOf(t agentsapi.Turn, now time.Time) *turnMark {
	return &turnMark{Turn: t.Turn, Status: t.Status, Finished: t.Finished, Stopped: t.Stopped, Continues: t.Continues, At: now.UTC()}
}

func (r *record) giveUp() bool {
	if r.LastEnd == nil || !r.LastEnd.Continues {
		return false
	}
	end := *r.LastEnd
	end.Continues = false
	r.LastEnd = &end
	r.closeAllDocs(docFailed, docCutWhy)
	return true
}

func (r record) waitsToContinue() bool {
	return r.LimitWait != nil || r.AuthWait
}

type gitLanded struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo"`
	Commit    string `json:"commit"`
	Session   string `json:"session"`
	Subject   string `json:"subject"`
	Default   bool   `json:"default"`
}

type userReturned struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
}

type newsWire = news.Wire[record]

func (n *notifier) storedNews(rec record) {
	if newsworthy(rec) {
		n.news.Stored(rec.ID, rec)
	}
}

func newsworthy(rec record) bool {
	return rec.ParentSession == "" && rec.Run == nil && rec.GateFor == nil && rec.Card == nil && !rec.isAside()
}

func (a *app) startNews(ctx context.Context, h *pluginsdk.Host, head int64) error {
	after, err := a.news.Store.Begin(ctx, head)
	if err != nil {
		return err
	}
	if _, err := h.Subscribe(ctx, gitLandedTopic+","+returnedTopic+","+noticeTopic, after); err != nil {
		return err
	}
	a.news.Again()
	go a.news.Run(a.quit, newsPassEvery, a.newsBatch)
	return nil
}

func (a *app) newsBatch() {
	batch, left := a.news.Take(), news.NewBatch[record]()
	ctx, cancel := context.WithTimeout(a.host.Own("collect the news"), newsBatchBudget)
	defer cancel()
	if batch.Spaces && !batch.Pass {
		newsSpaces(ctx, a.host, a.news)
		for _, ws := range a.openSpaces() {
			if a.host != nil {
				logError("refresh away", a.host.Invalidate(a.host.Own("collect the news"), ws, routeAwayPage, nil))
			}
			a.kick(ws)
		}
	}
	touched := map[string]bool{}
	for i, ev := range batch.Events {
		if err := a.newsEvent(ctx, ev, touched); err != nil {
			logError("news of "+ev.Topic, err)
			left.Events = slices.Clone(batch.Events[i:])
			break
		}
	}
	if batch.Pass {
		if err := a.newsPass(ctx, touched); err != nil {
			logError("news pass", err)
			left.Pass = true
		}
	}
	for id, rec := range batch.Sessions {
		if err := a.sessionNews(ctx, rec, touched); err != nil {
			logError("news of a session", err)
			left.Sessions[id] = rec
		}
	}
	for ws := range batch.Runs {
		if a.goneWorkspace(ws) {
			continue
		}
		if err := runNews(ctx, a.news, a.graphs, ws, touched); err != nil {
			logError("news of the graph runs", err)
			left.Runs[ws] = true
		}
	}
	a.news.PutBack(left)
	a.newsChanged(ctx, touched)
}

func (a *app) newsChanged(ctx context.Context, touched map[string]bool) {
	if len(touched) == 0 || a.host == nil {
		return
	}
	if touched[news.AppKey] {
		delete(touched, news.AppKey)
		for _, ws := range newsSpaces(ctx, a.host, a.news) {
			touched[ws] = true
		}
	}
	for ws := range touched {
		if !a.news.Tell(ws) {
			continue
		}
		_, err := a.host.Publish(ctx, agentsapi.TopicChanged, agentsapi.Changed{Workspace: ws, Kind: agentsapi.ChangeAway})
		logError("publish the news", err)
	}
	for _, ws := range a.openSpaces() {
		if a.host != nil {
			logError("refresh away", a.host.Invalidate(a.host.Own("redraw the news"), ws, routeAwayPage, nil))
		}
		a.kick(ws)
	}
}

func newsSpaces(ctx context.Context, h *pluginsdk.Host, wire *newsWire) []string {
	if h == nil {
		return wire.Store.Workspaces()
	}
	list, err := h.ListWorkspaces(ctx)
	if err != nil {
		logError("list workspaces for the news", err)
		return wire.Store.Workspaces()
	}
	names, home, out := make(map[string]string, len(list)), "", make([]string, 0, len(list))
	for _, ws := range list {
		names[ws.ID] = ws.Name
		out = append(out, ws.ID)
	}
	if len(list) > 0 {
		home = nightHome(list)
	}
	wire.SetSpaces(names, home)
	return out
}

func (a *app) newsEvent(ctx context.Context, ev pluginsdk.Event, touched map[string]bool) error {
	if ev.Topic == noticeTopic {
		changed, err := a.news.Store.Post(ctx, ev.Payload, ev.Time)
		if err != nil {
			return err
		}
		if changed {
			logError("refresh inbox", a.host.Invalidate(ctx, "", routeInbox, nil))
		}
		return a.news.Store.Seen(ctx, ev.Seq)
	}
	if ev.Source != newsSources[ev.Topic] {
		return a.news.Store.Seen(ctx, ev.Seq)
	}
	switch ev.Topic {
	case gitLandedTopic:
		var p gitLanded
		if json.Unmarshal(ev.Payload, &p) != nil || !p.Default || p.Commit == "" || p.Workspace == "" || a.goneWorkspace(p.Workspace) {
			break
		}
		changed, err := a.news.Store.Upsert(ctx, p.Workspace, news.LandRow(a.landingOf(p, otherRepo(ctx, a.host, p.Workspace, p.Repo), ev.Time)))
		if err != nil {
			return err
		}
		if changed {
			touched[p.Workspace] = true
		}
	case returnedTopic:
		var p userReturned
		if json.Unmarshal(ev.Payload, &p) != nil || p.Until.Sub(p.Since) < awayFrom {
			break
		}
		changed, err := a.news.Store.AddSpan(ctx, news.Span{Since: p.Since, Until: p.Until})
		if err != nil {
			return err
		}
		if changed {
			touched[news.AppKey] = true
		}
	}
	return a.news.Store.Seen(ctx, ev.Seq)
}

func (r *registry) landingOf(p gitLanded, named string, at time.Time) news.Landing {
	l := news.Landing{Commit: p.Commit, Repo: p.Repo, Named: named, Subject: p.Subject, Session: p.Session, At: at}
	s := r.session(p.Session)
	if s == nil {
		if p.Session != "" {
			l.Sessions = []string{p.Session}
		}
		return l
	}
	for _, up := range append([]*session{s}, r.ancestors(s)...) {
		rec := up.snapshot()
		l.Sessions = append(l.Sessions, rec.ID, r.newsHead(rec))
		if rec.Run != nil && l.Run == "" {
			l.Run = rec.Run.ID
		}
		if rec.Card != nil && l.Card == "" {
			l.Card, l.CardNumber, l.CardTitle = rec.Card.ID, rec.Card.Number, rec.Card.Title
		}
	}
	return l
}

func otherRepo(ctx context.Context, h *pluginsdk.Host, workspace, repo string) string {
	name := filepath.Base(repo)
	ws, err := h.GetWorkspace(ctx, workspace)
	if err != nil || len(ws.Folders) == 0 {
		return name
	}
	if own := gitrepo.Canonical(ws.Folders[0].Path); own == gitrepo.Canonical(repo) || strings.HasPrefix(own, gitrepo.Canonical(repo)+string(filepath.Separator)) {
		return ""
	}
	return name
}

func (r *registry) newsHead(rec record) string {
	return cmp.Or(r.chainOf(rec), rec.ID)
}

func (r *registry) chainTail(rec record) (record, bool) {
	tail, alive := rec, r.session(rec.ID) != nil
	seen := map[string]bool{rec.ID: true}
	for next := rec.HandoffTo; next != "" && !seen[next] && len(seen) < newsChainHops; {
		seen[next] = true
		s := r.session(next)
		if s == nil {
			break
		}
		tail, alive = s.snapshot(), true
		next = tail.HandoffTo
	}
	return tail, alive
}

func (a *app) sessionNews(ctx context.Context, rec record, touched map[string]bool) error {
	if a.goneWorkspace(rec.Workspace) {
		return nil
	}
	head := a.newsHead(rec)
	tail, alive := a.chainTail(rec)
	if alive {
		if row, ok := a.newsRow(tail, head); ok {
			changed, err := a.news.Store.Upsert(ctx, rec.Workspace, row)
			if changed {
				touched[rec.Workspace] = true
			}
			return err
		}
	}
	changed, err := a.news.Store.Withdraw(ctx, rec.Workspace, news.PrefixSession+head)
	if changed {
		touched[rec.Workspace] = true
	}
	return err
}

func (a *app) newsRow(rec record, head string) (news.Row, bool) {
	refused := refusedLanding(rec, a.gateRunOpen)
	if refused != "" && a.queues.has(rec.ID) {
		refused = ""
	}
	return news.SessionRow(newsSession(rec, head, refused))
}

func newsSession(rec record, head, refused string) news.Session {
	out := news.Session{
		ID:        rec.ID,
		Head:      head,
		Title:     rec.Title,
		Skip:      !newsworthy(rec),
		Quiet:     rec.CronJob != "" || rec.Trigger != "",
		Service:   rec.restricted(),
		CronJob:   rec.CronJob,
		Trigger:   rec.Trigger,
		Working:   busy(rec.Status),
		NeedsYou:  needsYou(rec),
		Paused:    rec.LimitWait.pausing(),
		Dismissed: rec.closed() && !rec.AutoClosed,
		Error:     failureCause(rec.Error),
		Refused:   refused,
	}
	if end := rec.LastEnd; end != nil {
		out.Turn, out.End, out.Finished, out.Stopped, out.Continues, out.At = end.Turn, end.Status, end.Finished, end.Stopped, end.Continues, end.At
	}
	return out
}

func refusedLanding(rec record, running func(string) bool) string {
	for _, st := range rec.LandReviews {
		if st.Last != gateChanges || st.Request != "" || st.Left || st.Run != "" && running(st.Run) {
			continue
		}
		return cmp.Or(st.Tree, st.Old, st.Source)
	}
	return ""
}

func runNews(ctx context.Context, wire *newsWire, engine *graphs.Engine, workspace string, touched map[string]bool) error {
	if engine == nil || engine.Running(workspace) == nil {
		return nil
	}
	keep := map[string]bool{}
	var errs []error
	for _, r := range engine.Runs(workspace) {
		row, ok := news.RunRow(news.Run{ID: r.ID, Graph: r.Graph, Title: r.Title, Input: r.Input, Dir: r.Dir, Caller: r.Caller, CronJob: r.CronJob, End: r.End, Reason: r.Reason, At: r.StoppedAt})
		if !ok {
			continue
		}
		keep[row.ID] = true
		changed, err := wire.Store.Upsert(ctx, workspace, row)
		if changed {
			touched[workspace] = true
		}
		errs = append(errs, err)
	}
	changed, err := wire.Store.Retain(ctx, workspace, news.HomeOwn, news.PrefixRun, keep)
	if changed {
		touched[workspace] = true
	}
	return errors.Join(append(errs, err)...)
}

func (a *app) newsPass(ctx context.Context, touched map[string]bool) error {
	keep := map[string]map[string]bool{}
	for _, ws := range append(newsSpaces(ctx, a.host, a.news), a.news.Store.Workspaces()...) {
		keep[ws] = map[string]bool{}
	}
	var errs []error
	for _, s := range a.allSessions() {
		rec := s.snapshot()
		if !newsworthy(rec) || a.goneWorkspace(rec.Workspace) || rec.HandoffTo != "" && a.session(rec.HandoffTo) != nil {
			continue
		}
		row, ok := a.newsRow(rec, a.newsHead(rec))
		if !ok {
			continue
		}
		changed, err := a.news.Store.Upsert(ctx, rec.Workspace, row)
		if changed {
			touched[rec.Workspace] = true
		}
		errs = append(errs, err)
		if keep[rec.Workspace] != nil {
			keep[rec.Workspace][row.ID] = true
		}
	}
	for ws, ids := range keep {
		changed, err := a.news.Store.Retain(ctx, ws, news.HomeOwn, news.PrefixSession, ids)
		if changed {
			touched[ws] = true
		}
		errs = append(errs, err)
		if !a.goneWorkspace(ws) {
			errs = append(errs, runNews(ctx, a.news, a.graphs, ws, touched))
		}
	}
	return errors.Join(append(errs, a.news.Store.Sweep(ctx))...)
}

func (a *app) nightNews(ctx context.Context, date, workspace, session string, changes int) {
	row, ok := news.NightRow(date, workspace, session, changes, time.Now())
	if !ok || a.news == nil {
		return
	}
	changed, err := a.news.Store.Upsert(ctx, news.AppKey, row)
	logError("news of the night review", err)
	if changed {
		a.newsChanged(ctx, map[string]bool{news.AppKey: true})
	}
}

func forgetNews(wire *newsWire, workspace string) {
	if wire == nil {
		return
	}
	ctx, cancel := context.WithTimeout(pluginsdk.Own("forget the news of a workspace"), callTimeout)
	defer cancel()
	logError("forget the news", wire.Store.Forget(ctx, workspace))
}

func (a *app) dropHomeNews(ctx context.Context, home string) {
	if a.news == nil {
		return
	}
	touched := map[string]bool{}
	for _, ws := range a.news.Store.DropHome(home) {
		touched[ws] = true
	}
	a.newsChanged(ctx, touched)
}

func (a *app) newsSetCommand(ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.NewsSet) (any, error) {
	groups, known := newsGroups[args.Home]
	if !known || cmd.Via != args.Home || cmd.Agent || cmd.Caller != "" {
		return nil, errNewsHome
	}
	if args.Workspace != "" && args.Workspace != cmd.WorkspaceID {
		return nil, errNeedsSpace
	}
	in := news.HomeNews{Notes: args.Notes, Stuck: args.Stuck, Page: args.StuckPage}
	seen := map[string]bool{}
	for _, e := range args.Entries {
		if !newsID.MatchString(e.ID) || seen[e.ID] || e.Rev == "" || strings.TrimSpace(e.Title) == "" || e.At.IsZero() || !slices.Contains(groups, e.Group) {
			return nil, errNewsEntry
		}
		seen[e.ID] = true
		in.Rows = append(in.Rows, news.HomeRow(args.Home, e))
	}
	read, changed, err := a.news.Store.SetHome(ctx, cmd.WorkspaceID, args.Home, in)
	if changed {
		a.newsChanged(ctx, map[string]bool{cmd.WorkspaceID: true})
	}
	if err != nil {
		return nil, err
	}
	return agentsapi.NewsSetResult{Read: slices.Concat([]agentsapi.NewsRead{}, read)}, nil
}
