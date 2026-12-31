package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"clubmate/pkg/id"
)

const (
	phaseLoading   = "loading"
	phaseListening = "listening"
	phaseSending   = "sending"
	phaseThinking  = "thinking"
	phaseConfirm   = "confirm"
	phaseDone      = "done"
	phaseError     = "error"
	phaseCancelled = "cancelled"

	utterancePrefix = "vu"
	gateClient      = "client"
	bytesPerSecond  = 16000 * 2
	maxAudioBytes   = 60 * bytesPerSecond
	minAudioBytes   = bytesPerSecond / 2
	sendDelay       = time.Second
	sendAtLayout    = "2006-01-02T15:04:05.000Z07:00"
	maxChunkBytes   = 64 << 10
	noSoundAfter    = time.Second
	silentPeak      = 2
	finishedTTL     = 10 * time.Minute

	msgRecognizerStopped = "recognizer stopped"
	msgStillLoading      = "the recognizer is still loading"
	msgNothingHeard      = "nothing heard"
	msgNoSound           = "No sound from the microphone. Check that it works or choose another one."
)

var (
	errUnknownUtterance  = errors.New("unknown utterance")
	errRecognizerStopped = errors.New(msgRecognizerStopped)
	errNothingHeard      = errors.New(msgNothingHeard)
	errNoSound           = errors.New(msgNoSound)
	errChunkTooLarge     = fmt.Errorf("audio chunk over %d bytes", maxChunkBytes)

	languages = []string{"ru", "auto"}
)

type Pointer struct {
	Device    string    `json:"device"`
	Section   string    `json:"section"`
	Selection Selection `json:"selection"`
	Page      Page      `json:"page"`
}

