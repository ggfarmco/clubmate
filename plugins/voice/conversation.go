package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/id"
	"clubmate/plugins/internal/agentsapi"
)

const (
	modeConversation = "conversation"

	convOff       = "off"
	convLoading   = "loading"
	convWaiting   = "waiting"
	convSpeaking  = "speaking"
	convListening = "listening"
	convSending   = "sending"
	convAsleep    = "asleep"

	conversationKey   = "conversation"
	conversationTopic = "voice.conversation-changed"
	speechPrefix      = "vs"

	speechWait     = 2 * time.Second
	keptSpeeches   = 4
	convDeviceMac  = "mac"
	ownerMac       = "mac"
	ownerPhone     = "phone"
	convSectionAgt = "agents"
)

var (
	errConvUserOnly = errors.New("only the user turns voice mode on")
	errConvNotHere  = errors.New("voice mode is not on in this workspace")
	errConvNoTarget = errors.New("voice mode needs a session")
	errConvPaused   = errors.New("voice mode is paused while Clubmate is not the active app")
	errConvOwner    = errors.New("voice mode is on another device")
	errConvNoDevice = errors.New("voice mode needs a device")
	errConvMuted    = errors.New("voice mode is muted")
	errConvGate     = errors.New("the client gate is for the phone only")
)

type conversation struct {
	Workspace  string `json:"workspace"`
	Session    string `json:"session"`
	Device     string `json:"device"`
	Owner      string `json:"owner,omitempty"`
	Muted      bool   `json:"muted,omitempty"`
	Quiet      bool   `json:"quiet,omitempty"`
	LastTurn   int    `json:"lastTurn,omitempty"`
	LastStatus string `json:"lastStatus,omitempty"`
	LastKey    string `json:"lastKey,omitempty"`
}

type ConversationState struct {
	Session   string     `json:"session,omitempty"`
	Workspace string     `json:"workspace,omitempty"`
	Title     string     `json:"title,omitempty"`
	Phase     string     `json:"phase"`
	Speech    *SpeechRef `json:"speech,omitempty"`
	Utterance string     `json:"utterance,omitempty"`
	Error     string     `json:"error,omitempty"`
	Chime     int        `json:"chime"`
	Paused    bool       `json:"paused,omitempty"`
	SendAt    string     `json:"sendAt,omitempty"`
	UndoMs    int        `json:"undoMs,omitempty"`
	Turn      int        `json:"turn,omitempty"`
	End       string     `json:"end,omitempty"`
	Rev       int        `json:"rev"`

	Mic          bool   `json:"mic"`
	Hold         bool   `json:"hold,omitempty"`
	Working      bool   `json:"working,omitempty"`
	Barge        bool   `json:"barge,omitempty"`
	Sent         int    `json:"sent,omitempty"`
	Said         string `json:"said,omitempty"`
	AsleepWhy    string `json:"asleepWhy,omitempty"`
	Confirm      string `json:"confirm,omitempty"`
	Input        string `json:"input,omitempty"`
	Microphone   string `json:"microphone,omitempty"`
	Route        string `json:"route,omitempty"`
	Echo         bool   `json:"echo,omitempty"`
	CancelEcho   bool   `json:"cancelEcho,omitempty"`
	SpeakerBarge bool   `json:"speakerBarge,omitempty"`

	Loading *loadProgress `json:"loading,omitempty"`

	FirstRun bool `json:"firstRun,omitempty"`

	Owner       string `json:"owner,omitempty"`
	OwnerDevice string `json:"ownerDevice,omitempty"`
	Muted       bool   `json:"muted,omitempty"`
	Quiet       bool   `json:"quiet,omitempty"`
	CallQuiet   bool   `json:"callQuiet,omitempty"`
}

type SpeechRef struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type conversationChanged struct {
	Workspace string `json:"workspace"`
	Rev       int    `json:"rev"`
}

type conversationSetArgs struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	On        bool   `json:"on"`
	Device    string `json:"device"`
	phone     bool
}

type activeArgs struct {
	Active bool `json:"active"`
}

type pendingSpeech struct {
	text string
	mic  bool
}

