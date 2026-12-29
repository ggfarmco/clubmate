package reviews

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	RouteSheet  = "editors.review"
	paramReview = "review"
	paramLevel  = "level"
	showTimeout = 5 * time.Second

	actionSendReview = "sendReview"
	actionSendCard   = "sendCard"
	actionCardStep   = "cardStep"
	modeSendBack     = "sendBack"
	modePost         = "post"
)

var (
	errCommentsChanged = pluginsdk.WithReason(contract.ReasonStale, errors.New("The comments changed. Read them again, then send."))
	errOtherReview     = errors.New("send review: the values are not those of this review")
	errUnknownReview   = errors.New(editorapi.UnknownReview)
	errNotRecipient    = errors.New("send review: not one of the offered recipients")
	errNothingToSend   = errors.New("No open comments to send")
)

type sends struct {
	ports sendPorts

	reads coalesce.Keyed
	tells coalesce.Keyed

	mu     sync.Mutex
	seq    int64
	offers map[string]offer
	looks  map[string]look
	known  map[string]readComments
	held   map[string]heldComments
	turns  map[string]chan struct{}
	sentAt map[string]time.Time
}

// offer is what the sheet of a review shows and the comments do not say: who can get them, and why the last send is in doubt.
type offer struct {
	To    recipients
	Doubt string
}

type sendInput struct {
	To   string `json:"to"`
	Note string `json:"note"`
	Mode string `json:"mode"`
	Step string `json:"step"`
	Seen string `json:"seen"`
}

type look struct {
	shown     int64
	branch    string
	recipient string
	told      *About
}

type readComments struct {
	seq  int64
	list []editorapi.ReviewComment
}

func newSends(ports sendPorts) *sends {
	return &sends{
		ports:  ports,
		offers: map[string]offer{},
		looks:  map[string]look{},
		known:  map[string]readComments{},
		held:   map[string]heldComments{},
		turns:  map[string]chan struct{}{},
		sentAt: map[string]time.Time{},
	}
}

func (s *sends) addRoutes(h Routes) {
	h.Route(RouteSheet, s.screen)
	for name, act := range map[string]func(ctx context.Context, rec Record, in sendInput) error{actionSendReview: s.submitToSession, actionSendCard: s.submitToCard} {
		h.On(RouteSheet, name, s.press(act))
	}
	h.On(RouteSheet, actionCardStep, pickStep)
}

func (s *sends) press(act func(ctx context.Context, rec Record, in sendInput) error) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !ev.IsOwnerHere() {
			return sdui.Result{}, errUserOnly
		}
		rec, ok := s.ports.Records.ByID(ev.Params[paramReview])
		if !ok {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		var in sendInput
		if err := json.Unmarshal(ev.Value, &in); err != nil || in.Seen == "" {
			return sdui.Result{}, errOtherReview
		}
		if err := act(ctx, rec, in); err != nil {
			return sdui.Result{}, err
		}
		return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
	}
}

func (s *sends) screen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	id := r.Params[paramReview]
	if _, ok := s.offered(id); !ok {
		s.prepare(ctx, id)
	}
	rec, ok := s.ports.Records.ByID(id)
	if !ok {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	to, _ := s.offered(id)
	level, _ := strconv.Atoi(r.Params[paramLevel])
	open := s.sendable(rec)
	return sdui.Screen{
		Tree: sheet{rec: rec, offer: to, level: max(level, 0), open: open, seen: seenOf(rec, open)}.view(),
		Meta: sdui.ScreenMeta{Title: "Send review"},
	}, nil
}

func (s *sends) offered(id string) (offer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	to, ok := s.offers[id]
	return to, ok
}

// open brings the sheet of a review to who asked; a Send inside an editor names no person, so its target is the app on this computer.
func (s *sends) open(ctx context.Context, id, target string) error {
	s.prepare(ctx, id)
	rec, ok := s.ports.Records.ByID(id)
	if !ok {
		return errUnknownReview
	}
	if len(s.sendable(rec)) == 0 {
		return errNothingToSend
	}
	ctx, cancel := context.WithTimeout(ctx, showTimeout)
	defer cancel()
	at := contract.Place{Route: RouteSheet, Params: sdui.Params{paramReview: id}}
	got, err := s.ports.Screen.OpenPlace(ctx, contract.ClientOpenParams{Place: at, Target: target})
	if err == nil && !got.Delivered && !got.Offered {
		return pluginsdk.ErrNoApp
	}
	return err
}

func (s *sends) prepare(ctx context.Context, id string) {
	<-s.reads.Go(id, func() {
		ctx := context.WithoutCancel(ctx)
		rec, ok := s.ports.Records.ByID(id)
		if !ok {
			return
		}
		now := offer{}
		if err := s.settle(ctx, rec.Workspace, rec.Worktree); err != nil {
			now.Doubt = err.Error()
		}
		now.To = s.offer(ctx, rec)
		s.mu.Lock()
		s.offers[id] = now
		s.mu.Unlock()
		s.tell(ctx, id)
		s.refresh(ctx, rec.Worktree)
	})
}

