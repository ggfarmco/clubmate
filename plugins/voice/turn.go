package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"clubmate/pkg/pluginsdk"
)

const (
	turnFrameBytes   = 1024
	turnFrame        = 32 * time.Millisecond
	turnPause        = 200 * time.Millisecond
	turnWaitCard     = 700 * time.Millisecond
	turnWaitComplete = time.Second
	turnWaitOpen     = 2500 * time.Millisecond
	turnWaitThink    = 4 * time.Second
	turnWaitMax      = 8 * time.Second
	turnThinkAloud   = 20 * time.Second
	turnCompleteProb = 0.5
	turnPreRoll      = 350 * time.Millisecond
	turnCommitEvery  = 25 * time.Second
	turnCap          = 5 * time.Minute
	turnSleepAfter   = 2 * time.Minute

	endKey   = "key"
	endAuto  = "auto"
	endLimit = "limit"

	endOfPhraseAuto = "auto"
	endOfPhraseKey  = "key"

	turnLogDir  = "turns"
	turnLogFile = "turns.jsonl"
	segmentSep  = "~"
)

var (
	turnVetoWords = []string{"и", "а", "но", "что", "чтобы", "который", "которая", "которое", "которые", "потом", "затем", "про", "ну", "эээ", "ээ", "э", "так", "and", "then", "to"}
	shortAnswers  = []string{"да", "нет", "стоп", "ок", "окей", "хорошо", "отмена", "yes", "no", "stop", "ok"}
)

type turnSignal struct {
	partial string
	prob    float64
	talk    time.Duration
	card    bool
}

type turnDetector interface {
	auto() bool
	wait(s turnSignal) (time.Duration, bool)
}

type manualTurnEnd struct{}

func (manualTurnEnd) auto() bool { return false }

func (manualTurnEnd) wait(turnSignal) (time.Duration, bool) { return turnWaitMax, false }

type autoTurnEnd struct{}

func (autoTurnEnd) auto() bool { return true }

func (autoTurnEnd) wait(s turnSignal) (time.Duration, bool) {
	veto := vetoed(s.partial)
	complete := s.prob >= turnCompleteProb && !veto
	switch {
	case complete && s.card:
		return turnWaitCard, veto
	case complete:
		return turnWaitComplete, veto
	case veto && s.prob < turnCompleteProb, s.talk > turnThinkAloud:
		return turnWaitThink, veto
	}
	return turnWaitOpen, veto
}

func vetoed(partial string) bool {
	words := strings.FieldsFunc(strings.ToLower(partial), func(r rune) bool { return !isWordRune(r) })
	if len(words) == 0 {
		return true
	}
	last := words[len(words)-1]
	if slices.Contains(turnVetoWords, last) {
		return true
	}
	return len(words) < 2 && !slices.Contains(shortAnswers, last) && modeWord(last) == "" && strings.IndexFunc(last, func(r rune) bool { return !unicode.IsDigit(r) }) >= 0
}

type turnGate struct {
	lang     string
	hint     string
	detector turnDetector
	card     bool
	keep     bool
	ring     []byte
	segs     []*segment
	cur      *segment
	n        int
	pos      time.Duration
	onset    time.Duration
	talked   bool
	silent   time.Duration
	asked    bool
	prob     float64
	gen      int
	ending   bool
	decision turnDecision
	heard    string
	window   stopper
	audio    []byte
	tail     int
	undo     time.Duration
}

type segment struct {
	id      string
	bytes   int
	partial string
	text    string
	drop    bool
	err     error
	done    chan struct{}
}

type turnDecision struct {
	End     string   `json:"end"`
	Prob    *float64 `json:"prob,omitempty"`
	Veto    bool     `json:"veto"`
	Silence int64    `json:"silenceMs"`
}

type turnLogLine struct {
	Time string `json:"time"`
	Turn int    `json:"turn"`
	turnDecision
	Undone bool   `json:"undone"`
	Text   string `json:"text"`
	Audio  string `json:"audio,omitempty"`
}

func (v *voice) turns() turnEngine {
	v.trnOnce.Do(func() {
		if v.trn == nil {
			v.trn = newProcTurn(turnCommand, v.enginesChanged)
		}
	})
	return v.trn
}