type speechArgs struct {
	Speech string `json:"speech"`
	Offset int    `json:"offset"`
	phone  bool
}

type speechResult struct {
	PCM  []byte `json:"pcm"`
	Next int    `json:"next"`
	Done bool   `json:"done"`
}

type spokenArgs struct {
	Speech     string `json:"speech"`
	Stopped    bool   `json:"stopped"`
	PositionMs int    `json:"positionMs"`
	Held       bool   `json:"held"`
	phone      bool
}

type speech struct {
	id   string
	text string
	mic  bool
	buf  *speechBuf

	began time.Time
}

type convState struct {
	mu       sync.Mutex
	rec      conversation
	state    ConversationState
	speeches []*speech
	sum      cleaner
	turns    chan agentsapi.Turn
	pending  *pendingSpeech
	listen   bool

	progress  chan agentsapi.Progress
	prog      progressState
	psum      cleaner
	asum      cleaner
	ackAt     time.Time
	barge     *bargeState
	warm      string
	interrupt *interruption
	asked     bool
	positions map[string]time.Duration
	confirmAt stopper
	confirmID string
	macPaused bool
}

func (v *voice) conversationInit(ctx context.Context) {
	if runtime.GOOS == "linux" {
		return
	}
	var rec conversation
	_, err := v.h.StorageGet(ctx, conversationKey, &rec)
	logError("load conversation", err)
	s, _, err := v.loadSettings(ctx)
	logError("load settings", err)
	mics := v.loadMicrophones(ctx)
	c := v.conv
	var sum, psum, asum cleaner
	if rec.Session != "" {
		sum, psum, asum = v.summarizer(), v.progressor(), v.acker()
	}
	c.mu.Lock()
	c.state = ConversationState{Phase: convOff, Rev: 1, Input: microphoneInput(mics, s.Microphone), Microphone: s.Microphone}
	if rec.Session != "" {
		c.rec = rec
		c.state.Phase, c.state.Session, c.state.Workspace = convLoading, rec.Session, rec.Workspace
		c.state.Owner, c.state.OwnerDevice, c.state.Muted, c.state.Quiet = rec.owner(), rec.ownerDevice(), rec.Muted, rec.Quiet
		c.sum, c.psum, c.asum = sum, psum, asum
	}
	c.state.derive()
	on := rec.Session != ""
	c.mu.Unlock()
	go v.turnWorker(ctx)
	go v.progressWorker(ctx)
	v.convPublish()
	if on {
		go v.resumeConversation(ctx)
	}
}

func (v *voice) resumeConversation(ctx context.Context) {
	v.convLife.Lock()
	defer v.convLife.Unlock()
	if v.conversation().Phase == convOff {
		return
	}
	v.conversationTitle(ctx)
	logError("start the turn detector", v.turns().warm())
	logError("start the speech engine", v.voiceSpeaker().warm())
	v.enginesChanged()
}

func (v *voice) conversation() ConversationState {
	v.conv.mu.Lock()
	defer v.conv.mu.Unlock()
	return v.conv.state
}

