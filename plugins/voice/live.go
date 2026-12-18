package main

import (
	"context"
	"time"

	"clubmate/pkg/cmdid"
)

const (
	confirmCancel = "cancel"
	micNoteKey    = "micNote"
	asleepSilence = "silence"
	asleepCall    = "call"

	askCancelRussian = "Остановить агента?"
	askCancelEnglish = "Stop the agent?"
)

var speakAck = map[bool]string{true: "Хорошо.", false: "OK."}

type bargeState struct {
	speech    string
	speechDur time.Duration
	confirmed bool
	timer     stopper
}

type interruption struct {
	speech string
	text   string
	total  time.Duration
}

type routeArgs struct {
	Headphones bool `json:"headphones"`
	phone      bool
	Echo       bool `json:"echo"`
}

type micArgs struct {
	Busy  bool  `json:"busy"`
	Muted *bool `json:"muted"`
	phone bool
}

func (v *voice) conversationSettingsChanged(s settings) {
	input := microphoneInput(v.loadMicrophones(v.ctx), s.Microphone)
	v.convUpdate(func(st *ConversationState) bool {
		if st.Input == input && st.Microphone == s.Microphone && st.SpeakerBarge == *s.SpeakerBarge {
			return false
		}
		st.Input, st.Microphone, st.SpeakerBarge = input, s.Microphone, *s.SpeakerBarge
		return true
	})
}

func (v *voice) setRoute(args routeArgs, agent bool) (ConversationState, error) {
	if agent {
		return ConversationState{}, errConvUserOnly
	}
	v.conv.mu.Lock()
	side := v.conv.sideOK(args.phone)
	v.conv.mu.Unlock()
	if !side {
		return ConversationState{}, errConvOwner
	}
	route := routeSpeaker
	if args.Headphones {
		route = routeHeadphones
	}
	v.convUpdate(func(st *ConversationState) bool {
		echo := args.Echo && route == routeSpeaker
		if st.Route == route && st.Echo == echo {
			return false
		}
		st.Route, st.Echo = route, echo
		return true
	})
	return v.conversation(), nil
}

func (v *voice) setMicBusy(args micArgs, agent bool) (ConversationState, error) {
	if agent {
		return ConversationState{}, errConvUserOnly
	}
	c := v.conv
	c.mu.Lock()
	side := c.sideOK(args.phone)
	c.mu.Unlock()
	if !side {
		return ConversationState{}, errConvOwner
	}
	if args.Muted != nil {
		return v.setMuted(*args.Muted), nil
	}
	if !args.Busy {
		v.convUpdate(func(st *ConversationState) bool {
			if !st.CallQuiet {
				return false
			}
			st.CallQuiet = false
			return true
		})
		return v.conversation(), nil
	}
	c.mu.Lock()
	on, ws, uid, sp := c.rec.Session != "", c.rec.Workspace, c.state.Utterance, c.current()
	if c.barge != nil {
		stopTimer(c.barge.timer)
		c.barge = nil
	}
	c.mu.Unlock()
	if !on {
		return v.conversation(), nil
	}
	v.convUpdate(func(st *ConversationState) bool {
		if st.Phase == convOff || st.Phase == convLoading {
			return false
		}
		st.Phase, st.AsleepWhy, st.Speech, st.Hold, st.SendAt, st.CallQuiet = convAsleep, asleepCall, nil, false, "", true
		return true
	})
	if sp != nil {
		v.voiceSpeaker().Cancel(sp.id)
	}
	if uid != "" {
		logError("cancel the conversation utterance", ignoreUnknown(v.cancel(ws, uid)))
	}
	return v.conversation(), nil
}

