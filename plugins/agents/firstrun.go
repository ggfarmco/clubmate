package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	firstRunKey = "firstRun"
	hintSpent   = "-"

	firstPrompt  = "Find one small bug, fix it and run the tests"
	needsYouNote = "The agent waits until you answer. Anything waiting also shows under Needs you and in notifications."
	phoneOffer   = "Answer %s from your iPhone when you step away."
	phonePair    = "Pair iPhone…"
	phoneNotNow  = "Not now"

	remoteStatusCmd     = cmdid.RemoteStatus
	remoteOfferCmd      = cmdid.RemoteOffer
	remoteDismissCmd    = cmdid.RemoteDismissOffer
	remoteChangedTopic  = "remote.changed"
	companionOfferState = "offer"
	actPhoneNotNow      = "phoneNotNow"
)

type firstStepsCore interface {
	renderAll(ctx context.Context)
}

type firstSteps struct {
	core           firstStepsCore
	host           *pluginsdk.Host
	firstRun       firstRun
	companionState companionWatch
}

type firstRunHints struct {
	ChoiceOpen bool   `json:"choiceOpen,omitempty"`
	EmptyFirst bool   `json:"emptyFirst,omitempty"`
	Session    string `json:"session,omitempty"`
	NeedsYou   string `json:"needsYou,omitempty"`
	Phone      string `json:"phone,omitempty"`
}

type hintStore interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
}

type firstRun struct {
	mu    sync.Mutex
	kv    hintStore
	hints firstRunHints
}

type companionWatch struct {
	state atomic.Pointer[string]
}

func spentHints() firstRunHints {
	return firstRunHints{EmptyFirst: true, Session: hintSpent, NeedsYou: hintSpent, Phone: hintSpent}
}

func (f *firstRun) load(ctx context.Context, kv hintStore, existing bool) error {
	var h firstRunHints
	found, err := kv.StorageGet(ctx, firstRunKey, &h)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kv = kv
	if found {
		f.hints = h
		return nil
	}
	if !existing {
		f.hints = firstRunHints{ChoiceOpen: true}
		return nil
	}
	f.hints = spentHints()
	return kv.StorageSet(ctx, firstRunKey, f.hints)
}

func (f *firstRun) get() firstRunHints {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hints
}

func (f *firstRun) claim(change func(*firstRunHints) bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := f.hints
	if !change(&next) {
		return false
	}
	if f.kv != nil {
		if err := f.kv.StorageSet(pluginsdk.Own("keep the first-run hints"), firstRunKey, next); err != nil {
			fmt.Fprintln(os.Stderr, "agents: store first-run hints:", err)
			return false
		}
	}
	f.hints = next
	return true
}

func hintKey(sid, id string) string {
	return sid + "/" + id
}

func firstSessionKind(rec record) bool {
	return rec.Aside == nil && !rec.restricted() && !rec.lean()
}

func (fs *firstSteps) firstSessionCreated(rec record) {
	if !firstSessionKind(rec) {
		return
	}
	fs.firstRun.claim(func(h *firstRunHints) bool {
		if h.Session != "" {
			return false
		}
		h.Session, h.EmptyFirst = rec.ID, true
		return true
	})
}

func (fs *firstSteps) firstPermission(sid, request string) {
	fs.firstRun.claim(func(h *firstRunHints) bool {
		if h.NeedsYou != "" {
			return false
		}
		h.NeedsYou = hintKey(sid, request)
		return true
	})
}

func (fs *firstSteps) choiceMade() {
	fs.firstRun.claim(func(h *firstRunHints) bool {
		made := h.ChoiceOpen
		h.ChoiceOpen = false
		return made
	})
}

func (fs *firstSteps) firstTurnDone(s *session, turn int) {
	fs.choiceMade()
	rec := s.snapshot()
	if !fs.firstRun.phoneDue(rec.ID) {
		return
	}
	go func() {
		state, ok := fs.firstRun.offerPhone(rec.ID, turn, func() (string, error) {
			var st remoteStatus
			err := fs.host.RunCommand(fs.host.Own("offer the phone after the first turn"), remoteOfferCmd, "", nil, &st)
			return st.Companion.State, err
		})
		if ok {
			fs.setCompanion(state)
		}
	}()
}

func (f *firstRun) phoneDue(sid string) bool {
	h := f.get()
	return h.Phone == "" && h.Session == sid
}

func (f *firstRun) offerPhone(sid string, turn int, offer func() (string, error)) (string, bool) {
	if !f.phoneDue(sid) {
		return "", false
	}
	state, err := offer()
	if err != nil {
		logError("offer a phone", err)
		return "", false
	}
	claimed := f.claim(func(h *firstRunHints) bool {
		if h.Phone != "" || h.Session != sid {
			return false
		}
		h.Phone = hintKey(sid, strconv.Itoa(turn))
		return true
	})
	return state, claimed
}

func (fs *firstSteps) suggestionFor(rec record) string {
	if rec.Turns > 0 || rec.closed() || fs.firstRun.get().Session != rec.ID {
		return ""
	}
	return firstPrompt
}

func permissionNote(needsYou, sid string, en *entry) string {
	if en.Kind != entryPermission || en.Outcome != nil || needsYou != hintKey(sid, en.ID) {
		return ""
	}
	return needsYouNote
}

func (fs *firstSteps) emptyFirst() bool {
	return !fs.firstRun.get().EmptyFirst
}

func (fs *firstSteps) offerTurn(sid string) int {
	if fs.companion() != companionOfferState {
		return 0
	}
	rest, ok := strings.CutPrefix(fs.firstRun.get().Phone, sid+"/")
	if !ok {
		return 0
	}
	turn, _ := strconv.Atoi(rest)
	return turn
}

func offerRow(sid, agentID string) sdui.Node {
	pair := sdui.WithClientAction(sdui.WithVariant(sdui.Button(sid+"/phone/pair", phonePair, ""), sdui.VariantSecondary), sdui.ClientPairDevice)
	notNow := sdui.WithAction(sdui.WithVariant(sdui.Button(sid+"/phone/not-now", phoneNotNow, ""), sdui.VariantGhost), actPhoneNotNow)
	return sdui.Offer(sid+"/phone/offer", fmt.Sprintf(phoneOffer, agentLabel(agentID)), "iphone", pair, notNow)
}

type remoteStatus struct {
	Computer struct {
		Name string `json:"name"`
	} `json:"computer"`
	Companion struct {
		State string `json:"state"`
	} `json:"companion"`
}

func (fs *firstSteps) companion() string {
	if p := fs.companionState.state.Load(); p != nil {
		return *p
	}
	return ""
}

func (fs *firstSteps) setCompanion(state string) {
	if old := fs.companionState.state.Swap(&state); old != nil && *old == state {
		return
	}
	if fs.firstRun.get().Phone == "" || fs.firstRun.get().Phone == hintSpent {
		return
	}
	fs.core.renderAll(fs.host.Own("redraw the phone offer"))
}

func (fs *firstSteps) loadCompanion(ctx context.Context) {
	var st remoteStatus
	if err := fs.host.RunCommand(ctx, remoteStatusCmd, "", nil, &st); err != nil {
		return
	}
	fs.setCompanion(st.Companion.State)
}

func (fs *firstSteps) phoneNotNow(ctx context.Context, caller string) error {
	var st remoteStatus
	if err := fs.host.RunCommandFor(ctx, caller, remoteDismissCmd, "", nil, &st); err != nil {
		return err
	}
	fs.setCompanion(st.Companion.State)
	return nil
}
