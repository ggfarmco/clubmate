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
	routeSettings    = "voice.settings"
	actionKey        = "scribeKey"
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

	voiceInputHint = "Hold ⌥Space or click the mic in the status bar to talk."
	dictateHint    = "In a text field, hold ⌥Space or click the mic in the status bar to dictate."
	onlyHint       = "Turns off voice mode and the voice assistant on this Mac, even when you use it from an iPhone or iPad."
	keyHint        = "With Scribe, audio and your dictionary's words go to ElevenLabs. With its voices, the text of spoken answers goes there too. The key needs access to Speech to Text, Text to Speech and to read voices."
	dictateKeyHint = "With Scribe, audio and your dictionary's words go to ElevenLabs. The key needs Speech to Text access."
	originalWords  = "Your original words will be inserted."
	rolesTitle     = "Agent roles"
	rolesPage      = "agents.settings"
)

var (
	errVoiceOff      = errors.New("voice is off; turn it on in Settings › Voice")
	errDictationOnly = errors.New("Dictation only is on; turn it off in Settings › Voice on your Mac")
	errVoiceNoKey    = errors.New("an ElevenLabs voice needs a key; add it in Settings › Voice")
	errScribeNoKey   = errors.New("ElevenLabs Scribe needs a key; add it in Settings › Voice")
	errKeyUserOnly   = errors.New("only the user sets the ElevenLabs key")

	settingNames = []string{"enabled", "dictationOnly", "microphone", "voice", "speechSpeed", "dictationSend", "endOfPhrase", "sendAfter", "workSpeech", "speakerBarge", "sounds", "model", actionKey, "keepTurnAudio"}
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
	DictationOnly  bool   `json:"dictationOnly"`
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
	DictationOnly *bool   `json:"dictationOnly"`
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
	return settingsResult{settings: s, Models: models, ScribeKey: state, Privacy: s.privacy(m)}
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
	if args.Voice != nil {
		s.Voice, s.VoiceName = *args.Voice, v.elevenName(*args.Voice)
	}
	args.apply(&s)
	if err := v.h.StorageSet(ctx, settingsKey, s); err != nil {
		return settingsResult{}, err
	}
	return v.use(ctx, s, key), nil
}