func (v *voice) setMuted(muted bool) ConversationState {
	c := v.conv
	c.mu.Lock()
	if c.rec.Session == "" {
		c.mu.Unlock()
		return v.conversation()
	}
	asleep := c.state.Phase == convAsleep
	if c.state.Muted == muted && (muted || !asleep) {
		st := c.state
		c.mu.Unlock()
		return st
	}
	ws, uid := c.rec.Workspace, c.state.Utterance
	if c.state.Phase == convSending {
		uid = ""
	}
	c.rec.Muted = muted
	rec := c.rec
	if muted && c.barge != nil {
		stopTimer(c.barge.timer)
		c.barge = nil
	}
	c.mu.Unlock()
	logError("store conversation", v.h.StorageSet(v.ctx, conversationKey, rec))
	v.convUpdate(func(st *ConversationState) bool {
		st.Muted = muted
		if muted {
			st.Hold = false
		} else if st.Phase == convAsleep {
			if st.Owner == ownerPhone {
				st.CallQuiet = false
			}
			st.Phase, st.AsleepWhy = convListening, ""
			if st.Working {
				st.Phase = convWaiting
			}
		}
		return true
	})
	if muted && uid != "" {
		logError("cancel the conversation utterance", ignoreUnknown(v.cancel(ws, uid)))
	}
	return v.conversation()
}

type quietArgs struct {
	Quiet bool `json:"quiet"`
	phone bool
}

func (v *voice) setQuietArgs(args quietArgs, agent bool) (ConversationState, error) {
	if agent {
		return ConversationState{}, errConvUserOnly
	}
	c := v.conv
	c.mu.Lock()
	side := c.sideOK(args.phone)
	c.mu.Unlock()
	if !side {
		return ConversationState{}, errConvOwner
	}
	return v.setQuiet(args.Quiet), nil
}

func (v *voice) setQuiet(quiet bool) ConversationState {
	c := v.conv
	c.mu.Lock()
	if c.rec.Session == "" || c.rec.Quiet == quiet {
		st := c.state
		c.mu.Unlock()
		return st
	}
	c.rec.Quiet = quiet
	rec := c.rec
	var sp *speech
	if c.state.Phase == convSpeaking {
		sp = c.current()
	}
	if quiet {
		c.pending = nil
		if c.barge != nil {
			stopTimer(c.barge.timer)
			c.barge = nil
		}
	}
	c.mu.Unlock()
	logError("store conversation", v.h.StorageSet(v.ctx, conversationKey, rec))
	v.convUpdate(func(st *ConversationState) bool {
		st.Quiet = quiet
		if quiet && st.Phase == convSpeaking {
			st.Phase, st.Speech, st.Hold = convListening, nil, false
		}
		return true
	})
	if quiet && sp != nil {
		v.voiceSpeaker().Cancel(sp.id)
	}
	return v.conversation()
}

func (v *voice) modeCommand(u *utterance, heard string, segs []*segment) (string, string) {
	if u.state.Mode != modeConversation {
		return "", ""
	}
	if mode := modeWord(heard); mode != "" {
		return mode, ""
	}
	v.mu.Lock()
	tail := u.gate.tail
	v.mu.Unlock()
	if tail <= 0 || tail >= len(segs) {
		return "", ""
	}
	said, err := v.joinSegments(v.ctx, segs[tail:])
	mode := modeWord(said)
	if err != nil || mode == "" {
		return "", ""
	}
	prior, err := v.joinSegments(v.ctx, segs[:tail])
	if err != nil {
		return "", ""
	}
	return mode, prior
}

func (v *voice) muteByVoice(u *utterance) {
	logf("voice mute word utterance=%s", u.state.Utterance)
	v.setMuted(true)
	logError("cancel the conversation utterance", ignoreUnknown(v.cancel(u.workspace, u.state.Utterance)))
}

func (v *voice) deaf() bool {
	c := v.conv
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Muted || c.state.Phase == convSpeaking && !c.state.Barge
}

