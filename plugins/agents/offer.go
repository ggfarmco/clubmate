package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	entryOffer     = "offer"
	kindOffer      = "offer"
	kindOfferState = "offer/state"
	offerIDPrefix  = "of-"
	offerNode      = "/offer/"

	offerOffered = "offered"
	offerTaken   = "taken"
	offerUsed    = "used"
	offerGone    = "gone"
	offerEnded   = "ended"

	moveScratch  = "scratch"
	moveTerminal = "terminal"
	movePlace    = "place"
	moveBrowser  = "browser"
	moveSettings = "settings"

	handoffGrace = 15 * time.Second

	offerHead          = "offer"
	browserHead        = "browser handoff · waits for you"
	handoffTaken       = "You have the browser"
	handoffAgentWaits  = "the agent waits"
	handoffTakenDetail = "the agent waits until you hand it back"
	handoffTakenWord   = "taken over"
	handoffDoneLine    = "Browser handoff · done · %s"
	handoffMissedLine  = "Browser handoff · no human · after %s · the agent went on"
	handoffRowWord     = "browser handoff"
	offerRowHelp       = "An offer waits"
	rootGoneReason     = "The worktree was removed."
	fileGoneReason     = "The file is gone."
	terminalGoneReason = "The terminal was closed."
	reviewGoneReason   = "The review was closed."
	unknownReviewText  = "unknown review"
)

var (
	errOfferUser   = errors.New("only the user takes an offer")
	errOfferCaller = errors.New("offers come from Clubmate's plugins, not from an agent session")
	errNoOffer     = errors.New("not an offer of this session")
	errBadOffer    = errors.New("an offer needs a known tool and a label")
	errOfferHome   = errors.New("an agent never moves the Mac: its offer goes to its own workspace, and this session is not in the workspace asked for")
)

type offerLook struct {
	icon, button, done, did string
}

var offerLooks = map[string]offerLook{
	contract.OfferOpen:           {icon: "doc", button: "Open", done: "Open ", did: "Opened "},
	contract.OfferQuickfix:       {icon: "list.bullet", button: "Show", done: "Show ", did: "Showed "},
	contract.OfferReview:         {icon: "arrow.triangle.branch", button: "Open", done: "Open ", did: "Opened "},
	contract.OfferTerminal:       {icon: "apple.terminal", button: "Show", done: "Show ", did: "Showed "},
	contract.OfferFocus:          {icon: "arrow.right.to.line", button: "Go", done: "Go to ", did: "Went to "},
	contract.OfferWorktreeSwitch: {icon: "chevron.left.forwardslash.chevron.right", button: "Open", done: "Open ", did: "Opened "},
	contract.OfferWorktreeNew:    {icon: "chevron.left.forwardslash.chevron.right", button: "Open", done: "Open ", did: "Opened "},
	contract.OfferBrowser:        {icon: "globe", button: "Take over"},
	contract.OfferSecret:         {icon: "key", button: "Add…", done: "Add ", did: "Opened the sheet to add "},
}

type offerCard struct {
	Tool   string    `json:"tool"`
	Label  string    `json:"label"`
	Detail string    `json:"detail,omitempty"`
	State  string    `json:"state"`
	Reason string    `json:"reason,omitempty"`
	Result string    `json:"result,omitempty"`
	At     time.Time `json:"at,omitzero"`
	Until  time.Time `json:"until,omitzero"`

	args contract.OfferArgs
	seen bool
}

func (c offerCard) waits() bool {
	return c.State == offerOffered || c.State == offerTaken
}

type offerState struct {
	offers    []*entry
	nextOffer int
}

type offerPayload struct {
	ID     string             `json:"id"`
	Tool   string             `json:"tool"`
	Label  string             `json:"label"`
	Detail string             `json:"detail,omitempty"`
	Args   contract.OfferArgs `json:"args"`
}

type offerChange struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Result string `json:"result,omitempty"`
}

type offerRef struct {
	ID       string `json:"id"`
	Root     string `json:"root,omitempty"`
	Path     string `json:"path,omitempty"`
	Terminal string `json:"terminal,omitempty"`
}

type offerTakeArgs struct {
	Session string `json:"session"`
	Offer   string `json:"offer"`
}

