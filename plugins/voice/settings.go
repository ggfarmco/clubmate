package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	settingsKey     = "settings"
	settingsSlot    = "voice.settings"
	settingsTopic   = "voice.settings-changed"
	defaultModel    = "nemotron"
	maxKeytermBytes = 50
	scribeModelID   = "scribe"
	scribeV2ModelID = "scribe-v2"
	engineScribe    = "scribe"
	micNote         = "The microphone is open while voice is awake, but only speech leaves the Mac."
	keySet          = "set"
	keyNone         = "none"
)

var (
	errVoiceOff    = errors.New("voice is off; turn it on in Settings → Voice")
	errScribeNoKey = errors.New("ElevenLabs Scribe needs a key; add it in Settings → Voice")
	errKeyUserOnly = errors.New("only the user sets the ElevenLabs key")

	models = []model{
		{ID: "nemotron", Title: "Nemotron 0.6B", Detail: "Shows text while you speak · about 0.35 GB of memory", engine: "transcribe", repo: "handy-computer/nemotron-3.5-asr-streaming-0.6b-gguf/nemotron-3.5-asr-streaming-0.6b-Q8_0.gguf", revision: "53ce288f69326b415aeef030cfcb02a08a8096dd", sha256: "b94545b313b3223fda7b2857a52681da813935c2127643d1e9ff0c23d988089c"},
		{ID: "whisper-turbo", Title: "Whisper large-v3 turbo", Detail: "Most accurate, text comes once a second · about 0.75 GB of memory", engine: "transcribe", repo: "handy-computer/whisper-large-v3-turbo-gguf/whisper-large-v3-turbo-Q8_0.gguf", revision: "18ada752005f5fddef499256f9a458d0b37a203a", sha256: "257aa7ec9121c22c167d5e2c49e3e76b4ba0e6e27ebc13074eba0a80f8190220"},
		{ID: "qwen3-asr", Title: "Qwen3-ASR 1.7B", Detail: "Local, accurate with English terms inside Russian · 2.2 GB download", engine: "transcribe", repo: "handy-computer/Qwen3-ASR-1.7B-gguf/Qwen3-ASR-1.7B-Q8_0.gguf", revision: "0e0a596e3959c3f3f2ab7d443a5b6f0f4a4bba6f", sha256: "9a0d81792dfea2d5f278b8a63deb3ea6e02139ce42c2301f32ea19c4f77526b7"},
		{ID: scribeModelID, Title: "ElevenLabs Scribe v3", Detail: "Cloud · best with Russian and English in one phrase · audio leaves this Mac", engine: engineScribe, repo: "scribe_v3_live"},
		{ID: scribeV2ModelID, Title: "ElevenLabs Scribe v2", Detail: "Cloud · the older Scribe, if v3 misbehaves · audio leaves this Mac", engine: engineScribe, repo: "scribe_v2_realtime"},
	}
)

type model struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	engine   string
	repo     string
	revision string
	sha256   string
}

type settings struct {
	Enabled       bool   `json:"enabled"`
	Model         string `json:"model"`
	EndOfPhrase   string `json:"endOfPhrase,omitempty"`
	KeepTurnAudio bool   `json:"keepTurnAudio,omitempty"`
	WorkSpeech    string `json:"workSpeech,omitempty"`
	HeadphonesMic string `json:"micWithHeadphones,omitempty"`
	Sounds        *bool  `json:"sounds,omitempty"`
	SpeakerBarge  *bool  `json:"speakerBarge,omitempty"`
}

type settingsResult struct {
	settings
	Models    []model `json:"models"`
	ScribeKey string  `json:"scribeKey"`
}

type settingsArgs struct {
	Enabled       *bool   `json:"enabled"`
	Model         *string `json:"model"`
	ScribeKey     *string `json:"scribeKey"`
	EndOfPhrase   *string `json:"endOfPhrase"`
	KeepTurnAudio *bool   `json:"keepTurnAudio"`
	WorkSpeech    *string `json:"workSpeech"`
	HeadphonesMic *string `json:"micWithHeadphones"`
	Sounds        *bool   `json:"sounds"`
	SpeakerBarge  *bool   `json:"speakerBarge"`
}

type appliedSettings struct {
	enabled bool
	model   string
	key     string
}

type stoppable interface {
	stop()
}

