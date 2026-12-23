package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	settingsKey      = "settings"
	settingsSlot     = "voice.settings"
	settingsTopic    = "voice.settings-changed"
	defaultModel     = "nemotron"
	defaultSpeed     = "1.25"
	defaultSendAfter = "1"
	maxKeytermBytes  = 50
	scribeModelID    = "scribe"
	scribeV2ModelID  = "scribe-v2"
	engineScribe     = "scribe"
	keySet           = "set"
	keyNone          = "none"
	pauseGap         = 8
)

var (
	errVoiceOff    = errors.New("voice is off; turn it on in Settings › Voice")
	errVoiceNoKey  = errors.New("an ElevenLabs voice needs a key; add it in Settings › Voice")
	errScribeNoKey = errors.New("ElevenLabs Scribe needs a key; add it in Settings › Voice")
	errKeyUserOnly = errors.New("only the user sets the ElevenLabs key")

	speechSpeeds = []string{"1", "1.25", "1.5"}
	sendAfters   = map[string]time.Duration{"0.5": 500 * time.Millisecond, "1": time.Second, "1.5": 1500 * time.Millisecond}

	models = []model{
		{ID: "nemotron", Title: "Nemotron 0.6B", Detail: "Shows text while you speak. Uses about 0.35 GB of memory.", engine: "transcribe", repo: "handy-computer/nemotron-3.5-asr-streaming-0.6b-gguf/nemotron-3.5-asr-streaming-0.6b-Q8_0.gguf", revision: "53ce288f69326b415aeef030cfcb02a08a8096dd", sha256: "b94545b313b3223fda7b2857a52681da813935c2127643d1e9ff0c23d988089c"},
		{ID: "whisper-turbo", Title: "Whisper large-v3 turbo", Detail: "Most accurate, text comes once a second. Uses about 0.75 GB of memory.", engine: "transcribe", repo: "handy-computer/whisper-large-v3-turbo-gguf/whisper-large-v3-turbo-Q8_0.gguf", revision: "18ada752005f5fddef499256f9a458d0b37a203a", sha256: "257aa7ec9121c22c167d5e2c49e3e76b4ba0e6e27ebc13074eba0a80f8190220"},
		{ID: "qwen3-asr", Title: "Qwen3-ASR 1.7B", Detail: "Accurate with English terms inside Russian. Runs on this Mac.", Mark: "2.2 GB download", engine: "transcribe", repo: "handy-computer/Qwen3-ASR-1.7B-gguf/Qwen3-ASR-1.7B-Q8_0.gguf", revision: "0e0a596e3959c3f3f2ab7d443a5b6f0f4a4bba6f", sha256: "9a0d81792dfea2d5f278b8a63deb3ea6e02139ce42c2301f32ea19c4f77526b7"},
		{ID: scribeModelID, Title: "ElevenLabs Scribe v3", Detail: "Best with Russian and English in one phrase. Audio goes to ElevenLabs.", Mark: "cloud", engine: engineScribe, repo: "scribe_v3_live"},
		{ID: scribeV2ModelID, Title: "ElevenLabs Scribe v2", Detail: "The older Scribe, if v3 misbehaves. Audio goes to ElevenLabs.", Mark: "cloud", engine: engineScribe, repo: "scribe_v2_realtime"},
	}
)

type model struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Mark     string `json:"-"`
	engine   string
	repo     string
	revision string
	sha256   string
}

type settings struct {
	Enabled        bool   `json:"enabled"`
	Model          string `json:"model"`
	EndOfPhrase    string `json:"endOfPhrase,omitempty"`
	KeepTurnAudio  bool   `json:"keepTurnAudio,omitempty"`
	WorkSpeech     string `json:"workSpeech,omitempty"`
	Microphone     string `json:"microphone,omitempty"`
	MicrophoneName string `json:"microphoneName,omitempty"`
	Voice          string `json:"voice,omitempty"`
	VoiceName      string `json:"voiceName,omitempty"`
	SpeechSpeed    string `json:"speechSpeed,omitempty"`
	Sounds         *bool  `json:"sounds,omitempty"`
	SpeakerBarge   *bool  `json:"speakerBarge,omitempty"`
	SendAfter      string `json:"sendAfter,omitempty"`
	DictationSend  *bool  `json:"dictationSend,omitempty"`
}

