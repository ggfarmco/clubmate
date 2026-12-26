package reviews

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/coalesce"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	nvimSection = "editor-nvim"
	sheetSlot   = nvimSection + ".review"
	showTimeout = 5 * time.Second

	actionSendReview = "sendReview"
	actionSendCard   = "sendCard"
	actionCardStep   = "cardStep"
	actionCancel     = "cancel"
	modeSendBack     = "sendBack"
	modePost         = "post"
)

var sheetActions = []string{actionSendReview, actionSendCard, actionCardStep, actionCancel}

var (
	errSheetGone       = pluginsdk.WithReason(contract.ReasonGone, errors.New("this Send sheet is no longer open"))
	errCommentsChanged = errors.New("The comments changed. Read them again, then send.")
	errUnknownReview   = errors.New(editorapi.UnknownReview)
	errNotRecipient    = errors.New("send review: not one of the offered recipients")
	errNothingToSend   = errors.New("No open comments to send")
)

type sends struct {
	ports sendPorts

	draws coalesce.Keyed
	tells coalesce.Keyed

	mu     sync.Mutex
	seq    int64
	sheets map[string]*sendSheet
	looks  map[string]look
	known  map[string]readComments
	held   map[string]heldComments
	turns  map[string]chan struct{}
	sentAt map[string]time.Time
}

type sendSheet struct {
	Review   string
	Worktree string
	Gen      int64
	To       recipients
	Level    int
	Picked   string
	Err      string
	Drawn    string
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
		sheets: map[string]*sendSheet{},
		looks:  map[string]look{},
		known:  map[string]readComments{},
		held:   map[string]heldComments{},
		turns:  map[string]chan struct{}{},
		sentAt: map[string]time.Time{},
	}
}

func (s *sends) act(ctx context.Context, ev pluginsdk.UIEvent) (bool, error) {
	if !slices.Contains(sheetActions, ev.Action) {
		return false, nil
	}
	rec, sheet, ok := s.sheetOf(ev.WorkspaceID)
	node, mine := sheet.owns(ev.NodeID)
	if !ok || !mine {
		if ev.Action == actionCancel {
			return true, nil
		}
		return true, errSheetGone
	}
	switch ev.Action {
	case actionSendReview:
		return true, s.submitToSession(ctx, rec, sheet, node, ev.Value)
	case actionSendCard:
		return true, s.submitToCard(ctx, rec, sheet, node, ev.Value)
	case actionCardStep:
		return true, s.pickStep(ctx, rec, sheet, ev.Value)
	}
	s.close(ctx, ev.WorkspaceID, rec.ID)
	return true, nil
}

func (s *sends) open(ctx context.Context, id string) error {
	rec, ok := s.ports.Records.ByID(id)
	if !ok {
		return errUnknownReview
	}
	sheet := &sendSheet{Review: id, Worktree: rec.Worktree}
	if err := s.settle(ctx, rec.Workspace, rec.Worktree); err != nil {
		sheet.Err = err.Error()
	}
	sheet.To = s.offer(ctx, rec)
	s.tell(ctx, id)
	s.refresh(ctx, rec.Worktree)
	if rec, ok = s.ports.Records.ByID(id); !ok {
		return errUnknownReview
	}
	if len(s.sendable(rec)) == 0 {
		return errNothingToSend
	}
	s.mu.Lock()
	s.seq = max(s.seq+1, s.ports.Now().UnixNano())
	sheet.Gen = s.seq
	s.sheets[rec.Workspace] = sheet
	s.mu.Unlock()
	s.draw(ctx, rec.Workspace)
	return nil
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
	s.mu.Unlock()
	if len(s.ports.Records.ByWorktree(rec.Worktree)) == 0 {
		s.mu.Lock()
		delete(s.known, rec.Worktree)
		s.mu.Unlock()
	}
	s.close(ctx, rec.Workspace, rec.ID)
}

func (s *sends) refresh(ctx context.Context, worktree string) {
	logError("review comments", s.read(ctx, worktree))
	s.changed(ctx, worktree)
}

