package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	convSectionAgt = "agents"
)

var (
	errConvUserOnly = errors.New("only the user turns voice mode on")
	errConvNotHere  = errors.New("voice mode is not on in this workspace")
	errConvNoTarget = errors.New("voice mode needs a session")
	errConvPaused   = errors.New("voice mode is paused while Clubmate is not the active app")
)

type conversation struct {
	Workspace  string `json:"workspace"`
	Session    string `json:"session"`
	Device     string `json:"device"`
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
	Turn      int        `json:"turn,omitempty"`
	End       string     `json:"end,omitempty"`
	Rev       int        `json:"rev"`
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
}

type speechResult struct {
	PCM  []byte `json:"pcm"`
	Next int    `json:"next"`
	Done bool   `json:"done"`
}

type spokenArgs struct {
	Speech  string `json:"speech"`
	Stopped bool   `json:"stopped"`
}

type speech struct {
	id   string
	text string
	mic  bool
	buf  *speechBuf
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
}

func (v *voice) conversationInit(ctx context.Context) {
	var rec conversation
	_, err := v.h.StorageGet(ctx, conversationKey, &rec)
	logError("load conversation", err)
	c := v.conv
	c.mu.Lock()
	c.state = ConversationState{Phase: convOff, Rev: 1}
	if rec.Session != "" {
		c.rec = rec
		c.state.Phase, c.state.Session, c.state.Workspace = convWaiting, rec.Session, rec.Workspace
		c.sum = v.summarizer()
	}
	on := rec.Session != ""
	c.mu.Unlock()
	go v.turnWorker(ctx)
	if on {
		go func() {
			v.conversationTitle(ctx)
			logError("start the turn detector", v.turns().warm())
			logError("start the speech engine", v.voiceSpeaker().warm())
		}()
	}
}

func (v *voice) conversation() ConversationState {
	v.conv.mu.Lock()
	defer v.conv.mu.Unlock()
	return v.conv.state
}

func (v *voice) setConversation(ctx context.Context, args conversationSetArgs, agent bool) (ConversationState, error) {
	if agent {
		return ConversationState{}, errConvUserOnly
	}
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
	if !s.Enabled {
		return ConversationState{}, errVoiceOff
	}
	c := v.conv
	c.mu.Lock()
	if c.rec.Session == args.Session && c.rec.Workspace == args.Workspace {
		st := c.state
		c.mu.Unlock()
		return st, nil
	}
	c.mu.Unlock()
	v.conversationOff()
	sp := v.voiceSpeaker()
	c.mu.Lock()
	c.rec = conversation{Workspace: args.Workspace, Session: args.Session, Device: convDeviceMac}
	c.state = ConversationState{Session: args.Session, Workspace: args.Workspace, Phase: convLoading, Chime: c.state.Chime, Paused: c.state.Paused, Rev: c.state.Rev}
	c.pending, c.listen = nil, false
	c.sum = v.summarizer()
	rec := c.rec
	c.mu.Unlock()
	logError("store conversation", v.h.StorageSet(ctx, conversationKey, rec))
	v.conversationTitle(ctx)
	logError("start the turn detector", v.turns().warm())
	if err := sp.warm(); err != nil {
		logError("start the speech engine", err)
	}
	v.speakerChanged()
	return v.conversation(), nil
}

func (v *voice) conversationOff() {
	c := v.conv
	c.mu.Lock()
	if c.rec.Session == "" {
		c.mu.Unlock()
		return
	}
	sp, uid, ws, sum := c.current(), c.state.Utterance, c.rec.Workspace, c.sum
	c.rec, c.sum = conversation{}, nil
	c.state = ConversationState{Phase: convOff, Chime: c.state.Chime, Paused: c.state.Paused, Rev: c.state.Rev}
	c.pending, c.listen = nil, false
	c.mu.Unlock()
	if sp != nil {
		v.voiceSpeaker().Cancel(sp.id)
	}
	if uid != "" {
		logError("cancel the conversation utterance", ignoreUnknown(v.cancel(ws, uid)))
	}
	if sum != nil {
		sum.Close()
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
	if err := v.h.RunCommand(ctx, cmdid.AgentsSessions, ws, struct{}{}, &sessions); err != nil {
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

func (v *voice) speakerChanged() {
	sp := v.voiceSpeaker()
	ready, failed := sp.Ready(), sp.Failed()
	v.convUpdate(func(st *ConversationState) bool {
		if st.Phase != convLoading || (!ready && failed == nil) {
			return false
		}
		st.Phase = convWaiting
		if failed != nil {
			st.Error = failed.Error()
		}
		return true
	})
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
	rec, sum := c.rec, c.sum
	c.mu.Unlock()
	if rec.Session == "" || t.Session != rec.Session || t.Workspace != rec.Workspace || t.Turn < rec.LastTurn {
		return
	}
	if t.Turn == rec.LastTurn && rec.LastStatus == statusDone {
		return
	}
	text, mic := v.spokenText(ctx, t.Workspace, t, sum)
	key := t.Status + "/" + text
	if t.Turn == rec.LastTurn && rec.LastKey == key {
		return
	}
	used := text != "" && t.Status == statusDone && sum != nil
	c.mu.Lock()
	if c.rec.Session != rec.Session || c.rec.Workspace != rec.Workspace {
		c.mu.Unlock()
		return
	}
	if used && c.sum == sum {
		c.sum = v.summarizer()
	} else {
		used = false
	}
	c.rec.LastTurn, c.rec.LastStatus, c.rec.LastKey = t.Turn, t.Status, key
	stored := c.rec
	idle := c.state.Phase == convListening && c.state.Utterance != ""
	idleUID, idleWS := c.state.Utterance, c.rec.Workspace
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
	}
	logError("store conversation", v.h.StorageSet(ctx, conversationKey, stored))
	if idle && v.convTalking(idleUID) {
		busy = true
	} else if idle && !paused && (text != "" || mic) {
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
			return true
		})
	case t.Status == statusDone && !t.Stopped:
		v.convUpdate(func(st *ConversationState) bool {
			st.Chime++
			return true
		})
	}
}