func (v *voice) setConversation(ctx context.Context, args conversationSetArgs, agent bool) (ConversationState, error) {
	if runtime.GOOS == "linux" {
		return ConversationState{}, errConvNotHere
	}
	if agent {
		return ConversationState{}, errConvUserOnly
	}
	v.convLife.Lock()
	defer v.convLife.Unlock()
	if !args.On {
		v.conversationOff()
		return v.conversation(), nil
	}
	if args.Workspace == "" || !agentsapi.Valid(args.Session) {
		return ConversationState{}, errConvNoTarget
	}
	s, _, err := v.loadSettings(ctx)
	if err != nil {
		return ConversationState{}, err
	}
	mics := v.loadMicrophones(ctx)
	if !s.Enabled {
		return ConversationState{}, errVoiceOff
	}
	if args.phone && args.Device == "" {
		return ConversationState{}, errConvNoDevice
	}
	c := v.conv
	c.mu.Lock()
	if c.rec.Session == args.Session && c.rec.Workspace == args.Workspace {
		same := c.rec.owner() == ownerOf(args.phone) && (!args.phone || c.rec.Device == args.Device)
		st := c.state
		c.mu.Unlock()
		if same {
			return st, nil
		}
		return v.takeOver(args), nil
	}
	c.mu.Unlock()
	v.conversationOff()
	sp := v.voiceSpeaker()
	sum, psum, asum := v.summarizer(), v.progressor(), v.acker()
	c.mu.Lock()
	c.rec = conversation{Workspace: args.Workspace, Session: args.Session, Device: convDeviceMac, Owner: ownerOf(args.phone)}
	if args.phone {
		c.rec.Device = args.Device
	}
	c.state = ConversationState{Session: args.Session, Workspace: args.Workspace, Phase: convLoading, Chime: c.state.Chime, Paused: c.macPaused && !args.phone, Rev: c.state.Rev, Route: c.state.Route, Echo: c.state.Echo, SpeakerBarge: *s.SpeakerBarge, Input: microphoneInput(mics, s.Microphone), Microphone: s.Microphone, Owner: c.rec.Owner, OwnerDevice: c.rec.ownerDevice()}
	c.state.FirstRun = v.firstRun(ctx)
	c.state.derive()
	c.pending, c.listen = nil, false
	c.sum, c.psum, c.asum = sum, psum, asum
	c.ackAt = time.Time{}
	c.prog, c.barge, c.interrupt, c.confirmID, c.asked = progressState{}, nil, nil, "", false
	rec := c.rec
	c.mu.Unlock()
	logf("mode on session=%s workspace=%s", rec.Session, rec.Workspace)
	logError("store conversation", v.h.StorageSet(ctx, conversationKey, rec))
	v.conversationTitle(ctx)
	logError("start the turn detector", v.turns().warm())
	if err := sp.warm(); err != nil {
		logError("start the speech engine", err)
	}
	v.enginesChanged()
	return v.conversation(), nil
}

func (v *voice) restock(slot func(*convState) *cleaner, start func() cleaner) {
	next := start()
	c := v.conv
	c.mu.Lock()
	if p := slot(c); *p == nil && c.rec.Session != "" {
		*p, next = next, nil
	}
	c.mu.Unlock()
	if next != nil {
		next.Close()
	}
}

func (v *voice) conversationOff() {
	c := v.conv
	c.mu.Lock()
	if c.rec.Session == "" {
		c.mu.Unlock()
		return
	}
	sp, uid, ws, sum, psum, asum := c.current(), c.state.Utterance, c.rec.Workspace, c.sum, c.psum, c.asum
	c.rec, c.sum, c.psum, c.asum, c.positions, c.ackAt = conversation{}, nil, nil, nil, nil, time.Time{}
	c.state = ConversationState{Phase: convOff, Chime: c.state.Chime, Paused: c.macPaused, Rev: c.state.Rev, Route: c.state.Route, Echo: c.state.Echo, SpeakerBarge: c.state.SpeakerBarge, Input: c.state.Input, Microphone: c.state.Microphone}
	c.state.derive()
	c.pending, c.listen = nil, false
	stopTimer(c.prog.quiet)
	stopTimer(c.confirmAt)
	if c.barge != nil {
		stopTimer(c.barge.timer)
	}
	c.prog, c.barge, c.interrupt, c.confirmID, c.asked = progressState{}, nil, nil, "", false
	c.mu.Unlock()
	logf("mode off workspace=%s", ws)
	if sp != nil {
		v.voiceSpeaker().Cancel(sp.id)
	}
	if uid != "" {
		logError("cancel the conversation utterance", ignoreUnknown(v.cancel(ws, uid)))
	}
	if sum != nil {
		sum.Close()
	}
	if psum != nil {
		psum.Close()
	}
	if asum != nil {
		asum.Close()
	}
	v.voiceSpeaker().release()
	v.turns().release()
	logError("store conversation", v.h.StorageSet(v.ctx, conversationKey, conversation{}))
	v.convPublish()
}