func (s *sends) redraw(ctx context.Context) {
	logError("draw the reviews", s.ports.Screen.Invalidate(ctx, "", RouteSheet, nil))
}

func (s *sends) shown(ctx context.Context, id string) {
	rec, ok := s.ports.Records.ByID(id)
	if !ok {
		return
	}
	s.mu.Lock()
	s.seq++
	s.looks[id] = look{shown: s.seq}
	s.mu.Unlock()
	s.refresh(ctx, rec.Worktree)
	if rec.Card == nil {
		s.offer(ctx, rec)
		s.tell(ctx, id)
		return
	}
	s.tell(ctx, id)
	go func() {
		logError("review send", s.settle(context.WithoutCancel(ctx), rec.Workspace, rec.Worktree))
	}()
}

func (s *sends) ended(ctx context.Context, rec Record) {
	s.mu.Lock()
	delete(s.looks, rec.ID)
	delete(s.offers, rec.ID)
	s.mu.Unlock()
	if len(s.ports.Records.ByWorktree(rec.Worktree)) == 0 {
		s.mu.Lock()
		delete(s.known, rec.Worktree)
		s.mu.Unlock()
	}
	s.redraw(ctx)
}

func (s *sends) refresh(ctx context.Context, worktree string) {
	logError("review comments", s.read(ctx, worktree))
	s.changed(ctx, worktree)
}

func (s *sends) changed(ctx context.Context, worktree string) {
	for _, rec := range s.ports.Records.ByWorktree(worktree) {
		s.ports.Records.wrote(rec.ID)
	}
	s.redraw(ctx)
}

func (s *sends) read(ctx context.Context, worktree string) error {
	s.mu.Lock()
	s.seq++
	seq := s.seq
	s.mu.Unlock()
	list, err := s.ports.Comments.List(ctx, worktree)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq > s.known[worktree].seq {
		s.known[worktree] = readComments{seq: seq, list: list}
	}
	return nil
}

func seenOf(rec Record, open []editorapi.ReviewComment) string {
	seen, err := pluginsdk.Seen(seenFields(rec, open)...)
	logError("read what the sheet shows", err)
	return seen
}

func (s *sends) sendable(rec Record) []editorapi.ReviewComment {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sendable(rec, s.known[rec.Worktree].list, s.held[rec.Worktree])
}

func (s *sends) comments(rec Record) (list, open []editorapi.ReviewComment) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list = inScope(s.known[rec.Worktree].list, rec.scopeID())
	return list, stillOpen(list, s.held[rec.Worktree])
}

func (s *sends) offer(ctx context.Context, rec Record) recipients {
	if rec.Card != nil {
		s.readCard(ctx, rec)
		return recipients{}
	}
	list, err := s.ports.Agents.Sessions(ctx, rec.Workspace)
	logError("review recipients", err)
	to := recipientsOf(list, rec.Worktree, rec.Opener)
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.looks[rec.ID]
	l.recipient = to.defaultTitle()
	s.looks[rec.ID] = l
	return to
}

func (s *sends) readCard(ctx context.Context, rec Record) {
	fresh, err := s.ports.Factory.ReviewCard(ctx, rec.Workspace, editorapi.ReviewCardArgs{Card: rec.Card.ID})
	if err != nil {
		logError("review card", err)
		return
	}
	_, err = s.ports.Records.Update(ctx, rec.ID, func(r *Record) error {
		if r.Card != nil && r.Card.ID == rec.Card.ID {
			r.Card = &fresh
		}
		return nil
	})
	logError("review card", err)
}

func (s *sends) tell(ctx context.Context, id string) {
	<-s.tells.Go(id, func() { s.tellNow(context.WithoutCancel(ctx), id) })
}