func (s *sends) changed(ctx context.Context, worktree string) {
	for _, rec := range s.ports.Records.ByWorktree(worktree) {
		s.ports.Records.wrote(rec.ID)
	}
	var open []string
	s.mu.Lock()
	for ws, sheet := range s.sheets {
		if sheet.Worktree == worktree {
			open = append(open, ws)
		}
	}
	s.mu.Unlock()
	for _, ws := range open {
		s.draw(ctx, ws)
	}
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

func (s *sends) draw(ctx context.Context, ws string) {
	<-s.draws.Go(ws, func() { s.drawNow(context.WithoutCancel(ctx), ws) })
}

func (s *sends) drawNow(ctx context.Context, ws string) {
	node := sdui.Empty(noReview)
	if rec, sheet, ok := s.sheetOf(ws); ok {
		open := s.sendable(rec)
		sheet.Drawn = seenOf(rec, open)
		s.edit(ws, sheet.Gen, func(at *sendSheet) { at.Drawn = sheet.Drawn })
		node = sheetView(rec, sheet, open)
	}
	ctx, cancel := context.WithTimeout(ctx, showTimeout)
	defer cancel()
	_, err := s.ports.Screen.Render(ctx, ws, sheetSlot, node)
	logError("render review", err)
}

func (s *sends) sheetOf(ws string) (Record, sendSheet, bool) {
	s.mu.Lock()
	open := s.sheets[ws]
	if open == nil {
		s.mu.Unlock()
		return Record{}, sendSheet{}, false
	}
	sheet := *open
	s.mu.Unlock()
	rec, ok := s.ports.Records.ByID(sheet.Review)
	return rec, sheet, ok
}

func (s *sends) edit(ws string, gen int64, change func(*sendSheet)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sheet := s.sheets[ws]; sheet != nil && sheet.Gen == gen {
		change(sheet)
	}
}

func (s *sends) close(ctx context.Context, ws, id string) {
	s.mu.Lock()
	sheet := s.sheets[ws]
	mine := sheet != nil && sheet.Review == id
	if mine {
		delete(s.sheets, ws)
	}
	s.mu.Unlock()
	if mine {
		s.draw(ctx, ws)
	}
}

func (s *sends) submitToSession(ctx context.Context, rec Record, sheet sendSheet, node sheetNode, raw json.RawMessage) error {
	var values map[string]string
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("send review: %w", err)
	}
	if rec.Card != nil {
		return errUnknownReview
	}
	ws := rec.Workspace
	to := cmp.Or(values[sendToNode], sheet.To.Default)
	title, offered := sheet.To.Titles[to]
	if !offered && to != newRecipient {
		return fmt.Errorf("%w: %s", errNotRecipient, to)
	}
	open := s.sendable(rec)
	if len(open) == 0 {
		s.close(ctx, ws, rec.ID)
		return nil
	}
	if now := seenOf(rec, open); now != cmp.Or(node.seen, sheet.Drawn) {
		s.edit(ws, sheet.Gen, func(at *sendSheet) { at.Err = errCommentsChanged.Error() })
		s.draw(ctx, ws)
		return nil
	}
	left, right := sides(rec)
	args := editorapi.SendReviewArgs{
		Worktree: rec.Worktree, Review: rec.ID, Base: left, Head: right, Comments: open, Note: values[sendNoteNode], Nrev: s.ports.Nrev,
	}
	if rec.Count != nil {
		args.Reviewed, args.Total = rec.Count.Reviewed, rec.Count.Total
	}
	if args.New = to == newRecipient; !args.New {
		args.Session = to
	}
	res, err := s.ports.Agents.SendToSession(ctx, ws, args)
	if err != nil {
		return err
	}
	s.sentTo(ctx, rec, func(r *Record) {
		r.Recipient, r.RecipientTitle, r.Sent = res.Session, cmp.Or(title, newSessionTitle), len(open)
	})
	return nil
}

func (s *sends) sentTo(ctx context.Context, rec Record, change func(*Record)) {
	ctx = context.WithoutCancel(ctx)
	_, err := s.ports.Records.Update(ctx, rec.ID, func(r *Record) error {
		change(r)
		r.UsedAt = s.ports.Now()
		return nil
	})
	logError("persist review", err)
	s.close(ctx, rec.Workspace, rec.ID)
	s.tell(ctx, rec.ID)
}

func (s *sends) pickStep(ctx context.Context, rec Record, sheet sendSheet, raw json.RawMessage) error {
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("send review: %w", err)
	}
	if rec.Card == nil {
		return errUnknownReview
	}
	ws, list := rec.Workspace, sheet.returns(*rec.Card)
	if to, ok := list.Of(values); ok {
		s.edit(ws, sheet.Gen, func(open *sendSheet) { open.Picked = to.ID })
		return nil
	}
	if list.More(values) {
		s.edit(ws, sheet.Gen, func(open *sendSheet) { open.Level = sheet.Level + 1 })
		s.draw(ctx, ws)
	}
	return nil
}

func (s *sends) submitToCard(ctx context.Context, rec Record, sheet sendSheet, node sheetNode, raw json.RawMessage) error {
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("send review: %w", err)
	}
	if rec.Card == nil {
		return errUnknownReview
	}
	release, err := s.takeTurn(ctx, rec.Worktree)
	if err != nil {
		return s.refused(ctx, rec, err)
	}
	refused := s.sendSheetToCard(ctx, rec.Workspace, sheet.Gen, node, values)
	release()
	if refused == nil || errors.Is(refused, errNotRecipient) {
		return refused
	}
	return s.refused(ctx, rec, refused)
}

func (s *sends) sendSheetToCard(ctx context.Context, ws string, gen int64, node sheetNode, values map[string]any) error {
	rec, sheet, ok := s.sheetOf(ws)
	if !ok || sheet.Gen != gen || rec.Card == nil {
		return nil
	}
	card := *rec.Card
	args := factoryapi.SendReviewArgs{Card: card.ID, From: card.Step, Mode: modePost}
	switch node.name {
	case choicePost:
	case choiceBack:
		to, ok := sheet.returns(card).Of(values)
		if !ok {
			return errNotRecipient
		}
		args.Mode, args.Step = modeSendBack, to.ID
	default:
		return fmt.Errorf("%w: %s", errNotRecipient, node.name)
	}
	if _, err := s.settleTurn(ctx, ws, rec.Worktree); err != nil {
		return err
	}
	list, err := s.ports.Comments.List(ctx, rec.Worktree)
	if err != nil {
		return err
	}
	open := stillOpen(list, nil)
	if len(open) == 0 {
		s.close(ctx, ws, rec.ID)
		return nil
	}
	if seenOf(rec, open) != node.seen {
		return errCommentsChanged
	}
	send := newSendRecord(ws, rec.Worktree, card, open, s.ports.Now())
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

func (s *sends) refused(ctx context.Context, rec Record, refused error) error {
	if err := s.open(ctx, rec.ID); err != nil {
		return refused
	}
	why := refused.Error()
	if pe, ok := pluginsdk.PluginErrorOf(refused); ok {
		why = pe.Message
	}
	s.mu.Lock()
	if sheet := s.sheets[rec.Workspace]; sheet != nil && sheet.Review == rec.ID {
		sheet.Err = why
	}
	s.mu.Unlock()
	s.draw(ctx, rec.Workspace)
	return nil
}

func logError(what string, err error) {
	pluginsdk.LogError("editors", what, err)
}