func (v *voice) conversationTitle(ctx context.Context) {
	c := v.conv
	c.mu.Lock()
	ws, sid := c.rec.Workspace, c.rec.Session
	c.mu.Unlock()
	if sid == "" {
		return
	}
	var sessions []turnSession
	if err := v.h.RunCommand(ctx, cmdid.AgentsSessions, ws, map[string]string{"session": sid}, &sessions); err != nil {
		logError("conversation title", err)
		return
	}
	for _, s := range sessions {
		if s.ID == sid {
			v.convUpdate(func(st *ConversationState) bool {
				if st.Session != sid {
					return false
				}
				st.Title = s.Title
				return true
			})
		}
	}
}

func (v *voice) enginesChanged() {
	sp, trn := v.voiceSpeaker(), v.turns()
	spFailed, trnFailed := sp.Failed(), trn.Failed()
	ready := (sp.Ready() || spFailed != nil) && (trn.Ready() || trnFailed != nil)
	failed := cmp.Or(spFailed, trnFailed)
	loading := sp.Loading()
	v.convUpdate(func(st *ConversationState) bool {
		if st.Phase != convLoading {
			return false
		}
		if !ready {
			st.Loading = loading
			return loading != nil
		}
		st.Phase, st.Loading = convWaiting, nil
		if failed != nil {
			st.Error = failed.Error()
		}
		return true
	})
}

func (v *voice) reviveTurns() {
	if !v.convLife.TryLock() {
		return
	}
	defer v.convLife.Unlock()
	if v.conversation().Phase == convOff {
		return
	}
	logError("restart the turn detector", v.turns().warm())
}

func (v *voice) conversationEvent(ev json.RawMessage) {
	var t agentsapi.Turn
	if err := json.Unmarshal(ev, &t); err != nil {
		logError("decode agents.turn", err)
		return
	}
	select {
	case v.conv.turns <- t:
	default:
		logError("agents.turn", fmt.Errorf("queue full; dropped turn %d of %s", t.Turn, t.Session))
	}
}

func (v *voice) turnWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-v.conv.turns:
			v.onTurn(ctx, t)
		}
	}
}

func (v *voice) onTurn(ctx context.Context, t agentsapi.Turn) {
	c := v.conv
	c.mu.Lock()
	rec, sum, silent := c.rec, c.sum, c.silent()
	c.mu.Unlock()
	if rec.Session == "" || t.Session != rec.Session || t.Workspace != rec.Workspace || t.Turn < rec.LastTurn {
		return
	}
	if t.Turn == rec.LastTurn && rec.LastStatus == statusDone {
		return
	}
	text, mic, key := "", false, ""
	if silent {
		mic = !t.Stopped && (t.Status == statusWaiting || t.Status == statusDone && t.Finished)
		key = t.Status + "/" + t.Reply
	} else {
		text, mic = v.spokenText(ctx, t.Workspace, t, sum)
		key = t.Status + "/" + text
	}
	if t.Turn == rec.LastTurn && rec.LastKey == key {
		return
	}
	used := !silent && t.Status == statusDone && !t.Stopped && (t.Finished || text != "") && sum != nil
	c.mu.Lock()
	if c.rec.Session != rec.Session || c.rec.Workspace != rec.Workspace {
		c.mu.Unlock()
		return
	}
	if used && c.sum == sum {
		c.sum = nil
	} else {
		used = false
	}
	c.rec.LastTurn, c.rec.LastStatus, c.rec.LastKey = t.Turn, t.Status, key
	stored := c.rec
	idle := (c.state.Phase == convListening || c.state.Phase == convWaiting) && c.state.Utterance != ""
	idleUID, idleWS := c.state.Utterance, c.rec.Workspace
	barge := c.state.Barge
	stopTimer(c.prog.quiet)
	c.prog = progressState{turn: t.Turn}
	busy := c.state.Phase == convSending
	paused := c.state.Paused
	if paused && text != "" {
		c.pending, c.listen = &pendingSpeech{text: text, mic: mic}, false
	} else if paused && mic {
		c.pending, c.listen = nil, true
	}
	c.mu.Unlock()
	if used {
		sum.Close()
		v.restock(func(c *convState) *cleaner { return &c.sum }, v.summarizer)
	}
	logError("store conversation", v.h.StorageSet(ctx, conversationKey, stored))
	working := t.Status == statusDone && !t.Finished && !t.Stopped
	v.convUpdate(func(st *ConversationState) bool {
		if st.Working == working {
			return false
		}
		st.Working = working
		return true
	})
	if idle && v.convTalking(idleUID) {
		busy = true
	} else if idle && !paused && !barge && text != "" {
		logError("close the idle microphone", ignoreUnknown(v.cancel(idleWS, idleUID)))
	}
	switch {
	case busy:
	case paused && (text != "" || mic):
	case text != "":
		v.speak(text, mic)
	case mic:
		v.convUpdate(func(st *ConversationState) bool {
			st.Phase, st.Speech = convListening, nil
			if silent {
				st.Chime++
			}
			return true
		})
	case t.Status == statusDone && !t.Stopped:
		v.convUpdate(func(st *ConversationState) bool {
			st.Chime++
			return true
		})
	}
	v.settle()
}