func (v *voice) newGate(ctx context.Context, lang, hint string, card bool) *turnGate {
	s, _, err := v.loadSettings(ctx)
	logError("load settings", err)
	g := &turnGate{lang: lang, hint: hint, card: card, keep: s.KeepTurnAudio, detector: autoTurnEnd{}, undo: s.undoWindow()}
	if s.EndOfPhrase == endOfPhraseKey {
		g.detector = manualTurnEnd{}
	}
	return g
}

type gateInput struct {
	client  bool
	speech  bool
	silence time.Duration
}

func (v *voice) gateAudio(u *utterance, pcm []byte, in gateInput) (audioResult, error) {
	g, uid := u.gate, u.state.Utterance
	if v.deaf() {
		return audioResult{Partial: u.state.Partial}, nil
	}
	var flags string
	var err error
	if in.client {
		flags, err = v.clientFlags(u, pcm, in)
	} else {
		flags, err = v.turns().Voice(uid, pcm)
	}
	ready := err == nil
	if !ready {
		if !errors.Is(err, errTurnNotReady) {
			logError("turn detector", err)
		}
		if !in.client {
			flags = ""
			switch {
			case v.turns().Failed() != nil || !errors.Is(err, errTurnNotReady):
				flags = allSpeech(pcm)
			default:
				v.reviveTurns()
			}
		}
	}
	last := strings.LastIndexByte(flags, '1')
	v.mu.Lock()
	if g.ending && g.decision.End == endKey {
		v.mu.Unlock()
		return audioResult{Partial: u.state.Partial}, nil
	}
	g.pos += time.Duration(len(pcm)) * time.Second / bytesPerSecond
	if last >= 0 {
		g.silent = time.Duration(len(flags)-1-last) * turnFrame
		g.asked = false
	} else {
		g.silent += time.Duration(len(flags)) * turnFrame
	}
	if in.client && len(pcm) == 0 {
		g.pos += in.silence
		g.silent += in.silence
	}
	var start *segment
	reopened, undone, undoneText := false, turnDecision{}, ""
	if last >= 0 && g.cur == nil {
		g.n++
		start = &segment{id: uid + segmentSep + fmt.Sprint(g.n), done: make(chan struct{})}
		g.cur = start
		g.segs = append(g.segs, start)
		if g.ending {
			reopened, undone, undoneText = g.heard != "", g.decision, g.heard
			if reopened {
				g.tail = len(g.segs) - 1
			}
			g.gen++
			g.ending, g.heard = false, ""
			stopTimer(g.window)
		}
		if !g.talked {
			g.talked, g.onset = true, g.pos
			stopTimer(u.silence)
			u.silence = nil
		}
	}
	cur := g.cur
	var feed []byte
	switch {
	case start != nil:
		feed = append(g.ring, pcm...)
		g.ring = nil
	case cur != nil:
		feed = pcm
	default:
		g.ring = append(g.ring, pcm...)
		g.ring = g.ring[max(0, len(g.ring)-preRollBytes()):]
	}
	if cur != nil {
		cur.bytes += len(feed)
		if g.keep {
			g.audio = append(g.audio, feed...)
		}
	}
	loading := u.state.Phase == phaseLoading && (ready || v.turns().Failed() != nil)
	v.mu.Unlock()
	if loading {
		v.update(u, func(s *State) { s.Phase = phaseListening })
	}
	if reopened {
		v.logTurn(u, undone, true, undoneText)
		v.update(u, func(s *State) { s.Heard, s.SendAt = "", "" })
		v.convUpdate(func(st *ConversationState) bool {
			if st.Utterance != uid {
				return false
			}
			st.Phase, st.SendAt = convListening, ""
			return true
		})
	}
	if start != nil {
		v.convUpdate(func(st *ConversationState) bool {
			if st.Utterance != uid || st.Phase != convWaiting {
				return false
			}
			st.Phase = convListening
			return true
		})
		if err := v.recognizer().Start(start.id, g.lang, g.hint); err != nil {
			v.fail(u, err)
			return audioResult{}, err
		}
	}
	if cur != nil {
		partial, err := v.recognizer().Feed(cur.id, feed)
		if err != nil {
			v.fail(u, err)
			return audioResult{}, err
		}
		v.mu.Lock()
		cur.partial = partial
		v.mu.Unlock()
	}
	v.warmFlush(uid)
	if frames := strings.Count(flags, "1"); frames > 0 {
		v.bargeStep(u, frames)
	}
	return v.gateDecide(u, ready)
}