func (v *voice) bargeStep(u *utterance, frames int) {
	uid := u.state.Utterance
	v.mu.Lock()
	partial := u.gate.text()
	stop := isStopWord(partial) || isStopWord(u.gate.live()) || modeWord(partial) != ""
	v.mu.Unlock()
	c := v.conv
	c.mu.Lock()
	st := c.state
	if st.Phase != convSpeaking || !st.Barge || st.Speech == nil || st.Utterance != uid || st.Paused {
		c.mu.Unlock()
		return
	}
	need, echo := bargeConfirmSpeech, onEchoRoute(st)
	if echo {
		need = bargeConfirmEcho
		cur := c.current()
		if cur != nil && !cur.began.IsZero() && v.now().Sub(cur.began) < bargeWarmUp && !stop {
			c.warm = uid
			c.mu.Unlock()
			v.markDropped(uid)
			return
		}
	}
	b := c.barge
	onset := b == nil
	if onset {
		id := st.Speech.ID
		b = &bargeState{speech: id}
		c.barge = b
		b.timer = v.after(bargeResumeAfter, func() { v.bargeResume(id) })
	}
	if b.confirmed || b.speech != st.Speech.ID {
		c.mu.Unlock()
		return
	}
	b.speechDur += time.Duration(frames) * turnFrame
	confirm := b.speechDur >= need || wordCount(partial) >= bargeConfirmWords || stop
	c.mu.Unlock()
	if onset {
		logf("voice heard over speech %s route=%s echo=%t", b.speech, st.Route, st.Echo)
		v.convUpdate(func(st *ConversationState) bool {
			if st.Speech == nil || st.Speech.ID != b.speech || st.Hold {
				return false
			}
			st.Hold = true
			return true
		})
	}
	if confirm {
		v.bargeConfirm(b)
	}
}

func (v *voice) warmFlush(uid string) {
	c := v.conv
	c.mu.Lock()
	if c.warm != uid {
		c.mu.Unlock()
		return
	}
	cur := c.current()
	if c.state.Phase == convSpeaking && cur != nil && !cur.began.IsZero() && v.now().Sub(cur.began) < bargeWarmUp {
		c.mu.Unlock()
		return
	}
	c.warm = ""
	c.mu.Unlock()
	v.dropSegments(uid)
}

func (v *voice) bargeConfirm(b *bargeState) {
	c := v.conv
	c.mu.Lock()
	sp := c.current()
	if c.barge != b || b.confirmed || sp == nil || sp.id != b.speech {
		c.mu.Unlock()
		return
	}
	b.confirmed = true
	stopTimer(b.timer)
	c.interrupt = &interruption{speech: sp.id, text: sp.text}
	if sp.buf != nil {
		if done, _ := sp.buf.result(); done {
			c.interrupt.total = time.Duration(sp.buf.size()/speechBytesPerMs) * time.Millisecond
		}
	}
	c.mu.Unlock()
	logf("speech %s interrupted by voice", sp.id)
	v.voiceSpeaker().Cancel(sp.id)
	v.convUpdate(func(st *ConversationState) bool {
		if st.Speech == nil || st.Speech.ID != sp.id {
			return false
		}
		st.Phase, st.Speech, st.Hold = convListening, nil, false
		return true
	})
}

func (v *voice) bargeResume(id string) {
	c := v.conv
	c.mu.Lock()
	b := c.barge
	if b == nil || b.confirmed || b.speech != id {
		c.mu.Unlock()
		return
	}
	c.barge = nil
	uid := c.state.Utterance
	heard := b.speechDur
	c.mu.Unlock()
	logf("speech %s goes on: only %d ms of voice", id, heard.Milliseconds())
	v.dropSegments(uid)
	v.convUpdate(func(st *ConversationState) bool {
		if st.Speech == nil || st.Speech.ID != id || !st.Hold {
			return false
		}
		st.Hold = false
		return true
	})
}

func (v *voice) markDropped(uid string) *utterance {
	v.mu.Lock()
	defer v.mu.Unlock()
	u := v.utterances[uid]
	if u == nil || u.gate == nil {
		return nil
	}
	for _, s := range u.gate.segs {
		s.drop = true
	}
	return u
}

