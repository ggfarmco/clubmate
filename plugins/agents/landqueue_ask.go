package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/landgate"
)

const (
	queueAskedText    = "queued: approved; waits for the user's yes"
	queueYesFormat    = "[Clubmate landing queue] The user said yes to landing %s into %s. Call git_land again now; Clubmate commits it."
	queueNotYetFormat = "[Clubmate landing queue] The user said not yet to landing %s into %s, so it left the queue. Don't call git_land for it again unless the user asks."
	queueAskTitle     = "Land into %s?"
	queueAskLand      = "Land"
	queueAskNotYet    = "Not yet"
	queueAskNode      = "landqueue"
)

type queueAsk struct {
	Request string    `json:"request"`
	Queue   string    `json:"queue,omitempty"`
	Into    string    `json:"into,omitempty"`
	Source  string    `json:"source,omitempty"`
	Detail  string    `json:"detail"`
	Since   time.Time `json:"since"`
}

func (a *app) askBeforeLand(ctx context.Context, workspaceID string, args landGateArgs, res landGateResult) (landGateResult, error) {
	s := a.session(args.Session)
	if res.State != gateApproved || s == nil || !asksBeforeLand(s.snapshot()) {
		return res, nil
	}
	_, common, err := gitrepo.Dirs(ctx, args.Target)
	if err != nil {
		return landGateResult{}, err
	}
	g := a.landingGate(ctx, workspaceID, args.Session, args.Target, args.Into, args.Source)
	detail := askDetail(g, args.Source, askCount(ctx, args))
	var v landgate.Verdict
	decided := false
	if g != nil {
		v, decided = a.verdictOf(ctx, g.ID, args.Old, args.Tree)
	}
	yes := decided && v.Outcome == gateApproved && v.By == landgate.ByUser
	q, err := a.mutateQueue(ctx, queueID(common, args.Into), nil, args.Session, func(q *landQueue) (err error) {
		yes, err = q.ask(args, yes, queueAsk{Request: id.New(queueEntryPrefix), Detail: detail, Since: time.Now().UTC()})
		return err
	})
	switch {
	case errors.Is(err, errQueueUnknown):
		return landGateResult{State: queueStateGit, Text: fmt.Sprintf(queueLeftFormat, args.Into)}, nil
	case yes:
		return res, nil
	case err != nil:
		return landGateResult{}, err
	}
	if i := q.own(args); i >= 0 && q.Entries[i].State == queueAsks {
		return landGateResult{State: queueStateGit, Text: queueAskedText}, nil
	}
	if turn := q.turn(args, a.entryTitles(q.Entries)); !turn.Head {
		return landGateResult{State: queueStateGit, Text: turn.Text}, nil
	}
	return res, nil
}

func askCount(ctx context.Context, args landGateArgs) int {
	if args.Source == "" {
		return 0
	}
	n, err := countCommits(ctx, args.Target, args.Old+".."+cmp.Or(args.Head, headsPrefix+args.Source))
	if err != nil {
		return 0
	}
	return n
}

func (a *app) syncAsks(before, q landQueue) []*session {
	want := q.asksWanted()
	seen := map[string]bool{}
	var synced []*session
	for _, e := range slices.Concat(before.Entries, q.Entries) {
		if e.Session == "" || seen[e.Session] {
			continue
		}
		seen[e.Session] = true
		if s := a.session(e.Session); s != nil && s.putQueueAsk(q.ID, want) {
			synced = append(synced, s)
		}
	}
	return synced
}

func (s *session) putQueueAsk(queue string, want map[string]queueAsk) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ask, ok := want[s.rec.ID]
	asks, changed := putAsk(s.rec.QueueAsks, queue, ask, ok)
	if changed {
		s.rec.QueueAsks = asks
	}
	return changed
}

func (a *app) findQueueAsk(workspaceID, request string) (landQueue, queueEntry, bool) {
	for _, q := range a.queues.all() {
		for _, e := range q.Entries {
			if e.State != queueAsks || e.Ask == nil || e.Ask.Request != request {
				continue
			}
			if _, err := a.lookup(workspaceID, e.Session); err != nil {
				return landQueue{}, queueEntry{}, false
			}
			return q, e, true
		}
	}
	return landQueue{}, queueEntry{}, false
}