func (v *voice) clientFlags(u *utterance, pcm []byte, in gateInput) (string, error) {
	uid := u.state.Utterance
	var err error
	if len(pcm) > 0 {
		_, err = v.turns().Voice(uid, pcm)
	}
	if len(pcm) == 0 && in.silence > 0 {
		v.mu.Lock()
		talked := u.gate.talked
		v.mu.Unlock()
		if talked {
			zeros := make([]byte, int(min(in.silence, turnWaitMax)*bytesPerSecond/time.Second))
			for len(zeros) > 0 && err == nil {
				n := min(len(zeros), maxChunkBytes)
				_, err = v.turns().Voice(uid, zeros[:n])
				zeros = zeros[n:]
			}
		}
	}
	frames := (len(pcm) + turnFrameBytes - 1) / turnFrameBytes
	mark := "0"
	if in.speech {
		mark = "1"
	}
	return strings.Repeat(mark, frames), err
}

func (v *voice) gateDecide(u *utterance, ready bool) (audioResult, error) {
	g, uid := u.gate, u.state.Utterance
	auto := ready && g.detector.auto()
	v.mu.Lock()
	partial := g.text()
	u.state.Partial = partial
	ask := auto && g.talked && !g.ending && g.silent >= turnPause && !g.asked
	v.mu.Unlock()
	if ask {
		prob, err := v.turns().Turn(uid)
		logError("turn score", err)
		v.mu.Lock()
		g.asked, g.prob = true, prob
		v.mu.Unlock()
	}
	v.mu.Lock()
	end := ""
	var veto bool
	if !g.ending && g.talked {
		switch {
		case g.pos-g.onset >= turnCap:
			end = endLimit
		case auto && g.asked:
			var wait time.Duration
			wait, veto = g.detector.wait(turnSignal{partial: partial, prob: g.prob, talk: g.pos - g.onset, card: g.card})
			if g.silent >= wait {
				end = endAuto
			}
		}
	}
	commit := end == "" && g.cur != nil && (g.cur.bytes >= maxAudioBytes || g.cur.bytes >= commitBytes() && g.silent >= turnPause || !auto && g.silent >= turnWaitMax)
	if end != "" {
		g.decision = turnDecision{End: end, Veto: veto, Silence: g.silent.Milliseconds()}
		if g.asked {
			g.decision.Prob = new(g.prob)
		}
	}
	v.mu.Unlock()
	switch {
	case end != "":
		v.endTurn(u)
	case commit:
		v.commitSegment(u)
	}
	return audioResult{Partial: partial}, nil
}

func (v *voice) endTurn(u *utterance) {
	g := u.gate
	v.mu.Lock()
	g.ending = true
	g.gen++
	gen, segs := g.gen, slices.Clone(g.segs)
	v.mu.Unlock()
	v.commitSegment(u)
	go v.collect(u, gen, segs)
}

func (v *voice) commitSegment(u *utterance) {
	v.mu.Lock()
	s := u.gate.cur
	u.gate.cur = nil
	v.mu.Unlock()
	if s == nil {
		return
	}
	go func() {
		text, err := v.recognizer().Finish(v.ctx, s.id)
		v.mu.Lock()
		s.text, s.err = text, err
		v.mu.Unlock()
		close(s.done)
	}()
}