type offerMove struct {
	Kind     string `json:"kind"`
	Root     string `json:"root,omitempty"`
	Session  string `json:"session,omitempty"`
	Terminal string `json:"terminal,omitempty"`
	Section  string `json:"section,omitempty"`
	Slot     string `json:"slot,omitempty"`
	Node     string `json:"node,omitempty"`
	Plugin   string `json:"plugin,omitempty"`
}

type offerTakeResult struct {
	Move *offerMove `json:"move,omitempty"`
	Note string     `json:"note,omitempty"`
}

func (r record) browserWaits() bool {
	return !r.closed() && !r.BrowserUntil.IsZero() && time.Now().Before(r.BrowserUntil.Add(handoffGrace))
}

func (s *session) applyOffer(e envelope) {
	var p offerPayload
	if json.Unmarshal(e.Payload, &p) != nil || p.ID == "" {
		return
	}
	en := s.upsert(entryOffer, p.ID, e.Turn)
	card := &offerCard{Tool: p.Tool, Label: p.Label, Detail: p.Detail, State: offerOffered, args: p.Args}
	if p.Tool == contract.OfferBrowser {
		card.Until = e.TS.Add(time.Duration(p.Args.Timeout) * time.Second)
	}
	en.Offer = card
	s.offers = append(s.offers, en)
	s.nextOffer++
	s.countOffers()
}

func (s *session) applyOfferState(e envelope) {
	var p offerChange
	if json.Unmarshal(e.Payload, &p) != nil {
		return
	}
	s.editOffers(func(id string, c *offerCard) bool {
		if id != p.ID {
			return false
		}
		c.State, c.Reason, c.Result, c.At = p.State, p.Reason, p.Result, e.TS
		return true
	})
}

func (s *session) seeOffers() {
	s.editOffers(func(_ string, c *offerCard) bool {
		if c.seen || !c.waits() || c.Tool == contract.OfferBrowser {
			return false
		}
		c.seen = true
		return true
	})
}

func (s *session) endHandoffs(turn int, at time.Time) {
	s.editOffers(func(id string, c *offerCard) bool {
		i := slices.IndexFunc(s.offers, func(en *entry) bool { return en.ID == id })
		if c.Tool != contract.OfferBrowser || !c.waits() || s.offers[i].Turn != turn {
			return false
		}
		c.State, c.Result, c.At = offerEnded, contract.HandoffNoHuman, at
		return true
	})
}

func (s *session) editOffers(edit func(id string, c *offerCard) bool) {
	for _, en := range s.offers {
		card := *en.Offer
		if !edit(en.ID, &card) {
			continue
		}
		s.touch(en)
		en.Offer = &card
	}
	s.countOffers()
}

func (s *session) countOffers() {
	var refs []offerRef
	var until time.Time
	for _, en := range s.offers {
		c := en.Offer
		switch {
		case !c.waits():
		case c.Tool == contract.OfferBrowser:
			until = c.Until
		case !c.seen:
			ref := offerRef{ID: en.ID, Root: c.args.Root, Terminal: c.args.Terminal}
			if c.args.Exists {
				ref.Path = c.args.Path
			}
			refs = append(refs, ref)
		}
	}
	s.rec.Offers, s.rec.BrowserUntil = refs, until
}

func (s *session) postOffer(p offerPayload) string {
	s.mu.Lock()
	s.loadLocked()
	p.ID = offerIDPrefix + strconv.Itoa(s.nextOffer+1)
	s.recordLocked(s.actor(), kindOffer, p)
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return p.ID
}

func (s *session) offer(id string) (offerCard, bool) {
	defer s.lockLoaded()()
	for _, en := range s.offers {
		if en.ID == id {
			return *en.Offer, true
		}
	}
	return offerCard{}, false
}

func (s *session) setOffer(actor string, change offerChange) {
	s.mu.Lock()
	s.loadLocked()
	s.recordLocked(actor, kindOfferState, change)
	s.mu.Unlock()
	s.changed(changeStatus, true)
}

func (a *app) offerSource(cmd pluginsdk.CommandRun) bool {
	return !cmd.Agent && (cmd.Via != "" || a.session(cmd.Caller) == nil)
}