type offRecognizer struct{}

func (offRecognizer) Start(string, string, string) error { return errVoiceOff }

func (offRecognizer) Feed(string, []byte) (string, error) { return "", errRecognizerStopped }

func (offRecognizer) Finish(context.Context, string) (string, error) {
	return "", errRecognizerStopped
}

func (offRecognizer) Cancel(string) {}

func (offRecognizer) Ready() bool { return false }

func (v *voice) settings(ctx context.Context) (settingsResult, error) {
	s, key, err := v.loadSettings(ctx)
	return result(s, key), err
}

func result(s settings, key string) settingsResult {
	state := keyNone
	if key != "" {
		state = keySet
	}
	return settingsResult{settings: s, Models: models, ScribeKey: state}
}

func (v *voice) setSettings(ctx context.Context, args settingsArgs, agent bool) (settingsResult, error) {
	if args.ScribeKey != nil && agent {
		return settingsResult{}, errKeyUserOnly
	}
	v.settingsMu.Lock()
	defer v.settingsMu.Unlock()
	s, key, err := v.loadSettings(ctx)
	if err != nil {
		return settingsResult{}, err
	}
	newKey := key
	if args.ScribeKey != nil {
		newKey = strings.TrimSpace(*args.ScribeKey)
	}
	if args.Model != nil {
		if _, ok := findModel(*args.Model); !ok {
			return settingsResult{}, fmt.Errorf("unknown voice model %q", *args.Model)
		}
		if usesScribe(*args.Model) && newKey == "" {
			return settingsResult{}, errScribeNoKey
		}
	}
	if args.EndOfPhrase != nil && *args.EndOfPhrase != endOfPhraseAuto && *args.EndOfPhrase != endOfPhraseKey {
		return settingsResult{}, fmt.Errorf("unknown endOfPhrase %q, want auto or key", *args.EndOfPhrase)
	}
	if args.WorkSpeech != nil && *args.WorkSpeech != workSpeechSays && *args.WorkSpeech != workSpeechSounds {
		return settingsResult{}, fmt.Errorf("unknown workSpeech %q, want says or sounds", *args.WorkSpeech)
	}
	if args.HeadphonesMic != nil && *args.HeadphonesMic != inputMac && *args.HeadphonesMic != inputHeadphones {
		return settingsResult{}, fmt.Errorf("unknown micWithHeadphones %q, want mac or headphones", *args.HeadphonesMic)
	}
	if args.ScribeKey != nil {
		if newKey == "" {
			err = v.keys.remove(ctx)
		} else {
			err = v.keys.save(ctx, newKey)
		}
		if err != nil {
			return settingsResult{}, err
		}
		key = newKey
		if key == "" && usesScribe(s.Model) {
			s.Model = defaultModel
		}
	}
	if args.Model != nil {
		s.Model = *args.Model
	}
	if args.Enabled != nil {
		s.Enabled = *args.Enabled
	}
	if args.EndOfPhrase != nil {
		s.EndOfPhrase = *args.EndOfPhrase
	}
	if args.KeepTurnAudio != nil {
		s.KeepTurnAudio = *args.KeepTurnAudio
	}
	if args.WorkSpeech != nil {
		s.WorkSpeech = *args.WorkSpeech
	}
	if args.HeadphonesMic != nil {
		s.HeadphonesMic = *args.HeadphonesMic
	}
	if args.Sounds != nil {
		s.Sounds = args.Sounds
	}
	if args.SpeakerBarge != nil {
		s.SpeakerBarge = args.SpeakerBarge
	}
	if err := v.h.StorageSet(ctx, settingsKey, s); err != nil {
		return settingsResult{}, err
	}
	v.apply(s, key)
	v.conversationSettingsChanged(s)
	if !s.Enabled {
		v.convLife.Lock()
		v.conversationOff()
		v.convLife.Unlock()
	}
	logError("render settings", v.renderSettings(ctx, s, key))
	res := result(s, key)
	_, err = v.h.Publish(ctx, settingsTopic, res)
	logError("publish "+settingsTopic, err)
	return res, nil
}

