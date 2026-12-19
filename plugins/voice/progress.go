package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
)

const (
	workSpeechSays   = "says"
	workSpeechSounds = "sounds"

	progressEvery = 45 * time.Second
	progressQuiet = 20 * time.Second
)

var (
	errProgressDropped = errors.New("queue full; dropped a progress event")

	//go:embed progress.md
	progressPrompt string

	neutralRussian = map[string]string{"read": "Читаю код.", "search": "Ищу в проекте.", "edit": "Правлю файлы.", "execute": "Запускаю команду.", "fetch": "Смотрю в сети.", "think": "Думаю."}
	neutralEnglish = map[string]string{"read": "Reading the code.", "search": "Searching the project.", "edit": "Editing files.", "execute": "Running a command.", "fetch": "Looking it up online.", "think": "Thinking."}
)

type progressState struct {
	turn   int
	spoken bool
	last   time.Time
	tool   string
	quiet  stopper
}

func startProgressor() cleaner {
	claude, err := claudecli.Find()
	if err != nil {
		return &claudeCleaner{err: err}
	}
	cmd := claudecli.Command(context.Background(), claude, claudecli.Haiku, progressPrompt, "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	c := newClaudeCleaner(cmd)
	c.tag = "message"
	return c
}

func (v *voice) progressEvent(ev json.RawMessage) {
	var p agentsapi.Progress
	if err := json.Unmarshal(ev, &p); err != nil {
		logError("decode agents.progress", err)
		return
	}
	select {
	case v.conv.progress <- p:
	default:
		logError("agents.progress", errProgressDropped)
	}
}

func (v *voice) progressWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case p := <-v.conv.progress:
			v.onProgress(ctx, p)
		}
	}
}

func (v *voice) onProgress(ctx context.Context, p agentsapi.Progress) {
	c := v.conv
	c.mu.Lock()
	rec := c.rec
	if rec.Session == "" || p.Session != rec.Session || p.Workspace != rec.Workspace || p.Turn < c.prog.turn || p.Turn < rec.LastTurn || p.Turn == rec.LastTurn && rec.LastStatus == statusDone {
		c.mu.Unlock()
		return
	}
	if p.Turn > c.prog.turn {
		stopTimer(c.prog.quiet)
		c.prog = progressState{turn: p.Turn}
		c.prog.quiet = v.after(progressQuiet, func() { v.progressQuiet(p.Turn) })
	}
	if p.Tool != "" {
		c.prog.tool = p.Tool
	}
	c.mu.Unlock()
	uid := v.conversation().Utterance
	talking := uid != "" && v.convTalking(uid)
	v.convUpdate(func(st *ConversationState) bool {
		if st.Working || st.Phase == convOff {
			return false
		}
		st.Working = true
		if st.Phase == convListening && !talking {
			st.Phase = convWaiting
		}
		return true
	})
	if p.Text == "" {
		return
	}
	s, _, err := v.loadSettings(ctx)
	logError("load settings", err)
	if s.WorkSpeech != workSpeechSays {
		return
	}
	if !v.mayReport(p.Turn, true) {
		return
	}
	sum := v.takeProgressor()
	if sum == nil {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, summaryTimeout)
	text, err := sum.Clean(cctx, p.Text)
	cancel()
	sum.Close()
	if err != nil || strings.IndexFunc(text, isWordRune) < 0 {
		logError("progress text", err)
		return
	}
	if !v.mayReport(p.Turn, true) {
		return
	}
	v.reportProgress(p.Turn, text)
}

func (v *voice) takeProgressor() cleaner {
	c := v.conv
	c.mu.Lock()
	sum := c.psum
	if sum != nil {
		c.psum = nil
	}
	c.mu.Unlock()
	if sum != nil {
		v.restock(func(c *convState) *cleaner { return &c.psum }, v.progressor)
	}
	return sum
}

func (v *voice) mayReport(turn int, text bool) bool {
	c := v.conv
	c.mu.Lock()
	st := c.state
	fresh := c.prog.turn == turn && c.rec.Session != ""
	paced := text && c.prog.spoken && v.now().Sub(c.prog.last) < progressEvery
	echo := text && !c.prog.spoken && !c.ackAt.IsZero() && v.now().Sub(c.ackAt) < ackGap
	c.mu.Unlock()
	if !fresh || !st.Working || st.Paused || st.Confirm != "" || paced || echo {
		return false
	}
	if st.Phase != convWaiting && st.Phase != convListening {
		return false
	}
	return st.Utterance == "" || !v.convTalking(st.Utterance)
}

func (v *voice) reportProgress(turn int, text string) {
	c := v.conv
	c.mu.Lock()
	if c.prog.turn != turn {
		c.mu.Unlock()
		return
	}
	c.prog.spoken, c.prog.last = true, v.now()
	stopTimer(c.prog.quiet)
	c.prog.quiet = nil
	c.mu.Unlock()
	v.speak(text, false)
}

func (v *voice) progressQuiet(turn int) {
	s, _, err := v.loadSettings(v.ctx)
	logError("load settings", err)
	if s.WorkSpeech != workSpeechSays {
		return
	}
	c := v.conv
	c.mu.Lock()
	tool, spoken, title := c.prog.tool, c.prog.spoken, c.state.Title
	c.mu.Unlock()
	if spoken || tool == "" || !v.mayReport(turn, false) {
		return
	}
	phrases := neutralEnglish
	if wordingFor(title) == russian {
		phrases = neutralRussian
	}
	text, ok := phrases[tool]
	if !ok {
		text = map[bool]string{true: "Работаю.", false: "Working on it."}[wordingFor(title) == russian]
	}
	v.reportProgress(turn, text)
}