func (v *voice) settle() {
	v.convUpdate(func(st *ConversationState) bool {
		if st.Phase != convWaiting || st.Working || st.Paused {
			return false
		}
		st.Phase = convListening
		return true
	})
}

func (v *voice) speak(text string, mic bool) {
	if st := v.conversation(); st.Quiet || st.CallQuiet {
		if mic {
			v.convUpdate(func(st *ConversationState) bool {
				if st.Phase == convOff || st.Phase == convLoading {
					return false
				}
				st.Phase, st.Speech = convListening, nil
				return true
			})
		}
		return
	}
	sp := v.voiceSpeaker()
	s := &speech{id: id.New(speechPrefix), text: text, mic: mic}
	if err := sp.Failed(); err != nil {
		s.buf = failedSpeech(err)
	} else {
		s.buf = sp.Speak(s.id, text)
	}
	_, failed := s.buf.result()
	c := v.conv
	c.mu.Lock()
	old := c.current()
	c.barge = nil
	c.speeches = append(c.speeches, s)
	if len(c.speeches) > keptSpeeches {
		c.speeches = c.speeches[len(c.speeches)-keptSpeeches:]
	}
	c.mu.Unlock()
	if old != nil {
		sp.Cancel(old.id)
	}
	v.convUpdate(func(st *ConversationState) bool {
		st.Phase, st.Speech, st.Hold = convSpeaking, &SpeechRef{ID: s.id, Text: text}, false
		st.Error = ""
		if failed != nil {
			st.Error = failed.Error()
		}
		return true
	})
	c.mu.Lock()
	uid, ws, barge := c.state.Utterance, c.rec.Workspace, c.state.Barge
	c.mu.Unlock()
	if uid != "" && !barge && !v.convTalking(uid) {
		logError("close the idle microphone", ignoreUnknown(v.cancel(ws, uid)))
	}
}

func (v *voice) speechAudio(ctx context.Context, args speechArgs) (speechResult, error) {
	c := v.conv
	c.mu.Lock()
	if !c.sideOK(args.phone) {
		c.mu.Unlock()
		return speechResult{}, errConvOwner
	}
	var s *speech
	for _, x := range c.speeches {
		if x.id == args.Speech {
			s = x
		}
	}
	c.mu.Unlock()
	if s == nil {
		return speechResult{}, errUnknownSpeech
	}
	pcm, next, done := s.buf.read(ctx, args.Offset, maxChunkBytes, speechWait)
	if len(pcm) > 0 && args.Offset == 0 {
		c.mu.Lock()
		if s.began.IsZero() {
			s.began = v.now()
		}
		c.mu.Unlock()
	}
	if done {
		if _, err := s.buf.result(); err != nil && !errors.Is(err, errCancelled) {
			v.convUpdate(func(st *ConversationState) bool {
				if st.Speech == nil || st.Speech.ID != s.id || st.Error != "" {
					return false
				}
				st.Error = err.Error()
				return true
			})
		}
	}
	return speechResult{PCM: pcm, Next: next, Done: done}, nil
}