type Selection struct {
	Session string `json:"session,omitempty"`
	Task    int    `json:"task,omitempty"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
}

type State struct {
	Utterance string   `json:"utterance"`
	Mode      string   `json:"mode"`
	Phase     string   `json:"phase"`
	Partial   string   `json:"partial,omitempty"`
	Heard     string   `json:"heard,omitempty"`
	Text      string   `json:"text,omitempty"`
	SendAt    string   `json:"sendAt,omitempty"`
	Plan      string   `json:"plan,omitempty"`
	Result    string   `json:"result,omitempty"`
	Error     string   `json:"error,omitempty"`
	Confirm   *Confirm `json:"confirm,omitempty"`
	Session   string   `json:"session,omitempty"`
	Send      bool     `json:"send,omitempty"`
	Rev       int      `json:"rev"`
}

type Confirm struct {
	ID      int             `json:"id"`
	Title   string          `json:"title"`
	Command string          `json:"command"`
	Args    json.RawMessage `json:"args,omitempty"`
}

type startArgs struct {
	Pointer    Pointer `json:"pointer"`
	Lang       string  `json:"lang"`
	Mode       string  `json:"mode"`
	Format     string  `json:"format"`
	Gate       string  `json:"gate"`
	InsertOnly bool    `json:"insertOnly"`
	phone      bool
}

type audioArgs struct {
	Utterance string   `json:"utterance"`
	PCM       []byte   `json:"pcm"`
	Opus      [][]byte `json:"opus"`
	Seq       int      `json:"seq"`
	Speech    bool     `json:"speech"`
	SilenceMs int      `json:"silenceMs"`
}

type utteranceArgs struct {
	Utterance string `json:"utterance"`
}

type endArgs struct {
	Utterance string `json:"utterance"`
	MicEnded  bool   `json:"micEnded"`
}

type startResult struct {
	Utterance string `json:"utterance,omitempty"`
	Format    string `json:"format,omitempty"`
	Busy      bool   `json:"busy,omitempty"`
}

type audioResult struct {
	Partial string `json:"partial"`
}

const micLogAfter = 3

type endResult struct {
	Heard string `json:"heard"`
}

type utterance struct {
	workspace  string
	where      Context
	clean      *draft
	state      State
	decoder    *opusDecoder
	audioBytes int
	wireBytes  int
	peak       int
	micLogged  bool
	closing    bool
	began      time.Time
	ended      time.Time
	done       chan struct{}
	confirm    chan bool
	confirms   int
	turn       stopper
	silence    stopper
	gate       *turnGate
	clientGate bool
	lastSeq    int
	feed       sync.Mutex
}

func (v *voice) start(ctx context.Context, workspace string, args startArgs) (startResult, error) {
	lang := cmp.Or(args.Lang, languages[0])
	if !slices.Contains(languages, lang) {
		return startResult{}, fmt.Errorf("unknown lang %q, want ru or auto", lang)
	}
	mode := cmp.Or(args.Mode, modeAssistant)
	if !slices.Contains(modes, mode) {
		return startResult{}, fmt.Errorf("unknown mode %q, want assistant, dictation or conversation", mode)
	}
	if mode == modeConversation {
		return v.startConversation(ctx, workspace, args, lang)
	}
	where := Context{Device: args.Pointer.Device, Section: args.Pointer.Section}
	if mode == modeAssistant {
		err := v.assistantAllowed(ctx)
		if err != nil {
			return startResult{}, err
		}
		where, err = resolve(ctx, v.h, workspace, args.Pointer)
		logError("resolve context", err)
	}
	var decoder *opusDecoder
	if args.Format == formatOpus {
		var err error
		if decoder, err = newOpusDecoder(); err != nil {
			return startResult{}, err
		}
	}
	v.cancelListening()
	uid := id.New(utterancePrefix)
	if err := v.recognizer().Start(uid, lang, hintWords(where)); err != nil {
		return startResult{}, err
	}
	u := &utterance{workspace: workspace, where: where, decoder: decoder, began: v.now(), done: make(chan struct{}), state: State{Utterance: uid, Mode: mode, Phase: phaseLoading, Rev: 1}}
	if v.recognizer().Ready() {
		u.state.Phase = phaseListening
	}
	if mode == modeDictation {
		u.clean = v.draft(cleaning(v.loadDictionary(ctx)))
		u.state.Send = !args.InsertOnly && v.dictationSends(ctx)
	}
	v.mu.Lock()
	v.prune()
	v.utterances[uid] = u
	v.mu.Unlock()
	if mode == modeAssistant {
		// Dictation only is stored before cancelTalk looks for utterances: one that it did not see sees the setting here.
		if err := v.assistantAllowed(ctx); err != nil {
			v.drop(u)
			return startResult{}, err
		}
	}
	v.publish(workspace, uid, 1)
	return startResult{Utterance: uid, Format: u.format()}, nil
}

// assistantAllowed leaves voice that is off to the recognizer, which refuses it for every mode.
func (v *voice) assistantAllowed(ctx context.Context) error {
	s, err := v.stored(ctx)
	if err != nil {
		return err
	}
	if s.DictationOnly {
		return s.talks()
	}
	return nil
}

func (v *voice) audio(workspace string, args audioArgs) (audioResult, error) {
	if len(args.PCM) > maxChunkBytes {
		return audioResult{}, errChunkTooLarge
	}
	if err := checkPackets(args.Opus); err != nil {
		return audioResult{}, err
	}
	u := v.lookup(workspace, args.Utterance)
	if u == nil {
		return audioResult{}, errUnknownUtterance
	}
	u.feed.Lock()
	defer u.feed.Unlock()
	v.mu.Lock()
	if !u.accepting() {
		v.mu.Unlock()
		return audioResult{}, errUnknownUtterance
	}
	if args.Seq > 0 {
		if args.Seq <= u.lastSeq {
			partial := u.state.Partial
			v.mu.Unlock()
			return audioResult{Partial: partial}, nil
		}
		u.lastSeq = args.Seq
	}
	room := v.maxAudio() - u.audioBytes
	if u.gate != nil {
		room = math.MaxInt
	}
	v.mu.Unlock()
	pcm, wire, err := u.decode(args, room)
	if errors.Is(err, errWrongFormat) {
		return audioResult{}, err
	}
	if err != nil {
		v.fail(u, err)
		return audioResult{}, err
	}
	v.mu.Lock()
	u.audioBytes += len(pcm)
	u.wireBytes += wire
	u.peak = max(u.peak, peakLevel(pcm))
	if u.gate != nil && !u.micLogged && u.audioBytes >= micLogAfter*bytesPerSecond {
		u.micLogged = true
		logf("microphone %s device=%s audio=%ds peak=%.4f", u.state.Utterance, u.where.Device, micLogAfter, float64(u.peak)/32768)
	}
	v.mu.Unlock()
	if u.gate != nil {
		return v.gateAudio(u, pcm, gateInput{client: u.clientGate, speech: args.Speech, silence: time.Duration(max(0, args.SilenceMs)) * time.Millisecond})
	}
	partial, err := v.recognizer().Feed(u.state.Utterance, pcm)
	if err != nil && !u.takesKeptText(err) {
		v.fail(u, err)
		return audioResult{}, err
	}
	v.mu.Lock()
	u.state.Partial = partial
	loaded := u.state.Phase == phaseLoading && v.recognizer().Ready()
	v.mu.Unlock()
	if loaded {
		v.update(u, func(s *State) { s.Phase = phaseListening })
	}
	return audioResult{Partial: partial}, nil
}

func (v *voice) end(ctx context.Context, workspace string, args endArgs) (endResult, error) {
	u := v.lookup(workspace, args.Utterance)
	if u == nil {
		return endResult{}, errUnknownUtterance
	}
	heard, err := v.finish(ctx, u, args.MicEnded)
	return endResult{Heard: heard}, err
}

func (v *voice) cancel(workspace, uid string) error {
	u := v.lookup(workspace, uid)
	if u == nil {
		return errUnknownUtterance
	}
	if v.drop(u) {
		v.stopTurn(u)
	}
	return nil
}

// drop cancels u at once and says whether the Voice session still works on it.
func (v *voice) drop(u *utterance) bool {
	v.mu.Lock()
	recognizing := u.recognizing()
	turn := u.state.Phase == phaseThinking || u.state.Phase == phaseConfirm
	v.mu.Unlock()
	if !v.update(u, func(s *State) { s.Phase = phaseCancelled }) {
		return false
	}
	if recognizing {
		v.recognizer().Cancel(u.state.Utterance)
	}
	return turn
}

// cancelTalk ends each utterance that is not a dictation. The Voice session is stopped in the background: that can take cancelTimeout, and the caller holds the settings.
func (v *voice) cancelTalk() {
	v.mu.Lock()
	var open []*utterance
	for _, u := range v.utterances {
		if u.state.Mode != modeDictation && !u.terminal() {
			open = append(open, u)
		}
	}
	v.mu.Unlock()
	turns := slices.DeleteFunc(open, func(u *utterance) bool { return !v.drop(u) })
	go func() {
		for _, u := range turns {
			v.stopTurn(u)
		}
	}()
}

func (v *voice) cancelListening() {
	v.mu.Lock()
	var open []*utterance
	for _, u := range v.utterances {
		if u.accepting() {
			open = append(open, u)
		}
	}
	v.mu.Unlock()
	for _, u := range open {
		if v.update(u, func(s *State) { s.Phase = phaseCancelled }) {
			v.recognizer().Cancel(u.state.Utterance)
		}
	}
}

func (v *voice) state(workspace, uid string) (State, error) {
	u := v.lookup(workspace, uid)
	if u == nil {
		return State{}, errUnknownUtterance
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return u.state, nil
}

func (v *voice) lost(id string) {
	uid, _, _ := strings.Cut(id, segmentSep)
	v.mu.Lock()
	u := v.utterances[uid]
	v.mu.Unlock()
	if u != nil {
		v.fail(u, errRecognizerStopped)
	}
}

func (v *voice) finish(ctx context.Context, u *utterance, micEnded bool) (string, error) {
	if u.gate != nil {
		return v.finishTurn(ctx, u, micEnded)
	}
	u.feed.Lock()
	v.mu.Lock()
	if !u.accepting() {
		v.mu.Unlock()
		u.feed.Unlock()
		return "", errUnknownUtterance
	}
	u.closing = true
	short := u.audioBytes < minAudioBytes
	v.mu.Unlock()
	u.feed.Unlock()
	if short {
		v.logUtterance(u, "", 0)
		v.fail(u, v.silenceError(u, micEnded))
		return "", nil
	}
	began := v.now()
	text, err := v.recognizer().Finish(ctx, u.state.Utterance)
	if err != nil && !u.takesKeptText(err) {
		v.fail(u, err)
		return "", err
	}
	heard := v.loadDictionary(ctx).apply(text)
	v.logUtterance(u, heard, v.now().Sub(began))
	if strings.IndexFunc(heard, isWordRune) < 0 {
		v.fail(u, v.silenceError(u, micEnded))
		return heard, nil
	}
	if u.state.Mode == modeDictation {
		if !v.update(u, func(s *State) {
			s.Heard = heard
			s.Phase = phaseThinking
		}) {
			return "", errUnknownUtterance
		}
		go v.dictate(u, heard)
		return heard, nil
	}
	if !v.update(u, func(s *State) {
		s.Heard = heard
		s.Phase = phaseSending
		s.SendAt = v.now().Add(sendDelay).UTC().Format(sendAtLayout)
		u.turn = v.after(sendDelay, func() { v.send(u) })
	}) {
		return "", errUnknownUtterance
	}
	return heard, nil
}

func (v *voice) silenceError(u *utterance, micEnded bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if u.audioBytes < minAudioBytes && micEnded {
		return errNoSound
	}
	opened := u.audioBytes >= minAudioBytes || u.gate == nil && v.now().Sub(u.began) >= noSoundAfter
	if opened && u.peak <= silentPeak {
		return errNoSound
	}
	return errNothingHeard
}

func (v *voice) send(u *utterance) {
	v.mu.Lock()
	sending := u.state.Phase == phaseSending
	v.mu.Unlock()
	if !sending || !v.update(u, func(s *State) { s.Phase = phaseThinking }) {
		return
	}
	v.routeAsync(u)
}

func (v *voice) logUtterance(u *utterance, heard string, final time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()
	logf("utterance %s device=%s format=%s audio=%dB/%.1fs wire=%dB peak=%d/32768 heard=%d final=%dms",
		u.state.Utterance, u.where.Device, u.format(), u.audioBytes, float64(u.audioBytes)/bytesPerSecond, u.wireBytes, u.peak, len([]rune(heard)), final.Milliseconds())
}

func (v *voice) fail(u *utterance, err error) bool {
	msg := err.Error()
	switch {
	case errors.Is(err, errRecognizerStopped):
		msg = msgRecognizerStopped
	case errors.Is(err, context.DeadlineExceeded) && !v.recognizer().Ready():
		msg = msgStillLoading
	}
	v.mu.Lock()
	recognizing := u.recognizing()
	v.mu.Unlock()
	failed := v.update(u, func(s *State) {
		s.Phase = phaseError
		s.Error = msg
	})
	if failed && recognizing && !errors.Is(err, errRecognizerStopped) {
		v.recognizer().Cancel(u.state.Utterance)
	}
	return failed
}

func (v *voice) update(u *utterance, change func(*State)) bool {
	v.mu.Lock()
	if u.terminal() {
		v.mu.Unlock()
		return false
	}
	change(&u.state)
	u.state.Rev++
	ended := u.terminal()
	if ended {
		u.ended = v.now()
		close(u.done)
		for _, t := range []stopper{u.turn, u.silence} {
			if t != nil {
				t.Stop()
			}
		}
	}
	rev := u.state.Rev
	v.mu.Unlock()
	if ended && u.gate != nil {
		v.closeGate(u)
	}
	if ended && u.state.Mode == modeConversation {
		v.convDetach(u.state.Utterance)
	}
	v.publish(u.workspace, u.state.Utterance, rev)
	return true
}

func (v *voice) lookup(workspace, uid string) *utterance {
	v.mu.Lock()
	defer v.mu.Unlock()
	u := v.utterances[uid]
	if u == nil || u.workspace != workspace {
		return nil
	}
	return u
}

func (v *voice) prune() {
	for uid, u := range v.utterances {
		if u.terminal() && v.now().Sub(u.ended) > finishedTTL {
			delete(v.utterances, uid)
		}
	}
}

func peakLevel(pcm []byte) int {
	peak := 0
	for i := 0; i+1 < len(pcm); i += 2 {
		sample := int(int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8))
		peak = max(peak, sample, -sample)
	}
	return peak
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func (u *utterance) format() string {
	if u.decoder != nil {
		return formatOpus
	}
	return formatPCM
}

func (u *utterance) decode(args audioArgs, room int) ([]byte, int, error) {
	if u.decoder == nil {
		if args.Opus != nil {
			return nil, 0, errWrongFormat
		}
		return args.PCM[:min(len(args.PCM), room)], len(args.PCM), nil
	}
	if args.PCM != nil {
		return nil, 0, errWrongFormat
	}
	wire := 0
	for _, p := range args.Opus {
		wire += len(p)
	}
	pcm, err := u.decoder.decode(args.Opus, room)
	return pcm, wire, err
}

func (u *utterance) takesKeptText(err error) bool {
	return u.state.Mode == modeDictation && errors.Is(err, errTextKept)
}

func (u *utterance) accepting() bool {
	return !u.closing && u.recognizing()
}

func (u *utterance) recognizing() bool {
	return u.state.Phase == phaseLoading || u.state.Phase == phaseListening
}

func (u *utterance) terminal() bool {
	return u.state.Phase == phaseDone || u.state.Phase == phaseError || u.state.Phase == phaseCancelled
}
