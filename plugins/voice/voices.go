package main

import (
	"context"
	"sync"
)

type speechChoice struct {
	voice string
	key   string
	speed float64
}

type voiceSwitch struct {
	ctx    context.Context
	local  *procSpeaker
	url    string
	mu     sync.Mutex
	choice speechChoice
	cloud  *elevenSpeaker
	held   bool
}

func newVoiceSwitch(ctx context.Context, local *procSpeaker, endpoint string, choice speechChoice) *voiceSwitch {
	s := &voiceSwitch{ctx: ctx, local: local, url: endpoint}
	s.set(choice)
	return s
}

func (s *voiceSwitch) choose(choice speechChoice) {
	s.mu.Lock()
	wasCloud, held := s.cloud != nil, s.held
	s.set(choice)
	cloud := s.cloud != nil
	s.mu.Unlock()
	if !held || wasCloud == cloud {
		return
	}
	if cloud {
		s.local.release()
		return
	}
	logError("start the speech engine", s.local.warm())
}

func (s *voiceSwitch) set(choice speechChoice) {
	if choice == s.choice {
		return
	}
	s.choice, s.cloud = choice, nil
	s.local.setSpeed(choice.speed)
	if choice.voice != "" {
		s.cloud = newElevenSpeaker(s.ctx, s.url, choice.key, choice.voice, choice.speed)
	}
}

func (s *voiceSwitch) current() *elevenSpeaker {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cloud
}

func (s *voiceSwitch) warm() error {
	s.mu.Lock()
	s.held = true
	cloud := s.cloud
	s.mu.Unlock()
	if cloud != nil {
		return nil
	}
	return s.local.warm()
}

func (s *voiceSwitch) release() {
	s.mu.Lock()
	s.held = false
	s.mu.Unlock()
	s.local.release()
}

func (s *voiceSwitch) Ready() bool { return s.current() != nil || s.local.Ready() }

func (s *voiceSwitch) Failed() error {
	if s.current() != nil {
		return nil
	}
	return s.local.Failed()
}

func (s *voiceSwitch) Loading() *loadProgress {
	if s.current() != nil {
		return nil
	}
	return s.local.Loading()
}

func (s *voiceSwitch) Speak(id, text string) *speechBuf {
	if cloud := s.current(); cloud != nil {
		return cloud.Speak(id, text)
	}
	return s.local.Speak(id, text)
}

func (s *voiceSwitch) Cancel(id string) {
	if cloud := s.current(); cloud != nil {
		cloud.Cancel(id)
	}
	s.local.Cancel(id)
}

func (s *voiceSwitch) stop() {
	if cloud := s.current(); cloud != nil {
		cloud.stop()
	}
	s.local.stop()
}