func (v *voice) spoken(args spokenArgs) error {
	c := v.conv
	c.mu.Lock()
	if !c.sideOK(args.phone) {
		c.mu.Unlock()
		return errConvOwner
	}
	if args.Held || args.PositionMs > 0 {
		if c.positions == nil {
			c.positions = map[string]time.Duration{}
		}
		c.positions[args.Speech] = time.Duration(args.PositionMs) * time.Millisecond
	}
	s := c.current()
	if s == nil || s.id != args.Speech || c.state.Phase != convSpeaking {
		c.mu.Unlock()
		return nil
	}
	asked := c.confirmID == s.id
	c.mu.Unlock()
	if args.Held {
		return nil
	}
	if args.Stopped {
		v.voiceSpeaker().Cancel(s.id)
	}
	v.convUpdate(func(st *ConversationState) bool {
		if st.Speech == nil || st.Speech.ID != s.id || st.Phase != convSpeaking {
			return false
		}
		st.Phase, st.Hold = convWaiting, false
		if s.mic || args.Stopped || !st.Working {
			st.Phase = convListening
		}
		return true
	})
	if asked {
		v.armConfirm(cancelAnswerWait)
	}
	return nil
}

func ownerOf(phone bool) string {
	if phone {
		return ownerPhone
	}
	return ownerMac
}

func (r conversation) owner() string {
	if r.Owner == ownerPhone {
		return ownerPhone
	}
	return ownerMac
}

func (r conversation) ownerDevice() string {
	if r.owner() == ownerPhone {
		return r.Device
	}
	return ""
}

func (c *convState) sideOK(phone bool) bool {
	return c.rec.Session != "" && c.rec.owner() == ownerOf(phone) || c.rec.Session == "" && !phone
}

func (v *voice) takeOver(args conversationSetArgs) ConversationState {
	c := v.conv
	c.mu.Lock()
	sp, uid, ws := c.current(), c.state.Utterance, c.rec.Workspace
	stopTimer(c.confirmAt)
	if c.barge != nil {
		stopTimer(c.barge.timer)
	}
	c.rec.Owner, c.rec.Muted, c.rec.Device = ownerOf(args.phone), false, convDeviceMac
	if args.phone {
		c.rec.Device = args.Device
	}
	rec := c.rec
	c.barge, c.interrupt, c.confirmID, c.pending, c.listen = nil, nil, "", nil, false
	c.mu.Unlock()
	if sp != nil {
		v.voiceSpeaker().Cancel(sp.id)
	}
	if uid != "" {
		logError("cancel the conversation utterance", ignoreUnknown(v.cancel(ws, uid)))
	}
	logError("store conversation", v.h.StorageSet(v.ctx, conversationKey, rec))
	paused := c.macPausedFor(rec.owner())
	v.convUpdate(func(st *ConversationState) bool {
		st.Owner, st.OwnerDevice, st.Muted, st.CallQuiet = rec.owner(), rec.ownerDevice(), false, false
		st.Paused = paused
		st.Utterance, st.SendAt, st.Speech, st.Hold, st.Route, st.AsleepWhy, st.Confirm = "", "", nil, false, "", "", ""
		if st.Phase != convLoading {
			st.Phase = convListening
			if st.Working {
				st.Phase = convWaiting
			}
		}
		return true
	})
	return v.conversation()
}

func (c *convState) macPausedFor(owner string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.macPaused && owner != ownerPhone
}

func (st *ConversationState) derive() {
	st.Barge = bargeIn(*st)
	st.CancelEcho = cancelEcho(*st)
	st.Mic = micOpen(*st)
}

func (c *convState) silent() bool {
	return c.rec.Quiet || c.state.CallQuiet
}

func (c *convState) current() *speech {
	if c.state.Speech == nil {
		return nil
	}
	for _, s := range c.speeches {
		if s.id == c.state.Speech.ID {
			return s
		}
	}
	return nil
}