func (s *sends) tellNow(ctx context.Context, id string) {
	rec, ok := s.ports.Records.ByID(id)
	if !ok {
		return
	}
	s.mu.Lock()
	l := s.looks[id]
	s.looks[id] = l
	s.mu.Unlock()
	if l.branch == "" && rec.Head == "" {
		l.branch = s.ports.Branch(ctx, rec.Worktree)
	}
	about := aboutOf(rec, l.branch, l.recipient)
	if l.told != nil && reflect.DeepEqual(*l.told, about) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, showTimeout)
	defer cancel()
	if err := s.ports.Editor.About(ctx, id, about); err != nil {
		logError("review about", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now, ok := s.looks[id]; ok && now.shown == l.shown {
		now.branch, now.told = l.branch, &about
		s.looks[id] = now
	}
}

func (s *sends) submitToSession(ctx context.Context, rec Record, in sendInput) error {
	if rec.Card != nil {
		return errOtherReview
	}
	offered, ok := s.offered(rec.ID)
	if !ok {
		s.prepare(ctx, rec.ID)
		offered, _ = s.offered(rec.ID)
	}
	title, known := offered.To.Titles[in.To]
	if !known && in.To != newRecipient {
		return fmt.Errorf("%w: %s", errNotRecipient, in.To)
	}
	release, err := s.takeTurn(ctx, rec.Worktree)
	if err != nil {
		return err
	}
	defer release()
	rec, open, err := s.unchanged(rec.ID, in.Seen)
	if err != nil {
		return err
	}
	left, right := sides(rec)
	args := editorapi.SendReviewArgs{
		Worktree: rec.Worktree, Review: rec.ID, Base: left, Head: right, Comments: open, Note: in.Note, Nrev: s.ports.Nrev,
	}
	if rec.Count != nil {
		args.Reviewed, args.Total = rec.Count.Reviewed, rec.Count.Total
	}
	if args.New = in.To == newRecipient; !args.New {
		args.Session = in.To
	}
	res, err := s.ports.Agents.SendToSession(ctx, rec.Workspace, args)
	if err != nil {
		return err
	}
	s.sentTo(ctx, rec, func(r *Record) {
		r.Recipient, r.RecipientTitle, r.Sent = res.Session, cmp.Or(title, newSessionTitle), len(open)
	})
	return nil
}

// unchanged reads the review again and refuses a press on comments that are no longer the ones the sheet showed.
func (s *sends) unchanged(id, seen string) (Record, []editorapi.ReviewComment, error) {
	rec, ok := s.ports.Records.ByID(id)
	if !ok {
		return rec, nil, pluginsdk.ErrGone
	}
	open := s.sendable(rec)
	switch {
	case len(open) == 0:
		return rec, nil, errNothingToSend
	case seenOf(rec, open) != seen:
		return rec, nil, errCommentsChanged
	}
	return rec, open, nil
}

func (s *sends) sentTo(ctx context.Context, rec Record, change func(*Record)) {
	ctx = context.WithoutCancel(ctx)
	_, err := s.ports.Records.Update(ctx, rec.ID, func(r *Record) error {
		change(r)
		r.UsedAt = s.ports.Now()
		r.SentAt = r.UsedAt
		return nil
	})
	logError("persist review", err)
	s.redraw(ctx)
	s.tell(ctx, rec.ID)
}

// pickStep only opens the longer list: the picked step stays in the window until the send.
func pickStep(_ context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	var in sendInput
	if err := json.Unmarshal(ev.Value, &in); err != nil {
		return sdui.Result{}, fmt.Errorf("send review: %w", err)
	}
	if in.Step != agentsapi.ReturnMore {
		return sdui.Result{}, nil
	}
	level, _ := strconv.Atoi(ev.Params[paramLevel])
	params := sdui.Params{paramReview: ev.Params[paramReview], paramLevel: strconv.Itoa(level + 1)}
	return sdui.Result{Nav: &sdui.Nav{Replace: &sdui.NavTarget{Route: RouteSheet, Params: params}}}, nil
}

func (s *sends) submitToCard(ctx context.Context, rec Record, in sendInput) error {
	if rec.Card == nil {
		return errOtherReview
	}
	release, err := s.takeTurn(ctx, rec.Worktree)
	if err != nil {
		return err
	}
	err = s.sendSheetToCard(ctx, rec.ID, in)
	release()
	if err == nil || errors.Is(err, errNotRecipient) {
		return err
	}
	s.prepare(ctx, rec.ID)
	if pe, ok := pluginsdk.PluginErrorOf(err); ok {
		return pluginsdk.WithReason(pe.Reason, errors.New(pe.Message))
	}
	return err
}

func (s *sends) sendSheetToCard(ctx context.Context, id string, in sendInput) error {
	rec, ok := s.ports.Records.ByID(id)
	if !ok || rec.Card == nil {
		return pluginsdk.ErrGone
	}
	card := *rec.Card
	args := factoryapi.SendReviewArgs{Card: card.ID, From: card.Step, Mode: in.Mode}
	switch in.Mode {
	case modePost:
	case modeSendBack:
		if !slices.ContainsFunc(slices.Concat(card.BackSteps, card.Earlier), func(s agentsapi.DecisionStep) bool { return s.ID == in.Step }) {
			return errNotRecipient
		}
		args.Step = in.Step
	default:
		return fmt.Errorf("%w: %s", errNotRecipient, in.Mode)
	}
	if _, err := s.settleTurn(ctx, rec.Workspace, rec.Worktree); err != nil {
		return err
	}
	if err := s.read(ctx, rec.Worktree); err != nil {
		return err
	}
	rec, open, err := s.unchanged(id, in.Seen)
	if err != nil {
		return err
	}
	send := newSendRecord(rec.Workspace, rec.Worktree, card, open, s.ports.Now())
	args.Comments, args.Key = cardComments(card, open), send.Key
	if err := s.sendToCard(ctx, send, args); err != nil {
		return err
	}
	for _, r := range s.ports.Records.ByWorktree(rec.Worktree) {
		if r.Card != nil && r.Card.ID == card.ID {
			s.sentTo(ctx, r, func(r *Record) { r.RecipientTitle, r.Sent = cardName(card), len(open) })
		}
	}
	return nil
}

func logError(what string, err error) {
	pluginsdk.LogError("editors", what, err)
}