func (v *voice) joinSegments(ctx context.Context, segs []*segment) (string, error) {
	var parts []string
	for _, s := range segs {
		select {
		case <-s.done:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		v.mu.Lock()
		text, err, drop := s.text, s.err, s.drop
		v.mu.Unlock()
		if drop {
			continue
		}
		if err != nil && !errors.Is(err, errCancelled) {
			return "", err
		}
		if t := strings.TrimSpace(text); t != "" {
			parts = append(parts, t)
		}
	}
	return v.loadDictionary(ctx).apply(strings.Join(parts, " ")), nil
}

func (v *voice) collect(u *utterance, gen int, segs []*segment) {
	heard, err := v.joinSegments(v.ctx, segs)
	mode, prior := "", ""
	if err == nil {
		mode, prior = v.modeCommand(u, heard, segs)
	}
	g, uid := u.gate, u.state.Utterance
	if err != nil {
		v.mu.Lock()
		current := g.gen == gen
		v.mu.Unlock()
		if current {
			v.fail(u, err)
		}
		return
	}
	v.mu.Lock()
	if g.gen != gen || !g.ending || !u.accepting() {
		v.mu.Unlock()
		return
	}
	if strings.IndexFunc(heard, isWordRune) < 0 {
		g.ending, g.talked, g.segs, g.tail = false, false, nil, 0
		g.gen++
		u.silence = v.after(turnSleepAfter, func() { v.sleep(u) })
		v.mu.Unlock()
		return
	}
	if mode == modeMute {
		g.gen++
		v.mu.Unlock()
		v.muteByVoice(u)
		return
	}
	if mode != "" && prior != "" {
		heard = prior
	}
	g.heard = heard
	reason := g.decision.End
	sendAt := v.now().Add(g.undo)
	g.window = v.after(g.undo, func() { v.sendTurn(u, gen) })
	v.mu.Unlock()
	if mode != "" && prior != "" {
		v.setQuiet(mode == modeQuiet)
	}
	v.update(u, func(s *State) {
		s.Heard = heard
		s.SendAt = sendAt.UTC().Format(sendAtLayout)
	})
	v.convUpdate(func(st *ConversationState) bool {
		if st.Utterance != uid {
			return false
		}
		st.Phase, st.SendAt, st.End, st.UndoMs = convSending, sendAt.UTC().Format(sendAtLayout), reason, int(g.undo.Milliseconds())
		return true
	})
}

func (v *voice) finishTurn(ctx context.Context, u *utterance, micEnded bool) (string, error) {
	g := u.gate
	u.feed.Lock()
	v.mu.Lock()
	if !u.accepting() {
		v.mu.Unlock()
		u.feed.Unlock()
		return "", errUnknownUtterance
	}
	if g.ending && g.heard != "" {
		gen, heard := g.gen, g.heard
		v.mu.Unlock()
		u.feed.Unlock()
		v.sendTurn(u, gen)
		return heard, nil
	}
	g.ending = true
	g.gen++
	g.decision = turnDecision{End: endKey, Silence: g.silent.Milliseconds()}
	if g.asked {
		g.decision.Prob = new(g.prob)
	}
	stopTimer(g.window)
	gen, segs := g.gen, slices.Clone(g.segs)
	v.mu.Unlock()
	v.commitSegment(u)
	u.feed.Unlock()
	heard, err := v.joinSegments(ctx, segs)
	if err != nil {
		v.fail(u, err)
		return "", err
	}
	if strings.IndexFunc(heard, isWordRune) < 0 {
		err := v.silenceError(u, micEnded)
		if errors.Is(err, errNoSound) {
			v.convUpdate(func(st *ConversationState) bool {
				st.Error = msgNoSound
				return true
			})
		}
		v.fail(u, err)
		return heard, nil
	}
	v.mu.Lock()
	g.heard = heard
	v.mu.Unlock()
	v.sendTurn(u, gen)
	return heard, nil
}

func (v *voice) sendTurn(u *utterance, gen int) {
	g, uid := u.gate, u.state.Utterance
	u.feed.Lock()
	v.mu.Lock()
	if g.gen != gen || !g.ending || g.heard == "" || !u.accepting() {
		v.mu.Unlock()
		u.feed.Unlock()
		return
	}
	u.closing = true
	stopTimer(g.window)
	heard, decision, audio := g.heard, g.decision, g.audio
	g.audio = nil
	v.mu.Unlock()
	u.feed.Unlock()
	v.turns().Close(uid)
	v.logTurnAudio(u, decision, heard, audio)
	if !v.update(u, func(s *State) {
		s.Heard, s.SendAt = heard, ""
		s.Phase = phaseThinking
	}) {
		return
	}
	v.convUpdate(func(st *ConversationState) bool {
		if st.Utterance != uid {
			return false
		}
		st.Phase, st.SendAt, st.End = convSending, "", decision.End
		return true
	})
	go v.converse(u, heard)
}

func (v *voice) closeGate(u *utterance) {
	g := u.gate
	v.mu.Lock()
	stopTimer(g.window)
	var open []string
	for _, s := range g.segs {
		select {
		case <-s.done:
		default:
			open = append(open, s.id)
		}
	}
	v.mu.Unlock()
	for _, id := range open {
		v.recognizer().Cancel(id)
	}
	v.turns().Close(u.state.Utterance)
}

func (v *voice) sleep(u *utterance) {
	working := v.conversation().Working
	v.mu.Lock()
	idle := !u.gate.talked && u.accepting()
	if idle && working {
		u.silence = v.after(turnSleepAfter, func() { v.sleep(u) })
		idle = false
	}
	v.mu.Unlock()
	if !idle {
		return
	}
	uid := u.state.Utterance
	_ = v.cancel(u.workspace, uid)
	v.convUpdate(func(st *ConversationState) bool {
		if st.Phase != convWaiting && st.Phase != convListening || st.Utterance != "" || st.Workspace != u.workspace {
			return false
		}
		st.Phase, st.AsleepWhy = convAsleep, asleepSilence
		return true
	})
}

func (v *voice) convTalking(uid string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	u := v.utterances[uid]
	return u != nil && u.gate != nil && u.gate.talked
}

func (g *turnGate) live() string {
	if g.cur == nil {
		return ""
	}
	return g.cur.partial
}

func (g *turnGate) text() string {
	var parts []string
	for _, s := range g.segs {
		if s.drop {
			continue
		}
		t := s.partial
		select {
		case <-s.done:
			t = s.text
		default:
		}
		if t = strings.TrimSpace(t); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

func (v *voice) logTurn(u *utterance, d turnDecision, undone bool, text string) {
	v.writeTurnLog(turnLogLine{turnDecision: d, Undone: undone, Text: text})
}

func (v *voice) logTurnAudio(u *utterance, d turnDecision, text string, audio []byte) {
	line := turnLogLine{turnDecision: d, Text: text}
	if len(audio) > 0 && v.turnDir() != "" {
		name := fmt.Sprintf("%s-%d.wav", u.state.Utterance, v.conversation().Turn)
		if err := writeWAV(filepath.Join(v.turnDir(), name), audio); err != nil {
			logError("keep turn audio", err)
		} else {
			line.Audio = name
		}
	}
	v.writeTurnLog(line)
}

func (v *voice) writeTurnLog(line turnLogLine) {
	dir := v.turnDir()
	if dir == "" {
		return
	}
	line.Time = v.now().UTC().Format(sendAtLayout)
	line.Turn = v.conversation().Turn
	b, err := json.Marshal(line)
	if err != nil {
		logError("turn log", err)
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		logError("turn log", err)
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, turnLogFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		logError("turn log", err)
		return
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	logError("turn log", err)
}

func (v *voice) turnDir() string {
	if v.turnLogDir != "" {
		return v.turnLogDir
	}
	if dir := pluginsdk.StateDir(); dir != "" {
		return filepath.Join(dir, turnLogDir)
	}
	return ""
}

func writeWAV(path string, pcm []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(pcm)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], 1)
	binary.LittleEndian.PutUint32(h[24:], 16000)
	binary.LittleEndian.PutUint32(h[28:], bytesPerSecond)
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(pcm)))
	return os.WriteFile(path, append(h, pcm...), 0o600)
}

func stopTimer(t stopper) {
	if t != nil {
		t.Stop()
	}
}

func preRollBytes() int {
	return int(turnPreRoll * bytesPerSecond / time.Second)
}

func commitBytes() int {
	return int(turnCommitEvery * bytesPerSecond / time.Second)
}