type settingsResult struct {
	settings
	Models    []model `json:"models"`
	ScribeKey string  `json:"scribeKey"`
	Privacy   string  `json:"privacy"`
}

type settingsArgs struct {
	Enabled       *bool   `json:"enabled"`
	Model         *string `json:"model"`
	ScribeKey     *string `json:"scribeKey"`
	EndOfPhrase   *string `json:"endOfPhrase"`
	KeepTurnAudio *bool   `json:"keepTurnAudio"`
	WorkSpeech    *string `json:"workSpeech"`
	Microphone    *string `json:"microphone"`
	Voice         *string `json:"voice"`
	SpeechSpeed   *string `json:"speechSpeed"`
	Sounds        *bool   `json:"sounds"`
	SpeakerBarge  *bool   `json:"speakerBarge"`
	SendAfter     *string `json:"sendAfter"`
	DictationSend *bool   `json:"dictationSend"`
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
	m, _ := findModel(s.Model)
	return settingsResult{settings: s, Models: models, ScribeKey: state, Privacy: m.privacy()}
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
	if args.SpeechSpeed != nil && !slices.Contains(speechSpeeds, *args.SpeechSpeed) {
		return settingsResult{}, fmt.Errorf("unknown speechSpeed %q, want one of %s", *args.SpeechSpeed, strings.Join(speechSpeeds, ", "))
	}
	if _, ok := sendAfters[deref(args.SendAfter)]; args.SendAfter != nil && !ok {
		return settingsResult{}, fmt.Errorf("unknown sendAfter %q, want 0.5, 1 or 1.5", *args.SendAfter)
	}
	if args.Voice != nil && *args.Voice != "" && newKey == "" {
		return settingsResult{}, errVoiceNoKey
	}
	if args.Microphone != nil {
		m, ok := pickedMicrophone(v.loadMicrophones(ctx), *args.Microphone)
		if *args.Microphone != "" && !ok && *args.Microphone != s.Microphone {
			return settingsResult{}, fmt.Errorf("no microphone %q is connected", *args.Microphone)
		}
		if ok || *args.Microphone == "" {
			s.Microphone, s.MicrophoneName = *args.Microphone, m.Name
		}
	}
	if args.ScribeKey != nil {
		if newKey == "" {
			err = v.keys.Remove(ctx)
		} else {
			err = v.keys.Save(ctx, newKey)
		}
		if err != nil {
			return settingsResult{}, err
		}
		key = newKey
		if key == "" && usesScribe(s.Model) {
			s.Model = defaultModel
		}
		if key == "" {
			s.Voice, s.VoiceName = "", ""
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
	if args.Voice != nil {
		s.Voice, s.VoiceName = *args.Voice, v.elevenName(*args.Voice)
	}
	if args.SpeechSpeed != nil {
		s.SpeechSpeed = *args.SpeechSpeed
	}
	if args.Sounds != nil {
		s.Sounds = args.Sounds
	}
	if args.SpeakerBarge != nil {
		s.SpeakerBarge = args.SpeakerBarge
	}
	if args.SendAfter != nil {
		s.SendAfter = *args.SendAfter
	}
	if args.DictationSend != nil {
		s.DictationSend = args.DictationSend
	}
	if err := v.h.StorageSet(ctx, settingsKey, s); err != nil {
		return settingsResult{}, err
	}
	return v.use(ctx, s, key), nil
}

func (v *voice) use(ctx context.Context, s settings, key string) settingsResult {
	v.apply(s, key)
	if sw, ok := v.voiceSpeaker().(*voiceSwitch); ok {
		sw.choose(s.speech(key))
	}
	v.conversationSettingsChanged(s)
	if !s.Enabled {
		v.convLife.Lock()
		v.conversationOff()
		v.convLife.Unlock()
	}
	logError("render settings", v.renderSettings(ctx, s, key))
	res := result(s, key)
	_, err := v.h.Publish(ctx, settingsTopic, res)
	logError("publish "+settingsTopic, err)
	return res
}

func (v *voice) renderSettings(ctx context.Context, s settings, key string) error {
	placeholder := "Paste an ElevenLabs key"
	if key != "" {
		placeholder = "Key stored · type a new one to replace it"
	}
	options := make([]sdui.Option, 0, len(models))
	for _, m := range models {
		label := m.Title
		if m.Mark != "" {
			label += " · " + m.Mark
		}
		options = append(options, sdui.Option{Value: m.ID, Label: label})
	}
	chosen, _ := findModel(s.Model)
	_, err := v.h.Render(ctx, "", settingsSlot, sdui.VStack(
		sdui.SettingsMain(
			sdui.SettingRow("Voice input", strings.Join(slices.DeleteFunc([]string{voiceInputHint, v.claude.note()}, func(s string) bool { return s == "" }), "\n"), sdui.WithAction(sdui.Toggle("enabled", s.Enabled), "enabled")),
			microphoneRow(v.loadMicrophones(ctx), s),
			sdui.SettingRow("Agent's voice", s.voiceHint(), sdui.WithAction(sdui.Select("voice", v.voiceOptions(s, key), s.Voice), "voice")),
			sdui.SettingRow("Speech speed", "", sdui.WithAction(sdui.WithSegmented(sdui.Select("speechSpeed", []sdui.Option{{Value: "1", Label: "1×"}, {Value: "1.25", Label: "1.25×"}, {Value: "1.5", Label: "1.5×"}}, s.SpeechSpeed)), "speechSpeed")),
		),
		sdui.SettingsGroup("send", "When to send", s.sendSummary(),
			sdui.SettingRow("Send dictation at once", s.dictationHint(), sdui.WithAction(sdui.Toggle("dictationSend", *s.DictationSend), "dictationSend")),
			sdui.SettingRow("End of phrase", s.phraseHint(), sdui.WithAction(sdui.WithSegmented(sdui.Select("endOfPhrase", []sdui.Option{{Value: endOfPhraseAuto, Label: "Automatic"}, {Value: endOfPhraseKey, Label: "⌥Space only"}}, s.EndOfPhrase)), "endOfPhrase")),
			sdui.SettingRowUnder("Send after", sdui.WithAction(sdui.WithSegmented(sdui.Select("sendAfter", []sdui.Option{{Value: "0.5", Label: "0.5 s"}, {Value: "1", Label: "1 s"}, {Value: "1.5", Label: "1.5 s"}}, s.SendAfter)), "sendAfter"), s.pauseExample()...),
		),
		sdui.SettingsGroup("work", "While the agent works", s.workSummary(),
			sdui.WithKeywords(sdui.SettingRow("Spoken updates", "A short line about what the agent is about to do.", sdui.WithAction(sdui.Select("workSpeech", []sdui.Option{{Value: workSpeechSays, Label: "Says what it does"}, {Value: workSpeechSounds, Label: "Sounds only"}}, s.WorkSpeech), "workSpeech")), "While the agent works"),
			sdui.SettingRow("Interrupt by voice on speakers", "Turn it off if the agent interrupts itself. ⌥Space always interrupts.", sdui.WithAction(sdui.Toggle("speakerBarge", *s.SpeakerBarge), "speakerBarge")),
			sdui.SettingRow("Voice mode sounds", "Soft sounds: prompt sent, reply ready, asleep, error.", sdui.WithAction(sdui.Toggle("sounds", *s.Sounds), "sounds")),
		),
		sdui.SettingsGroup("recognition", "Recognition and privacy", s.recognitionSummary(chosen),
			sdui.SettingRow("Model", chosen.Detail, sdui.WithAction(sdui.Select("model", options, s.Model), "model")),
			sdui.SettingRow("ElevenLabs key", "With Scribe, audio and your dictionary's words go to ElevenLabs. With its voices, the text of spoken answers goes there too. The key needs access to Speech to Text, Text to Speech and to read voices.", sdui.WithAction(sdui.WithSecure(sdui.TextField("scribeKey", "", placeholder)), "scribeKey")),
			sdui.SettingRow("Keep turn recordings", "To tune the end of phrase. Nothing leaves this Mac.", sdui.WithAction(sdui.Toggle("keepTurnAudio", s.KeepTurnAudio), "keepTurnAudio")),
			sdui.WithID(sdui.SettingRow("Privacy", chosen.privacy(), sdui.Spacer()), "privacy"),
		),
	))
	return err
}

func (m model) privacy() string {
	if m.engine == engineScribe {
		return "The microphone is open while voice is awake. With " + m.Title + ", your speech goes to ElevenLabs."
	}
	return "The microphone is open while voice is awake. With " + m.Title + ", audio stays on this Mac."
}

func (s settings) voiceHint() string {
	if s.Voice == "" {
		return "Speaks on this Mac, without a network."
	}
	return "The text of spoken answers goes to ElevenLabs."
}

func (s settings) dictationHint() string {
	if *s.DictationSend {
		return "In a message field, stopping dictation sends the message."
	}
	return "The text goes into the message field, and you send it yourself."
}

func (s settings) phraseHint() string {
	if s.EndOfPhrase == endOfPhraseKey {
		return "In voice mode, a phrase goes only when you press ⌥Space."
	}
	return "In voice mode, a pause ends a phrase if it sounds complete."
}

func (s settings) pauseExample() []sdui.Node {
	if s.EndOfPhrase == endOfPhraseKey {
		return nil
	}
	return []sdui.Node{sdui.WithGap(sdui.HStack(
		sdui.MutedText("You speak"), sdui.Icon("waveform"),
		sdui.Icon("arrow.right"), sdui.MutedText(s.SendAfter+" s to go on"),
		sdui.Icon("arrow.right"), sdui.MutedText("Sent to the agent"),
	), pauseGap)}
}

func (s settings) sendSummary() string {
	dictation, mode := "Dictation waits for you", "Voice mode on ⌥Space"
	if *s.DictationSend {
		dictation = "Dictation immediately"
	}
	if s.EndOfPhrase != endOfPhraseKey {
		mode = "Voice mode after " + s.SendAfter + " s"
	}
	return dictation + " · " + mode
}

func (s settings) workSummary() string {
	var on []string
	if s.WorkSpeech == workSpeechSays {
		on = append(on, "Says what it does")
	}
	if *s.Sounds {
		on = append(on, "Sounds on")
	}
	if len(on) == 0 && *s.SpeakerBarge {
		on = append(on, "Interrupt by voice")
	}
	return cmp.Or(strings.Join(on, " · "), "Off")
}

func (s settings) recognitionSummary(m model) string {
	if s.KeepTurnAudio {
		return m.Title + " · Recordings saved"
	}
	return m.Title + " · No recordings saved"
}

func (s settings) speech(key string) speechChoice {
	speed, err := strconv.ParseFloat(s.SpeechSpeed, 64)
	if err != nil {
		speed = 1
	}
	if s.Voice == "" || key == "" {
		return speechChoice{speed: speed}
	}
	return speechChoice{voice: s.Voice, key: key, speed: speed}
}

func (v *voice) elevenKnown() []elevenVoice {
	v.elevenMu.Lock()
	defer v.elevenMu.Unlock()
	if len(v.elevenList) > 0 {
		return v.elevenList
	}
	return elevenVoices
}

func (v *voice) elevenName(id string) string {
	for _, e := range v.elevenKnown() {
		if e.ID == id {
			return e.Name
		}
	}
	return id
}

func (v *voice) voiceOptions(s settings, key string) []sdui.Option {
	options := []sdui.Option{{Value: "", Label: "Local voice"}}
	if key == "" {
		return options
	}
	v.refreshVoices(key)
	known := v.elevenKnown()
	for _, e := range known {
		label := "ElevenLabs · " + e.Name
		if e.Category == elevenProfessional {
			label += " · paid plan"
		}
		options = append(options, sdui.Option{Value: e.ID, Label: label})
	}
	if s.Voice != "" && !slices.ContainsFunc(known, func(e elevenVoice) bool { return e.ID == s.Voice }) {
		options = append(options, sdui.Option{Value: s.Voice, Label: "ElevenLabs · " + s.VoiceName})
	}
	return options
}

func (v *voice) refreshVoices(key string) {
	v.elevenMu.Lock()
	defer v.elevenMu.Unlock()
	if v.elevenKey == key {
		return
	}
	v.elevenKey, v.elevenList = key, nil
	go func() {
		list, err := fetchElevenVoices(v.ctx, v.elevenURL, key)
		if err != nil {
			logError("list the ElevenLabs voices", err)
			v.elevenMu.Lock()
			if v.elevenKey == key {
				v.elevenKey = ""
			}
			v.elevenMu.Unlock()
			return
		}
		v.settingsMu.Lock()
		defer v.settingsMu.Unlock()
		v.elevenMu.Lock()
		if v.elevenKey == key {
			v.elevenList = list
		}
		v.elevenMu.Unlock()
		s, now, err := v.loadSettings(v.ctx)
		if err == nil {
			err = v.renderSettings(v.ctx, s, now)
		}
		logError("render settings", err)
	}()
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
	case ev.Slot == settingsSlot && ev.Action == "microphone":
		var mode string
		if err := json.Unmarshal(ev.Value, &mode); err != nil {
			return nil, fmt.Errorf("microphone: %w", err)
		}
		args.Microphone = &mode
	case ev.Slot == settingsSlot && ev.Action == "voice":
		var id string
		if err := json.Unmarshal(ev.Value, &id); err != nil {
			return nil, fmt.Errorf("voice: %w", err)
		}
		args.Voice = &id
	case ev.Slot == settingsSlot && ev.Action == "speechSpeed":
		var speed string
		if err := json.Unmarshal(ev.Value, &speed); err != nil {
			return nil, fmt.Errorf("speechSpeed: %w", err)
		}
		args.SpeechSpeed = &speed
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
	case ev.Slot == settingsSlot && ev.Action == "sendAfter":
		var after string
		if err := json.Unmarshal(ev.Value, &after); err != nil {
			return nil, fmt.Errorf("sendAfter: %w", err)
		}
		args.SendAfter = &after
	case ev.Slot == settingsSlot && ev.Action == "dictationSend":
		var on bool
		if err := json.Unmarshal(ev.Value, &on); err != nil {
			return nil, fmt.Errorf("dictationSend: %w", err)
		}
		args.DictationSend = &on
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
	if !slices.Contains(speechSpeeds, s.SpeechSpeed) {
		s.SpeechSpeed = defaultSpeed
	}
	if s.Sounds == nil {
		s.Sounds = new(true)
	}
	if s.SpeakerBarge == nil {
		s.SpeakerBarge = new(true)
	}
	if s.DictationSend == nil {
		s.DictationSend = new(true)
	}
	if _, ok := sendAfters[s.SendAfter]; !ok {
		s.SendAfter = defaultSendAfter
	}
	return s
}

func (s settings) undoWindow() time.Duration {
	if d, ok := sendAfters[s.SendAfter]; ok {
		return d
	}
	return sendAfters[defaultSendAfter]
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (v *voice) dictationSends(ctx context.Context) bool {
	var s settings
	if _, err := v.h.StorageGet(ctx, settingsKey, &s); err != nil {
		logError("load settings", err)
		return false
	}
	return *s.withDefaults().DictationSend
}

func (v *voice) loadSettings(ctx context.Context) (settings, string, error) {
	var s settings
	if _, err := v.h.StorageGet(ctx, settingsKey, &s); err != nil {
		return settings{}.withDefaults(), "", err
	}
	s = s.withDefaults()
	key, err := v.keys.Load(ctx)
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