func (a *app) queueAskCommits(ctx context.Context, workspaceID, request string) (landCommitsResult, bool, error) {
	if !strings.HasPrefix(request, queueEntryPrefix+"_") {
		return landCommitsResult{}, false, nil
	}
	q, e, ok := a.findQueueAsk(workspaceID, request)
	if !ok {
		return landCommitsResult{}, true, errLandStale
	}
	args := landGateArgs{Target: q.Target, Into: q.Into, Old: headsPrefix + q.Into}
	if e.Mode == queueModeBranch {
		args.Source = e.Source
	}
	g := a.landingGate(ctx, workspaceID, e.Session, q.Target, q.Into, e.Source)
	n := askCount(ctx, args)
	out := landCommitsResult{Commits: []landCommit{}, Detail: askDetail(g, args.Source, n)}
	if args.Source == "" {
		return out, true, nil
	}
	commits, err := logCommits(ctx, q.Target, args.Old+".."+headsPrefix+args.Source)
	if err != nil {
		return out, true, err
	}
	out.Commits = commits
	out.More = max(n-len(commits), 0)
	return out, true, nil
}

func (a *app) answerQueueAsk(ctx context.Context, workspaceID string, args landAnswerArgs) error {
	q, asked, ok := a.findQueueAsk(workspaceID, args.Request)
	if !ok {
		return errLandStale
	}
	format := queueYesFormat
	switch args.Action {
	case landActionMerge:
	case landActionLeave:
		format = queueNotYetFormat
	default:
		return fmt.Errorf("%w: %s", errLandAction, args.Action)
	}
	_, err := a.mutateQueue(ctx, q.ID, nil, "", func(q *landQueue) error {
		return q.answer(asked.ID, args.Request, args.Action == landActionMerge)
	})
	if err != nil {
		return err
	}
	a.tellQueue([]queueTell{{session: asked.Session, text: fmt.Sprintf(format, landingName(asked), q.Into)}})
	return nil
}

func (r record) queueAskWaits() bool {
	return !r.closed() && len(r.QueueAsks) > 0
}

func (r record) queueAskRequests() []string {
	if r.closed() {
		return nil
	}
	var out []string
	for _, qa := range r.QueueAsks {
		out = append(out, qa.Request)
	}
	return out
}

func (r record) queueAskPending() *pendingSummary {
	if !r.queueAskWaits() {
		return nil
	}
	qa := r.QueueAsks[0]
	return &pendingSummary{Kind: pendingLand, Text: fmt.Sprintf(queueAskTitle, qa.Into), At: qa.Since, OnMac: true}
}

func (r record) queueAskMessage(request string) string {
	i := slices.IndexFunc(r.QueueAsks, func(qa queueAsk) bool { return qa.Request == request })
	if i < 0 {
		return ""
	}
	return fmt.Sprintf(cardMessageFormat, fmt.Sprintf(queueAskTitle, r.QueueAsks[i].Into), r.QueueAsks[i].Detail)
}

func queueAskCard(rec record, qa queueAsk) sdui.Node {
	return sdui.WithDock(sdui.LandRequestCard(rec.ID+"/"+queueAskNode+"/"+qa.Request, qa.Request, queueAskProps(qa)))
}

func queueAskProps(qa queueAsk) sdui.LandRequestProps {
	return sdui.LandRequestProps{
		Title:  fmt.Sprintf(queueAskTitle, qa.Into),
		Name:   cmp.Or(qa.Source, qa.Into),
		Detail: qa.Detail,
		Options: []sdui.PermissionOption{
			{ID: landActionMerge, Label: queueAskLand, Kind: "allow_once", Shortcut: "opt+1", Short: queueAskLand},
			{ID: landActionLeave, Label: queueAskNotYet, Kind: "reject_once", Shortcut: "opt+2", Short: queueAskNotYet},
		},
	}
}
