package main

import (
	"bufio"
	"encoding/json"
	"os"
)

const (
	fakeTTSEnv        = "VOICE_FAKE_TTS"
	fakeTTSLoadingEnv = "VOICE_FAKE_TTS_LOADING"
)

func fakeTTS() {
	out := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	if os.Getenv(fakeTTSLoadingEnv) != "" {
		_ = out.Encode(map[string]any{"ev": "loading", "got": 10, "total": 40, "left": 3})
		for sc.Scan() {
		}
		return
	}
	_ = out.Encode(map[string]any{"ev": "ready", "engine": "fake", "rate": speechRate})
	for sc.Scan() {
		var msg speakRequest
		if json.Unmarshal(sc.Bytes(), &msg) != nil || msg.Op != "speak" {
			continue
		}
		if msg.Text == "die" {
			os.Exit(3)
		}
		for range len(msg.Text) {
			_ = out.Encode(map[string]any{"ev": "audio", "id": msg.ID, "pcm": make([]byte, 100)})
		}
		_ = out.Encode(map[string]any{"ev": "end", "id": msg.ID})
	}
}