func (v *voice) startConversation(ctx context.Context, workspace string, args startArgs, lang string) (startResult, error) {
	c := v.conv
	c.mu.Lock()
	on := c.rec.Session != "" && c.rec.Workspace == workspace
	paused := c.state.Paused
	muted := c.state.Muted
	side := c.sideOK(args.phone)
	card := c.rec.LastStatus == statusWaiting
	c.mu.Unlock()
	if !on {
		return startResult{}, errConvNotHere
	}
	if !side {
		return startResult{}, errConvOwner
	}
	if args.Gate == gateClient && !args.phone {
		return startResult{}, errConvGate
	}
	if paused {
		return startResult{}, errConvPaused
	}
	if muted {
		return startResult{}, errConvMuted
	}
	v.mu.Lock()
	busy := false
	for _, u := range v.utterances {
		busy = busy || u.accepting()
	}
	v.mu.Unlock()
	if busy {
		return startResult{Busy: true}, nil
	}
	where := Context{Device: args.Pointer.Device, Section: args.Pointer.Section}
	uid := id.New(utterancePrefix)
	if !v.turns().Ready() {
		v.reviveTurns()
	}
	u := &utterance{workspace: workspace, where: where, done: make(chan struct{}), clientGate: args.Gate == gateClient, state: State{Utterance: uid, Mode: modeConversation, Phase: phaseLoading, Rev: 1}}
	if args.Format == formatOpus {
		dec, err := newOpusDecoder()
		if err != nil {
			return startResult{}, err
		}
		u.decoder = dec
	}
	if v.turns().Ready() || v.turns().Failed() != nil {
		u.state.Phase = phaseListening
	}
	u.clean = v.cleaner(v.loadDictionary(ctx))
	u.gate = v.newGate(ctx, lang, hintWords(where), card)
	u.silence = v.after(turnSleepAfter, func() { v.sleep(u) })
	v.mu.Lock()
	v.prune()
	v.utterances[uid] = u
	v.mu.Unlock()
	c.mu.Lock()
	sp := c.current()
	speaking := c.state.Phase == convSpeaking && !c.state.Barge
	c.mu.Unlock()
	if speaking && sp != nil {
		v.voiceSpeaker().Cancel(sp.id)
	}
	if !v.convUpdate(func(st *ConversationState) bool {
		if st.Phase == convOff || st.Workspace != workspace {
			return false
		}
		st.Utterance, st.SendAt, st.End, st.AsleepWhy = uid, "", "", ""
		if st.Error == msgNoSound {
			st.Error = ""
		}
		switch {
		case st.Phase == convSpeaking && st.Barge, st.Phase == convLoading:
		case st.Working:
			st.Phase = convWaiting
		default:
			st.Phase = convListening
		}
		st.Turn++
		return true
	}) {
		_ = v.cancel(workspace, uid)
		return startResult{}, errConvNotHere
	}
	v.publish(workspace, uid, 1)
	return startResult{Utterance: uid, Format: u.format()}, nil
}

func (v *voice) setActive(args activeArgs, agent bool) (ConversationState, error) {
	if runtime.GOOS == "linux" {
		return ConversationState{}, errConvNotHere
	}
	if agent {
		return ConversationState{}, errConvUserOnly
	}
	c := v.conv
	c.mu.Lock()
	c.macPaused = !args.Active
	if c.rec.owner() == ownerPhone && c.rec.Session != "" {
		st := c.state
		c.mu.Unlock()
		return st, nil
	}
	if c.state.Paused == !args.Active {
		st := c.state
		c.mu.Unlock()
		return st, nil
	}
	if args.Active {
		pending, listen := c.pending, c.listen
		c.pending, c.listen = nil, false
		c.mu.Unlock()
		v.convUpdate(func(st *ConversationState) bool {
			st.Paused = false
			if listen && pending == nil && st.Phase == convWaiting && !st.Working {
				st.Phase = convListening
			}
			return true
		})
		if pending != nil {
			v.speak(pending.text, pending.mic)
		}
		return v.conversation(), nil
	}
	sp, uid, ws := c.current(), c.state.Utterance, c.rec.Workspace
	stopSpeech := c.state.Phase == convSpeaking && sp != nil
	if stopSpeech {
		c.pending = &pendingSpeech{text: sp.text, mic: sp.mic}
	}
	c.listen = c.state.Phase == convListening
	if c.state.Phase == convSending {
		uid = ""
	}
	if uid != "" && c.barge != nil {
		stopTimer(c.barge.timer)
		c.barge = nil
	}
	c.mu.Unlock()
	if stopSpeech {
		v.voiceSpeaker().Cancel(sp.id)
	}
	v.convUpdate(func(st *ConversationState) bool {
		st.Paused = true
		if st.Phase == convSpeaking || st.Phase == convListening {
			st.Phase, st.Speech = convWaiting, nil
		}
		if st.Phase != convSending {
			st.Utterance = ""
		}
		return true
	})
	if uid != "" {
		logError("cancel the conversation utterance", ignoreUnknown(v.cancel(ws, uid)))
	}
	return v.conversation(), nil
}