func (a *app) offerCommand(ctx context.Context, cmd pluginsdk.CommandRun, args contract.OfferRequest) (any, error) {
	if !a.offerSource(cmd) {
		return nil, errOfferCaller
	}
	if _, ok := offerLooks[args.Tool]; !ok || strings.TrimSpace(args.Label) == "" {
		return nil, errBadOffer
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if errors.Is(err, errNoSession) {
		return nil, fmt.Errorf("%w: %w", errOfferHome, err)
	}
	if err != nil {
		return nil, err
	}
	if s.snapshot().closed() {
		return nil, errClosed
	}
	s.openMu.Lock()
	defer s.openMu.Unlock()
	id := s.postOffer(offerPayload{Tool: args.Tool, Label: args.Label, Detail: args.Detail, Args: args.Args})
	a.notes.persist(ctx, s)
	return contract.OfferResult{Offer: id}, a.render(ctx, cmd.WorkspaceID)
}

func (a *app) offerEndCommand(ctx context.Context, cmd pluginsdk.CommandRun, args contract.OfferEnd) (any, error) {
	if !a.offerSource(cmd) {
		return nil, errOfferCaller
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	s.openMu.Lock()
	defer s.openMu.Unlock()
	card, ok := s.offer(args.Offer)
	if !ok || card.Tool != contract.OfferBrowser {
		return nil, errNoOffer
	}
	result := contract.HandoffNoHuman
	if args.Result == contract.HandoffDone {
		result = contract.HandoffDone
	}
	s.setOffer(actorClubmate, offerChange{ID: args.Offer, State: offerEnded, Result: result})
	a.notes.persist(ctx, s)
	return nil, a.render(ctx, cmd.WorkspaceID)
}

func (a *app) offerTakeCommand(ctx context.Context, cmd pluginsdk.CommandRun, args offerTakeArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errOfferUser
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	s.openMu.Lock()
	defer s.openMu.Unlock()
	card, ok := s.offer(args.Offer)
	if !ok {
		return nil, errNoOffer
	}
	if !card.waits() {
		return offerTakeResult{}, nil
	}
	reason := offerProblem(card.args.Root, offeredPath(card.args))
	if reason == "" && card.args.Terminal != "" {
		reason, err = a.terminalProblem(ctx, cmd.WorkspaceID, card.args.Terminal)
		if err != nil {
			return nil, err
		}
	}
	if reason == "" {
		if reason, err = a.replayOffer(ctx, cmd.WorkspaceID, card); err != nil {
			return nil, err
		}
	}
	change := offerChange{ID: args.Offer, State: offerUsed}
	result := offerTakeResult{}
	switch {
	case reason != "":
		change.State, change.Reason = offerGone, reason
		result.Note = reason
	case card.Tool == contract.OfferBrowser:
		change.State = offerTaken
		result.Move = moveFor(s.snapshot(), card)
	default:
		result.Move = moveFor(s.snapshot(), card)
	}
	s.setOffer(actorUser, change)
	a.notes.persist(ctx, s)
	return result, a.render(ctx, cmd.WorkspaceID)
}

func (a *app) replayOffer(ctx context.Context, workspaceID string, card offerCard) (string, error) {
	args := card.args
	switch card.Tool {
	case contract.OfferOpen:
		return "", a.host.RunCommand(ctx, openCmd, workspaceID, editorapi.OpenArgs{Path: args.Path, Line: args.Line, Col: args.Col}, nil)
	case contract.OfferQuickfix:
		return "", a.host.RunCommand(ctx, cmdid.EditorQuickfix, workspaceID, map[string]any{"title": args.Title, "items": args.Items}, nil)
	case contract.OfferReview:
		err := a.host.RunCommand(ctx, reviewShowCmd, workspaceID, map[string]string{"id": args.Review}, nil)
		if err != nil && strings.Contains(err.Error(), unknownReviewText) {
			return reviewGoneReason, nil
		}
		return "", err
	case contract.OfferSecret:
		var opened secretsapi.RequestOpened
		err := a.host.RunCommand(ctx, cmdid.SecretsRequestOpen, workspaceID, secretsapi.RequestOpen{Request: args.Request}, &opened)
		return opened.Gone, err
	}
	return "", nil
}

func moveFor(rec record, card offerCard) *offerMove {
	args := card.args
	switch card.Tool {
	case contract.OfferOpen:
		if args.Section != "" && args.Section != editorSection {
			return &offerMove{Kind: movePlace, Section: args.Section, Slot: args.Slot}
		}
	case contract.OfferTerminal:
		return &offerMove{Kind: moveTerminal, Terminal: args.Terminal}
	case contract.OfferBrowser:
		return &offerMove{Kind: moveBrowser, Session: rec.ID}
	case contract.OfferSecret:
		return &offerMove{Kind: moveSettings, Plugin: args.Plugin}
	case contract.OfferFocus:
		if args.Section != editorSection || args.Root == "" {
			return &offerMove{Kind: movePlace, Section: args.Section, Slot: args.Slot, Node: args.Node}
		}
	}
	move := &offerMove{Kind: moveScratch, Root: args.Root}
	if rec.Worktree == args.Root {
		move.Session = rec.ID
	}
	return move
}

func offeredPath(args contract.OfferArgs) string {
	if !args.Exists {
		return ""
	}
	return args.Path
}

func offerProblem(root, path string) string {
	gone := func(p string) bool {
		if p == "" {
			return false
		}
		_, err := os.Stat(p)
		return errors.Is(err, fs.ErrNotExist)
	}
	switch {
	case gone(root):
		return rootGoneReason
	case gone(path):
		return fileGoneReason
	}
	return ""
}

func (a *app) terminalProblem(ctx context.Context, workspaceID, id string) (string, error) {
	if slices.ContainsFunc(a.tools.of(workspaceID).terminals, func(t terminalInstance) bool { return t.ID == id }) {
		return "", nil
	}
	sessions, err := a.host.ListSessions(ctx, workspaceID, false)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(sessions, func(s pluginsdk.Session) bool { return s.ID == id }) {
		return "", nil
	}
	return terminalGoneReason, nil
}

func (a *app) sweepOffers(ctx context.Context, workspaceID string, terminals bool) {
	for _, rec := range a.roster.records(a, workspaceID, func(r *record) bool { return len(r.Offers) > 0 }) {
		for _, ref := range rec.Offers {
			reason := offerProblem(ref.Root, ref.Path)
			if reason == "" && terminals && ref.Terminal != "" {
				var err error
				if reason, err = a.terminalProblem(ctx, workspaceID, ref.Terminal); err != nil {
					fmt.Fprintln(os.Stderr, "agents: offers:", err)
				}
			}
			if s := a.session(rec.ID); s != nil && reason != "" {
				s.setOffer(actorClubmate, offerChange{ID: ref.ID, State: offerGone, Reason: reason})
			}
		}
	}
}

func offerEntryNode(sc screen, en *entry) (sdui.Node, bool) {
	c := en.Offer
	if c == nil {
		return sdui.Node{}, false
	}
	look := offerLooks[c.Tool]
	sid := sc.View.Session.ID
	p := sdui.ToolOfferProps{Offer: en.ID, Session: sid, Icon: look.icon, Header: offerHead, State: c.State, Text: c.Label, Detail: c.Detail, Button: look.button}
	browser := c.Tool == contract.OfferBrowser
	state := c.State
	if browser && c.waits() && sc.Now.After(c.Until.Add(handoffGrace)) {
		state = offerEnded
	}
	switch {
	case state == offerGone:
		p.State, p.Detail, p.Button = offerGone, c.Reason, ""
	case state == offerUsed:
		line := look.did + strings.TrimPrefix(c.Label, look.done)
		p = sdui.ToolOfferProps{Offer: en.ID, Session: sid, Icon: look.icon, State: offerUsed, Text: line + " · " + c.At.Local().Format(clockForm)}
	case state == offerEnded:
		line := fmt.Sprintf(handoffDoneLine, c.At.Local().Format(clockForm))
		if c.Result != contract.HandoffDone {
			line = fmt.Sprintf(handoffMissedLine, spanWords(c.args.Timeout))
		}
		p = sdui.ToolOfferProps{Offer: en.ID, Session: sid, Icon: look.icon, State: offerUsed, Text: line}
	case browser:
		p.Header, p.Tone, p.Detail, p.Browser = browserHead, toneWarning, handoffAgentWaits, true
		p.Until = c.Until.UTC().Format(time.RFC3339)
		if state == offerTaken {
			p.Text, p.Detail, p.Button, p.Word, p.Until = handoffTaken, handoffTakenDetail, "", handoffTakenWord, ""
		}
	}
	return sdui.ToolOffer(sid+offerNode+cmp.Or(en.ID, offerIDPrefix), p), true
}

func spanWords(seconds int) string {
	if seconds >= 60 && seconds%60 == 0 {
		return strconv.Itoa(seconds/60) + " min"
	}
	return strconv.Itoa(seconds) + " s"
}