func (v *voice) renderSettings(ctx context.Context, s settings, key string) error {
	placeholder := "Paste a key with Speech to Text access"
	if key != "" {
		placeholder = "Key stored · type a new one to replace it"
	}
	options := make([]sdui.Option, 0, len(models))
	for _, m := range models {
		options = append(options, sdui.Option{Value: m.ID, Label: m.Title + " · " + m.Detail})
	}
	_, err := v.h.Render(ctx, "", settingsSlot, sdui.VStack(
		sdui.SettingRow("Voice input", "Hold ⌥Space or click the mic in the status bar to talk. Off stops the recognizer and frees its memory.", sdui.WithAction(sdui.Toggle("enabled", s.Enabled), "enabled")),
		sdui.SettingRow("Model", "", sdui.WithAction(sdui.Select("model", options, s.Model), "model")),
		sdui.SettingRow("End of phrase", "Automatic: the agent answers after a pause when the phrase sounds finished. ⌥Space only: the phrase goes only when you press ⌥Space.", sdui.WithAction(sdui.Select("endOfPhrase", []sdui.Option{{Value: endOfPhraseAuto, Label: "Automatic"}, {Value: endOfPhraseKey, Label: "⌥Space only"}}, s.EndOfPhrase), "endOfPhrase")),
		sdui.SettingRow("Keep turn recordings", "Keeps the audio of each voice-mode turn next to the turn log, to tune the end of phrase. Nothing leaves this Mac.", sdui.WithAction(sdui.Toggle("keepTurnAudio", s.KeepTurnAudio), "keepTurnAudio")),
		sdui.SettingRow("While the agent works", "Says what it does: a short spoken line about what the agent is about to do. Sounds only: just the sent sound and the end of the turn.", sdui.WithAction(sdui.Select("workSpeech", []sdui.Option{{Value: workSpeechSays, Label: "Says what it does"}, {Value: workSpeechSounds, Label: "Sounds only"}}, s.WorkSpeech), "workSpeech")),
		sdui.SettingRow("Microphone with headphones", "The Mac's microphone keeps Bluetooth headphones at full sound quality. With the headphones' microphone the quality drops while you talk.", sdui.WithAction(sdui.Select("micWithHeadphones", []sdui.Option{{Value: inputMac, Label: "Mac's microphone"}, {Value: inputHeadphones, Label: "Headphones' microphone"}}, s.HeadphonesMic), "micWithHeadphones")),
		sdui.SettingRow("Interrupt by voice on speakers", "Turns on the Mac's echo cancellation while the agent speaks through the speakers, so your voice can interrupt it. Turn it off if the agent interrupts itself. ⌥Space always interrupts.", sdui.WithAction(sdui.Toggle("speakerBarge", *s.SpeakerBarge), "speakerBarge")),
		sdui.SettingRow("Voice mode sounds", "Soft sounds: prompt sent, reply ready, asleep, error. Never played over speech.", sdui.WithAction(sdui.Toggle("sounds", *s.Sounds), "sounds")),
		sdui.VStack(sdui.Text("Microphone"), sdui.MutedText(micNote)),
		sdui.SettingRow("ElevenLabs key", "Audio and your dictionary's words are sent to ElevenLabs while Scribe is the model. A key limited to Speech to Text is enough.", sdui.WithAction(sdui.WithSecure(sdui.TextField("scribeKey", "", placeholder)), "scribeKey")),
	))
	return err
}