// apply sets the values that need no more than the argument.
func (args settingsArgs) apply(s *settings) {
	if args.Model != nil {
		s.Model = *args.Model
	}
	if args.Enabled != nil {
		s.Enabled = *args.Enabled
	}
	if args.DictationOnly != nil {
		s.DictationOnly = *args.DictationOnly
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
}

func (v *voice) use(ctx context.Context, s settings, key string) settingsResult {
	v.apply(s, key)
	if sw, ok := v.voiceSpeaker().(*voiceSwitch); ok {
		sw.choose(s.speech(key))
	}
	v.conversationSettingsChanged(s)
	if s.talks() != nil {
		v.convLife.Lock()
		v.conversationOff()
		v.convLife.Unlock()
	}
	if s.DictationOnly {
		v.cancelTalk()
	}
	logError("draw the settings", v.showSettings(ctx, s, key))
	res := result(s, key)
	_, err := v.h.Publish(ctx, settingsTopic, res)
	logError("publish "+settingsTopic, err)
	return res
}

type settingsPage struct {
	settings settings
	hasKey   bool
	mics     []microphone
	cleanup  string
}

func (v *voice) showSettings(ctx context.Context, s settings, key string) error {
	if key != "" {
		v.refreshVoices(key)
	}
	v.page.Store(&settingsPage{settings: s, hasKey: key != "", mics: v.loadMicrophones(ctx), cleanup: cleanupHint(v.cleanerNow())})
	return v.h.Invalidate(ctx, "", routeSettings, nil)
}

func (v *voice) reloadSettings(ctx context.Context) error {
	v.settingsMu.Lock()
	defer v.settingsMu.Unlock()
	s, key, err := v.loadSettings(ctx)
	if err != nil {
		return err
	}
	return v.showSettings(ctx, s, key)
}

func (v *voice) settingsScreen(ctx context.Context, _ pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if v.page.Load() == nil {
		if err := v.reloadSettings(ctx); err != nil {
			return sdui.Screen{}, err
		}
	}
	return sdui.Screen{Tree: v.settingsTree(*v.page.Load()), Meta: sdui.ScreenMeta{Title: "Voice"}}, nil
}

func (v *voice) settingsTree(page settingsPage) sdui.Node {
	s := page.settings
	placeholder := "Paste an ElevenLabs key"
	if page.hasKey {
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
	send := sdui.SettingRow("Send dictation at once", s.dictationHint(), changes(sdui.Toggle("dictationSend", *s.DictationSend)))
	model := sdui.SettingRow("Model", chosen.Detail, changes(sdui.Select("model", options, s.Model)))
	privacy := sdui.WithID(sdui.SettingRow("Privacy", s.privacy(chosen), sdui.Spacer()), "privacy")
	only := sdui.SettingRow("Dictation only", onlyHint, changes(sdui.Toggle("dictationOnly", s.DictationOnly)))
	if s.DictationOnly {
		return sdui.VStack(
			sdui.SettingsMain(
				sdui.SettingRow("Voice input", dictateHint, changes(sdui.Toggle("enabled", s.Enabled))),
				only,
				sdui.SettingRow("Dictation cleanup", page.cleanup, rolesLink()),
				microphoneRow(page.mics, s),
			),
			sdui.SettingsGroup("send", "When to send", s.sendSummary(), send),
			sdui.SettingsGroup("recognition", "Recognition and privacy", s.recognitionSummary(chosen),
				model,
				sdui.SettingRow("ElevenLabs key", dictateKeyHint, keyField(placeholder)),
				privacy,
			),
		)
	}
	return sdui.VStack(
		sdui.SettingsMain(
			sdui.SettingRow("Voice input", voiceInputHint, changes(sdui.Toggle("enabled", s.Enabled))),
			only,
			sdui.SettingRow("Dictation cleanup", page.cleanup, rolesLink()),
			microphoneRow(page.mics, s),
			sdui.SettingRow("Agent's voice", s.voiceHint(), changes(sdui.Select("voice", v.voiceOptions(s, page.hasKey), s.Voice))),
			sdui.SettingRow("Speech speed", "", changes(sdui.WithSegmented(sdui.Select("speechSpeed", []sdui.Option{{Value: "1", Label: "1×"}, {Value: "1.25", Label: "1.25×"}, {Value: "1.5", Label: "1.5×"}}, s.SpeechSpeed)))),
		),
		sdui.SettingsGroup("send", "When to send", s.sendSummary(),
			send,
			sdui.SettingRow("End of phrase", s.phraseHint(), changes(sdui.WithSegmented(sdui.Select("endOfPhrase", []sdui.Option{{Value: endOfPhraseAuto, Label: "Automatic"}, {Value: endOfPhraseKey, Label: "⌥Space only"}}, s.EndOfPhrase)))),
			sdui.SettingRowUnder("Send after", changes(sdui.WithSegmented(sdui.Select("sendAfter", []sdui.Option{{Value: "0.5", Label: "0.5 s"}, {Value: "1", Label: "1 s"}, {Value: "1.5", Label: "1.5 s"}}, s.SendAfter))), s.pauseExample()...),
		),
		sdui.SettingsGroup("work", "While the agent works", s.workSummary(),
			sdui.WithKeywords(sdui.SettingRow("Spoken updates", "A short line about what the agent is about to do.", changes(sdui.Select("workSpeech", []sdui.Option{{Value: workSpeechSays, Label: "Says what it does"}, {Value: workSpeechSounds, Label: "Sounds only"}}, s.WorkSpeech))), "While the agent works"),
			sdui.SettingRow("Interrupt by voice on speakers", "Turn it off if the agent interrupts itself. ⌥Space always interrupts.", changes(sdui.Toggle("speakerBarge", *s.SpeakerBarge))),
			sdui.SettingRow("Voice mode sounds", "Soft sounds: prompt sent, reply ready, asleep, error.", changes(sdui.Toggle("sounds", *s.Sounds))),
		),
		sdui.SettingsGroup("recognition", "Recognition and privacy", s.recognitionSummary(chosen),
			model,
			sdui.SettingRow("ElevenLabs key", keyHint, keyField(placeholder)),
			sdui.SettingRow("Keep turn recordings", "To tune the end of phrase. Nothing leaves this Mac.", changes(sdui.Toggle("keepTurnAudio", s.KeepTurnAudio))),
			privacy,
		),
	)
}

func rolesLink() sdui.Node {
	b := sdui.WithVariant(sdui.Button("roles", rolesTitle, ""), sdui.VariantSecondary)
	b.On = map[string]sdui.Action{sdui.OnTap: sdui.Push(rolesPage, nil, nil)}
	return b
}

func (s settings) privacy(m model) string {
	open, goes := "while voice is awake", "audio stays on this Mac"
	if s.DictationOnly {
		open = "only while you dictate"
	}
	if m.engine == engineScribe {
		goes = "your speech goes to ElevenLabs"
	}
	return "The microphone is open " + open + ". With " + m.Title + ", " + goes + "."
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
	if s.DictationOnly {
		return dictation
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
	if s.DictationOnly {
		return m.Title
	}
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

func (v *voice) voiceOptions(s settings, hasKey bool) []sdui.Option {
	options := []sdui.Option{{Value: "", Label: "Local voice"}}
	if !hasKey {
		return options
	}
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
		v.elevenMu.Lock()
		if v.elevenKey == key {
			v.elevenList = list
		}
		v.elevenMu.Unlock()
		logError("draw the settings", v.reloadSettings(v.ctx))
	}()
}

func (v *voice) addRoutes(h *pluginsdk.Host) {
	h.Route(routeSettings, v.settingsScreen)
	for _, name := range settingNames {
		h.On(routeSettings, name, v.press)
	}
}

func (v *voice) press(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	var args settingsArgs
	if ev.Action == actionKey {
		if err := json.Unmarshal(ev.Value, &args.ScribeKey); err != nil || args.ScribeKey == nil {
			return sdui.Result{}, fmt.Errorf("%s: want the text of the field", ev.Action)
		}
		_, err := v.setSettings(ctx, args, !ev.IsOwnerHere())
		return sdui.Result{}, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(ev.Value, &fields); err != nil || len(fields) != 1 || fields[ev.Action] == nil {
		return sdui.Result{}, fmt.Errorf("%s: want one value of that name", ev.Action)
	}
	if err := json.Unmarshal(ev.Value, &args); err != nil {
		return sdui.Result{}, fmt.Errorf("%s: the value has another type", ev.Action)
	}
	_, err := v.setSettings(ctx, args, !ev.IsOwnerHere())
	return sdui.Result{}, err
}

func changes(n sdui.Node) sdui.Node {
	n.On = map[string]sdui.Action{sdui.OnChange: {Do: sdui.DoEvent, Action: n.ID, Value: map[string]any{n.ID: sdui.X("field('" + n.ID + "')")}}}
	return n
}

// keyField names no value: no expression may read a secure field, so the client sends its text as the value.
func keyField(placeholder string) sdui.Node {
	n := sdui.WithSecure(sdui.TextField(actionKey, "", placeholder))
	n.On = map[string]sdui.Action{sdui.OnChange: {Do: sdui.DoEvent, Action: actionKey, Secret: true}}
	return n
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

// talks says why voice mode and the assistant may not start; nil: they may.
func (s settings) talks() error {
	switch {
	case !s.Enabled:
		return errVoiceOff
	case s.DictationOnly:
		return errDictationOnly
	}
	return nil
}

func (v *voice) dictationSends(ctx context.Context) bool {
	s, err := v.stored(ctx)
	if err != nil {
		logError("load settings", err)
		return false
	}
	return *s.DictationSend
}

// stored reads the settings without the key, so it never waits for the Keychain.
func (v *voice) stored(ctx context.Context) (settings, error) {
	var s settings
	_, err := v.h.StorageGet(ctx, settingsKey, &s)
	return s.withDefaults(), err
}

func (v *voice) loadSettings(ctx context.Context) (settings, string, error) {
	s, err := v.stored(ctx)
	if err != nil {
		return settings{}.withDefaults(), "", err
	}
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
			v.rec = newScribeRecognizer(v.ctx, v.scribeURL, m.repo, key, v.keyterms)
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