func (v *voice) converse(u *utterance, heard string) {
	ctx := v.ctx
	c := v.conv
	c.mu.Lock()
	ws, sid := c.rec.Workspace, c.rec.Session
	c.mu.Unlock()
	if sid == "" || ws != u.workspace {
		v.update(u, func(s *State) { s.Phase = phaseCancelled })
		return
	}
	ack := v.startAck(heard)
	cctx, cancel := context.WithTimeout(ctx, cleanTimeout)
	text, err := u.clean.Clean(cctx, heard)
	cancel()
	if err != nil || !plausible(heard, text) {
		text = heard
	}
	if v.voiceCommand(ctx, u, text) {
		return
	}
	var sessions []agentsapi.Session
	var info *SessionInfo
	if err := v.h.RunCommand(ctx, cmdid.AgentsSessions, ws, map[string]string{"session": sid}, &sessions); err == nil {
		info, err = sessionInfo(ctx, v.h, ws, sessions, sid)
		logError("conversation session info", err)
	}
	if info != nil && (info.Permission != nil || info.Question != nil && hasOptions(info.Question)) {
		where, err := resolve(ctx, v.h, ws, Pointer{Device: u.where.Device, Section: convSectionAgt, Selection: Selection{Session: sid}})
		logError("resolve conversation context", err)
		v.mu.Lock()
		u.where = where
		v.mu.Unlock()
		v.update(u, func(s *State) {
			s.Heard = text
			s.Phase = phaseThinking
		})
		v.convDetach(u.state.Utterance)
		v.routeAsync(u)
		return
	}
	if err := v.h.RunCommand(ctx, cmdid.AgentsPrompt, ws, promptArgs{Session: sid, Text: v.withInterruption(text)}, nil); err != nil {
		v.fail(u, err)
		v.convError(u.state.Utterance, err)
		return
	}
	c.mu.Lock()
	c.asked = true
	c.mu.Unlock()
	v.convUpdate(func(st *ConversationState) bool {
		st.Working = true
		st.Sent++
		st.Said = text
		return true
	})
	v.update(u, func(s *State) {
		s.Text = text
		s.Phase = phaseDone
	})
	go v.acknowledge(ack)
}

func hasOptions(q *Question) bool {
	for _, f := range q.Fields {
		if len(f.Options) > 0 {
			return true
		}
	}
	return false
}

func (v *voice) convDetach(uid string) {
	v.convUpdate(func(st *ConversationState) bool {
		if st.Utterance != uid {
			return false
		}
		st.Utterance = ""
		if st.Phase == convListening || st.Phase == convSending {
			st.Phase = convWaiting
			if !st.Working {
				st.Phase = convListening
			}
		}
		return true
	})
}

func (v *voice) convError(uid string, err error) {
	v.convUpdate(func(st *ConversationState) bool {
		st.Error = err.Error()
		return true
	})
	v.convDetach(uid)
}

func (v *voice) convUpdate(change func(*ConversationState) bool) bool {
	c := v.conv
	c.mu.Lock()
	if !change(&c.state) {
		c.mu.Unlock()
		return false
	}
	c.state.derive()
	if !c.state.Barge {
		c.state.Hold = false
	}
	c.state.Rev++
	c.mu.Unlock()
	v.convPublish()
	return true
}

func (v *voice) convPublish() {
	c := v.conv
	c.mu.Lock()
	ev := conversationChanged{Workspace: c.state.Workspace, Rev: c.state.Rev}
	c.mu.Unlock()
	_, err := v.h.Publish(v.ctx, conversationTopic, ev)
	logError("publish "+conversationTopic, err)
}

func ignoreUnknown(err error) error {
	if errors.Is(err, errUnknownUtterance) {
		return nil
	}
	return err
}
