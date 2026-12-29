package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

const (
	elevenURL          = "https://api.elevenlabs.io"
	elevenURLEnv       = "CLUBMATE_VOICE_ELEVEN_URL"
	elevenModel        = "eleven_v4_turbo"
	elevenTimeout      = 10 * time.Second
	elevenSpeech       = time.Minute
	elevenErrorBytes   = 4096
	elevenPremade      = "premade"
	elevenProfessional = "professional"
)

var (
	errElevenKey  = errors.New("ElevenLabs refused the key; it needs access to Text to Speech")
	errElevenPaid = errors.New("this ElevenLabs voice needs a paid plan; pick another voice in Settings › Voice")

	elevenVoices = []elevenVoice{
		{ID: "iP95p4xoKVk53GoZ742B", Name: "Chris - Charming, Down-to-Earth", Category: elevenPremade},
		{ID: "cjVigY5qzO86Huf0OWal", Name: "Eric - Smooth, Trustworthy", Category: elevenPremade},
		{ID: "EXAVITQu4vr4xnSDxMaL", Name: "Sarah - Mature, Reassuring, Confident", Category: elevenPremade},
	}
)

type elevenVoice struct {
	ID       string `json:"voice_id"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

type elevenSpeaker struct {
	ctx     context.Context
	url     string
	key     string
	voice   string
	speed   float64
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func elevenEndpoint() string {
	if os.Getenv(testModeEnv) == "1" {
		return cmp.Or(os.Getenv(elevenURLEnv), elevenURL)
	}
	return elevenURL
}

func newElevenSpeaker(ctx context.Context, endpoint, key, voice string, speed float64) *elevenSpeaker {
	return &elevenSpeaker{ctx: ctx, url: endpoint, key: key, voice: voice, speed: speed, cancels: map[string]context.CancelFunc{}}
}

func (s *elevenSpeaker) Speak(id, text string) *speechBuf {
	b := newSpeechBuf(s.speed)
	ctx, cancel := context.WithTimeout(s.ctx, elevenSpeech)
	s.mu.Lock()
	s.cancels[id] = cancel
	s.mu.Unlock()
	go func() {
		defer s.Cancel(id)
		err := s.stream(ctx, text, b)
		if err != nil && !errors.Is(err, context.Canceled) {
			logError("ElevenLabs speech", err)
		}
		if errors.Is(err, context.Canceled) {
			err = errCancelled
		}
		b.finish(err)
	}()
	return b
}

func (s *elevenSpeaker) Cancel(id string) {
	s.mu.Lock()
	cancel := s.cancels[id]
	delete(s.cancels, id)
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *elevenSpeaker) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, cancel := range s.cancels {
		cancel()
		delete(s.cancels, id)
	}
}

func (s *elevenSpeaker) stream(ctx context.Context, text string, b *speechBuf) error {
	body, err := json.Marshal(map[string]string{"text": text, "model_id": elevenModel})
	if err != nil {
		return err
	}
	resp, err := elevenDo(ctx, http.MethodPost, s.url+"/v1/text-to-speech/"+url.PathEscape(s.voice)+"/stream?output_format=pcm_24000", s.key, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	chunk := make([]byte, 16<<10)
	for {
		n, err := resp.Body.Read(chunk)
		b.add(chunk[:n])
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func fetchElevenVoices(ctx context.Context, endpoint, key string) ([]elevenVoice, error) {
	ctx, cancel := context.WithTimeout(ctx, elevenTimeout)
	defer cancel()
	resp, err := elevenDo(ctx, http.MethodGet, endpoint+"/v2/voices?page_size=100", key, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var list struct {
		Voices []elevenVoice `json:"voices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("read the ElevenLabs voices: %w", err)
	}
	return list.Voices, nil
}

func elevenDo(ctx context.Context, method, target, key string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("xi-api-key", key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		return nil, unreachable(err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, elevenErrorBytes))
	return nil, elevenError(resp.StatusCode, raw)
}

func elevenError(status int, raw []byte) error {
	var reply struct {
		Detail struct {
			Status  string `json:"status"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"detail"`
	}
	_ = json.Unmarshal(raw, &reply)
	switch {
	case reply.Detail.Status == "quota_exceeded" || reply.Detail.Code == "quota_exceeded":
		return errScribeQuota
	case status == http.StatusPaymentRequired:
		return errElevenPaid
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return errElevenKey
	}
	return fmt.Errorf("ElevenLabs speech failed (%d): %s", status, clip(cmp.Or(reply.Detail.Message, http.StatusText(status)), 200))
}