func (v *voice) dropSegments(uid string) {
	if u := v.markDropped(uid); u != nil {
		v.commitSegment(u)
	}
}

func (v *voice) withInterruption(text string) string {
	c := v.conv
	c.mu.Lock()
	in := c.interrupt
	c.interrupt = nil
	var pos time.Duration
	if in != nil {
		pos = c.positions[in.speech]
		delete(c.positions, in.speech)
	}
	c.mu.Unlock()
	if in == nil {
		return text
	}
	return interruptLine(in.text, pos, in.total) + "\n\n" + text
}

func (v *voice) voiceCommand(ctx context.Context, u *utterance, text string) bool {
	c := v.conv
	c.mu.Lock()
	asked := c.state.Confirm == confirmCancel
	ws, sid := c.rec.Workspace, c.rec.Session
	c.mu.Unlock()
	if asked {
		v.dropConfirm()
		if isYesWord(text) {
			logError("stop the agent", v.h.RunCommand(ctx, cmdid.AgentsCancel, ws, map[string]any{"session": sid}, nil))
			v.consumed(u)
			return true
		}
	}
	switch {
	case isStopWord(text):
		v.stopSpeech()
		v.consumed(u)
		return true
	case isCancelWord(text):
		v.askCancel(text)
		v.consumed(u)
		return true
	}
	switch modeWord(text) {
	case modeMute:
		v.consumed(u)
		v.setMuted(true)
		return true
	case modeQuiet:
		v.setQuiet(true)
		v.consumed(u)
		return true
	case modeSpeak:
		v.setQuiet(false)
		v.consumed(u)
		v.speak(speakAck[wordingFor(text) == russian], true)
		return true
	}
	return false
}

func (v *voice) consumed(u *utterance) {
	v.update(u, func(s *State) {
		s.Phase = phaseDone
	})
}

func (v *voice) stopSpeech() {
	c := v.conv
	c.mu.Lock()
	sp := c.current()
	speaking := c.state.Phase == convSpeaking
	c.mu.Unlock()
	if sp == nil || !speaking {
		return
	}
	v.voiceSpeaker().Cancel(sp.id)
	v.convUpdate(func(st *ConversationState) bool {
		if st.Speech == nil || st.Speech.ID != sp.id {
			return false
		}
		st.Phase, st.Speech, st.Hold = convListening, nil, false
		return true
	})
}

func (v *voice) askCancel(said string) {
	question := askCancelEnglish
	if wordingFor(said) == russian {
		question = askCancelRussian
	}
	v.convUpdate(func(st *ConversationState) bool {
		st.Confirm = confirmCancel
		return true
	})
	v.speak(question, true)
	c := v.conv
	c.mu.Lock()
	if sp := c.current(); sp != nil {
		c.confirmID = sp.id
	}
	c.mu.Unlock()
	v.armConfirm(cancelAnswerWait + 4*time.Second)
}

func (v *voice) armConfirm(d time.Duration) {
	c := v.conv
	c.mu.Lock()
	stopTimer(c.confirmAt)
	c.confirmAt = v.after(d, v.dropConfirm)
	c.mu.Unlock()
}

func (v *voice) dropConfirm() {
	c := v.conv
	c.mu.Lock()
	stopTimer(c.confirmAt)
	c.confirmAt, c.confirmID = nil, ""
	c.mu.Unlock()
	v.convUpdate(func(st *ConversationState) bool {
		if st.Confirm == "" {
			return false
		}
		st.Confirm = ""
		return true
	})
}

func (v *voice) firstRun(ctx context.Context) bool {
	var seen bool
	found, err := v.h.StorageGet(ctx, micNoteKey, &seen)
	logError("load microphone note", err)
	if err != nil || found && seen {
		return false
	}
	logError("store microphone note", v.h.StorageSet(ctx, micNoteKey, true))
	return true
}
