package main

import (
	"context"
	_ "embed"
	"strings"
	"time"

	"clubmate/plugins/internal/claudecli"
)

const (
	ackTimeout = 2500 * time.Millisecond
	ackGap     = 15 * time.Second
)

var (
	//go:embed ack.md
	ackPrompt string

	ackFixed = map[bool]string{true: "Сейчас посмотрю.", false: "On it."}
)

type ackMark struct {
	sent int
	turn int
	key  string
}

func startAcker() cleaner {
	claude, err := claudecli.Find()
	if err != nil {
		return &claudeCleaner{err: err}
	}
	cmd := claudecli.Command(context.Background(), claude, claudecli.Haiku, ackPrompt, "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	c := newClaudeCleaner(cmd)
	c.tag = "request"
	return c
}

type ackJob struct {
	done chan struct{}
	text string
}

func (v *voice) startAck(heard string) *ackJob {
	s, _, err := v.loadSettings(v.ctx)
	logError("load settings", err)
	if s.WorkSpeech != workSpeechSays {
		return nil
	}
	c := v.conv
	c.mu.Lock()
	if c.silent() || c.rec.Session == "" {
		c.mu.Unlock()
		return nil
	}
	sum := c.asum
	if sum != nil {
		c.asum = nil
	}
	c.mu.Unlock()
	if sum != nil {
		v.restock(func(c *convState) *cleaner { return &c.asum }, v.acker)
	}
	job := &ackJob{done: make(chan struct{}), text: ackFixed[wordingFor(heard) == russian]}
	if sum == nil {
		close(job.done)
		return job
	}
	go func() {
		defer close(job.done)
		ctx, cancel := context.WithTimeout(v.ctx, ackTimeout)
		said, err := sum.Clean(ctx, heard)
		cancel()
		sum.Close()
		switch {
		case err != nil:
			logError("acknowledgement", err)
		case strings.IndexFunc(said, isWordRune) < 0:
			job.text = ""
		default:
			job.text = said
		}
	}()
	return job
}

func (v *voice) acknowledge(job *ackJob) {
	if job == nil {
		return
	}
	c := v.conv
	c.mu.Lock()
	mark := ackMark{sent: c.state.Sent, turn: c.rec.LastTurn, key: c.rec.LastStatus + c.rec.LastKey}
	c.mu.Unlock()
	<-job.done
	if job.text == "" || !v.mayAck(mark) {
		return
	}
	c.mu.Lock()
	c.ackAt = v.now()
	c.mu.Unlock()
	v.speak(job.text, false)
}

func (v *voice) mayAck(mark ackMark) bool {
	c := v.conv
	c.mu.Lock()
	st := c.state
	same := st.Sent == mark.sent && c.rec.LastTurn == mark.turn && c.rec.LastStatus+c.rec.LastKey == mark.key
	quiet := c.silent()
	c.mu.Unlock()
	if !same || quiet || !st.Working || st.Paused || st.Confirm != "" {
		return false
	}
	if st.Phase != convWaiting && st.Phase != convListening {
		return false
	}
	return st.Utterance == "" || !v.convTalking(st.Utterance)
}