func (v *voice) uiEvent(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	var args settingsArgs
	switch {
	case ev.Slot == settingsSlot && ev.Action == "enabled":
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return nil, fmt.Errorf("enabled: %w", err)
		}
		args.Enabled = &on
	case ev.Slot == settingsSlot && ev.Action == "model":
		var id string
		if err := json.Unmarshal(ev.Value, &id); err != nil {
			return nil, fmt.Errorf("model: %w", err)
		}
		args.Model = &id
	case ev.Slot == settingsSlot && ev.Action == "endOfPhrase":
		var mode string
		if err := json.Unmarshal(ev.Value, &mode); err != nil {
			return nil, fmt.Errorf("endOfPhrase: %w", err)
		}
		args.EndOfPhrase = &mode
	case ev.Slot == settingsSlot && ev.Action == "keepTurnAudio":
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return nil, fmt.Errorf("keepTurnAudio: %w", err)
		}
		args.KeepTurnAudio = &on
	case ev.Slot == settingsSlot && ev.Action == "workSpeech":
		var mode string
		if err := json.Unmarshal(ev.Value, &mode); err != nil {
			return nil, fmt.Errorf("workSpeech: %w", err)
		}
		args.WorkSpeech = &mode
	case ev.Slot == settingsSlot && ev.Action == "micWithHeadphones":
		var mode string
		if err := json.Unmarshal(ev.Value, &mode); err != nil {
			return nil, fmt.Errorf("micWithHeadphones: %w", err)
		}
		args.HeadphonesMic = &mode
	case ev.Slot == settingsSlot && ev.Action == "sounds":
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return nil, fmt.Errorf("sounds: %w", err)
		}
		args.Sounds = &on
	case ev.Slot == settingsSlot && ev.Action == "speakerBarge":
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return nil, fmt.Errorf("speakerBarge: %w", err)
		}
		args.SpeakerBarge = &on
	case ev.Slot == settingsSlot && ev.Action == "scribeKey":
		var key string
		if err := json.Unmarshal(ev.Value, &key); err != nil {
			return nil, fmt.Errorf("scribeKey: %w", err)
		}
		args.ScribeKey = &key
	default:
		return nil, fmt.Errorf("unknown action %q", ev.Action)
	}
	return v.setSettings(ctx, args, ev.Agent)
}

func (s settings) withDefaults() settings {
	if _, ok := findModel(s.Model); !ok {
		s.Model = defaultModel
	}
	if s.EndOfPhrase != endOfPhraseKey {
		s.EndOfPhrase = endOfPhraseAuto
	}
	if s.WorkSpeech != workSpeechSounds {
		s.WorkSpeech = workSpeechSays
	}
	if s.HeadphonesMic != inputHeadphones {
		s.HeadphonesMic = inputMac
	}
	if s.Sounds == nil {
		s.Sounds = new(true)
	}
	if s.SpeakerBarge == nil {
		s.SpeakerBarge = new(true)
	}
	return s
}

func (v *voice) loadSettings(ctx context.Context) (settings, string, error) {
	var s settings
	if _, err := v.h.StorageGet(ctx, settingsKey, &s); err != nil {
		return settings{}.withDefaults(), "", err
	}
	s = s.withDefaults()
	key, err := v.keys.load(ctx)
	if errors.Is(err, errNoKey) {
		err = nil
	}
	if key == "" && usesScribe(s.Model) {
		s.Model = defaultModel
	}
	return s, key, err
}

func (v *voice) apply(s settings, key string) {
	want := appliedSettings{enabled: s.Enabled, model: s.Model, key: key}
	if !usesScribe(s.Model) {
		want.key = ""
	}
	v.recMu.Lock()
	if v.applied != nil && *v.applied == want {
		v.recMu.Unlock()
		return
	}
	prev := v.rec
	var local *procRecognizer
	v.rec = offRecognizer{}
	if s.Enabled {
		m, _ := findModel(s.Model)
		if m.engine == engineScribe {
			v.rec = newScribeRecognizer(v.scribeURL, m.repo, key, v.keyterms)
		} else {
			local = newProcRecognizer(v.asr(m), v.lost)
			v.rec = local
		}
	}
	v.applied = &want
	v.recMu.Unlock()
	if p, ok := prev.(stoppable); ok {
		p.stop()
	}
	if local != nil {
		logError("start recognizer", local.warm())
	}
}

func (v *voice) keyterms() []string {
	d := v.loadDictionary(v.ctx)
	terms := make([]string, 0, len(d.Entries)+len(fixedHints))
	for _, e := range d.Entries {
		terms = append(terms, e.To)
	}
	terms = append(terms, fixedHints...)
	slices.Sort(terms)
	return slices.DeleteFunc(slices.Compact(terms), func(t string) bool {
		return t == "" || len(t) > maxKeytermBytes || strings.ContainsAny(t, `<>{}[]\`)
	})
}

func (v *voice) recognizer() recognizer {
	v.recMu.Lock()
	defer v.recMu.Unlock()
	return v.rec
}

func findModel(id string) (model, bool) {
	for _, m := range models {
		if m.ID == id {
			return m, true
		}
	}
	return model{}, false
}

func usesScribe(id string) bool {
	m, _ := findModel(id)
	return m.engine == engineScribe
}

func asrCommand(m model) func() (*exec.Cmd, error) {
	return func() (*exec.Cmd, error) {
		return asrCmd(m)
	}
}