func (v *voice) speak(text string, mic bool) {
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
	c.speeches = append(c.speeches, s)
	if len(c.speeches) > keptSpeeches {
		c.speeches = c.speeches[len(c.speeches)-keptSpeeches:]
	}
	c.mu.Unlock()
	if old != nil {
		sp.Cancel(old.id)
	}
	v.convUpdate(func(st *ConversationState) bool {
		st.Phase, st.Speech = convSpeaking, &SpeechRef{ID: s.id, Text: text}
		st.Error = ""
		if failed != nil {
			st.Error = failed.Error()
		}
		return true
	})
}

func (v *voice) speechAudio(ctx context.Context, args speechArgs) (speechResult, error) {
	c := v.conv
	c.mu.Lock()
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

func (v *voice) spoken(args spokenArgs) {
	c := v.conv
	c.mu.Lock()
	s := c.current()
	if s == nil || s.id != args.Speech || c.state.Phase != convSpeaking {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	if args.Stopped {
		v.voiceSpeaker().Cancel(s.id)
	}
	v.convUpdate(func(st *ConversationState) bool {
		if st.Speech == nil || st.Speech.ID != s.id || st.Phase != convSpeaking {
			return false
		}
		st.Phase = convWaiting
		if s.mic || args.Stopped {
			st.Phase = convListening
		}
		return true
	})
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
	card := c.rec.LastStatus == statusWaiting
	c.mu.Unlock()
	if !on {
		return startResult{}, errConvNotHere
	}
	if paused {
		return startResult{}, errConvPaused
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
	if v.turns().Failed() != nil {
		logError("restart the turn detector", v.turns().warm())
	}
	u := &utterance{workspace: workspace, where: where, done: make(chan struct{}), state: State{Utterance: uid, Mode: modeConversation, Phase: phaseLoading, Rev: 1}}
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
	speaking := c.state.Phase == convSpeaking
	c.mu.Unlock()
	if speaking && sp != nil {
		v.voiceSpeaker().Cancel(sp.id)
	}
	if !v.convUpdate(func(st *ConversationState) bool {
		if st.Phase == convOff || st.Workspace != workspace {
			return false
		}
		st.Phase, st.Utterance, st.SendAt, st.End = convListening, uid, "", ""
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
	if agent {
		return ConversationState{}, errConvUserOnly
	}
	c := v.conv
	c.mu.Lock()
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
			if listen && pending == nil && st.Phase == convWaiting {
				st.Phase = convListening
			}
			return true
		})
		if pending != nil {
			v.speak(pending.text, pending.mic)
		}
		return v.conversation(), nil
	}
	sp, uid, ws := c.current(), "", c.rec.Workspace
	stopSpeech := c.state.Phase == convSpeaking && sp != nil
	if stopSpeech {
		c.pending = &pendingSpeech{text: sp.text, mic: sp.mic}
	}
	if c.state.Phase == convListening {
		c.listen, uid = true, c.state.Utterance
	}
	c.mu.Unlock()
	if stopSpeech {
		v.voiceSpeaker().Cancel(sp.id)
	}
	v.convUpdate(func(st *ConversationState) bool {
		st.Paused = true
		if st.Phase == convSpeaking || st.Phase == convListening {
			st.Phase, st.Speech, st.Utterance = convWaiting, nil, ""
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
	cctx, cancel := context.WithTimeout(ctx, cleanTimeout)
	text, err := u.clean.Clean(cctx, heard)
	cancel()
	if err != nil || !plausible(heard, text) {
		text = heard
	}
	var sessions []agentSession
	var info *SessionInfo
	if err := v.h.RunCommand(ctx, cmdid.AgentsSessions, ws, struct{}{}, &sessions); err == nil {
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
	if err := v.h.RunCommand(ctx, cmdid.AgentsPrompt, ws, promptArgs{Session: sid, Text: text}, nil); err != nil {
		v.fail(u, err)
		v.convError(u.state.Utterance, err)
		return
	}
	v.update(u, func(s *State) {
		s.Text = text
		s.Phase = phaseDone
	})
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

func (v *voice) convSending(uid string) {
	v.convUpdate(func(st *ConversationState) bool {
		if st.Utterance != uid {
			return false
		}
		st.Phase = convSending
		return true
	})
}

func (v *voice) convUpdate(change func(*ConversationState) bool) bool {
	c := v.conv
	c.mu.Lock()
	if !change(&c.state) {
		c.mu.Unlock()
		return false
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
