package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/keychain"
	"clubmate/plugins/internal/secretsapi"
)

const (
	changedTopic = "voice.changed"
	logTime      = "2006-01-02T15:04:05.000Z07:00"
)

type host interface {
	Call(ctx context.Context, method string, params, result any) error
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
	Publish(ctx context.Context, topic string, payload any) (pluginsdk.Event, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	Invalidate(ctx context.Context, workspaceID, route string, params sdui.Params) error
}

type voice struct {
	h          host
	asr        func(model) func() (*exec.Cmd, error)
	cleaner    func(dictionary) cleaner
	recMu      sync.Mutex
	rec        recognizer
	applied    *appliedSettings
	claude     claudeState
	keys       keychain.Store
	scribeURL  string
	elevenURL  string
	elevenMu   sync.Mutex
	elevenKey  string
	elevenList []elevenVoice
	settingsMu sync.Mutex
	page       atomic.Pointer[settingsPage]
	ctx        context.Context
	now        func() time.Time
	after      func(time.Duration, func()) stopper
	mu         sync.Mutex
	sessionMu  sync.Mutex
	utterances map[string]*utterance
	conv       *convState
	spkOnce    sync.Once
	spk        speaker
	summarizer func() cleaner
	progressor func() cleaner
	acker      func() cleaner
	trnOnce    sync.Once
	trn        turnEngine
	convLife   sync.Mutex
	turnLogDir string
}

type changedEvent struct {
	Workspace string `json:"workspace"`
	Utterance string `json:"utterance"`
	Rev       int    `json:"rev"`
}

func main() {
	v := newVoice()
	pluginsdk.Main(pluginsdk.Plugin{Init: v.init, Command: v.command, BusEvent: v.busEvent, Shutdown: v.shutdown})
}

func scribeEndpoint() string {
	if os.Getenv(testModeEnv) == "1" {
		return cmp.Or(os.Getenv(scribeURLEnv), scribeURL)
	}
	return scribeURL
}

func newVoice() *voice {
	v := &voice{keys: newKeyStore(), scribeURL: scribeEndpoint(), elevenURL: elevenEndpoint(), asr: asrCommand, rec: offRecognizer{}, now: time.Now, after: afterFunc, utterances: map[string]*utterance{}, conv: &convState{state: ConversationState{Phase: convOff}, turns: make(chan agentsapi.Turn, 64), progress: make(chan agentsapi.Progress, 64)}}
	v.cleaner = func(d dictionary) cleaner { return startStreamCleaner(v.ctx, &v.claude.finder, cleanPrompt(d), "") }
	v.summarizer = func() cleaner { return startStreamCleaner(v.ctx, &v.claude.finder, speechPrompt, "reply") }
	v.progressor = func() cleaner { return startStreamCleaner(v.ctx, &v.claude.finder, progressPrompt, "message") }
	v.acker = func() cleaner { return startStreamCleaner(v.ctx, &v.claude.finder, ackPrompt, "request") }
	return v
}

func (v *voice) init(ctx context.Context, h *pluginsdk.Host) error {
	v.h = h
	v.ctx = ctx
	v.addRoutes(h)
	v.shareKeys()
	s, key, err := v.loadSettings(ctx)
	logError("load settings", err)
	v.apply(s, key)
	v.conversationInit(ctx)
	logError("draw the settings", v.showSettings(ctx, s, key))
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	if _, err = h.Subscribe(ctx, agentsapi.TopicTurn, ready.Seq); err != nil {
		return err
	}
	if _, err = h.Subscribe(ctx, agentsapi.TopicProgress, ready.Seq); err != nil {
		return err
	}
	if _, err = h.Subscribe(ctx, secretsapi.TopicChanged, ready.Seq); err != nil {
		return err
	}
	if _, err = h.Subscribe(ctx, agentsapi.TopicSetup+","+agentsapi.TopicReady, ready.Seq); err != nil {
		return err
	}
	v.claudeMoved()
	return nil
}

func (v *voice) busEvent(_ context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	switch ev.Topic {
	case agentsapi.TopicTurn:
		v.conversationEvent(ev.Payload)
	case agentsapi.TopicProgress:
		v.progressEvent(ev.Payload)
	case agentsapi.TopicSetup, agentsapi.TopicReady:
		v.claudeMoved()
	case secretsapi.TopicChanged:
		if !secretsapi.ForHooks(ev.Payload) {
			go v.secretsChanged()
		}
	}
}

func (v *voice) voiceSpeaker() speaker {
	v.spkOnce.Do(func() {
		if v.spk == nil {
			s, key, err := v.loadSettings(v.ctx)
			logError("load settings", err)
			v.spk = newVoiceSwitch(v.ctx, newProcSpeaker(ttsCommand, v.enginesChanged), v.elevenURL, s.speech(key))
		}
	})
	return v.spk
}

func (v *voice) shutdown(context.Context, *pluginsdk.Host) {
	if p, ok := v.recognizer().(stoppable); ok {
		p.stop()
	}
	v.voiceSpeaker().stop()
	v.turns().stop()
}

func (v *voice) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	switch cmd.ID {
	case "voice.start":
		var args startArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		args.phone = cmd.Via == pluginsdk.ViaRemote
		return v.start(ctx, cmd.WorkspaceID, args)
	case "voice.audio":
		var args audioArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return v.audio(cmd.WorkspaceID, args)
	case "voice.end":
		var args endArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return v.end(ctx, cmd.WorkspaceID, args)
	case "voice.cancel":
		var args utteranceArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, v.cancel(cmd.WorkspaceID, args.Utterance)
	case "voice.state":
		var args utteranceArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return v.state(cmd.WorkspaceID, args.Utterance)
	case "voice.confirm":
		var args confirmArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, v.confirmed(cmd.WorkspaceID, args)
	case "voice.plan", "voice.answer", "voice.run", "voice.done":
		return v.agentCommand(ctx, cmd)
	case "voice.conversation":
		return v.conversation(), nil
	case "voice.conversation-set":
		var args conversationSetArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		args.phone = cmd.Via == pluginsdk.ViaRemote
		return v.setConversation(ctx, args, cmd.Agent)
	case "voice.conversation-active":
		var args activeArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return v.setActive(args, cmd.Agent)
	case "voice.conversation-route":
		var args routeArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		args.phone = cmd.Via == pluginsdk.ViaRemote
		return v.setRoute(args, cmd.Agent)
	case "voice.conversation-mic":
		var args micArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		args.phone = cmd.Via == pluginsdk.ViaRemote
		return v.setMicBusy(args, cmd.Agent)
	case "voice.conversation-quiet":
		var args quietArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		args.phone = cmd.Via == pluginsdk.ViaRemote
		return v.setQuietArgs(args, cmd.Agent)
	case "voice.microphones":
		var args microphonesArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, v.setMicrophones(ctx, args, cmd.Agent)
	case "voice.speech":
		var args speechArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		args.phone = cmd.Via == pluginsdk.ViaRemote
		return v.speechAudio(ctx, args)
	case "voice.spoken":
		var args spokenArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		args.phone = cmd.Via == pluginsdk.ViaRemote
		return nil, v.spoken(args)
	case "voice.dictionary":
		return v.dictionary(ctx)
	case "voice.settings":
		return v.settings(ctx)
	case "voice.settings-set":
		var args settingsArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return v.setSettings(ctx, args, cmd.Agent)
	case "voice.dictionary-set":
		var args dictionary
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return v.setDictionary(ctx, args)
	}
	return nil, fmt.Errorf("unknown command %q", cmd.ID)
}

func (v *voice) publish(workspace, utterance string, rev int) {
	_, err := v.h.Publish(v.ctx, changedTopic, changedEvent{Workspace: workspace, Utterance: utterance, Rev: rev})
	logError("publish "+changedTopic, err)
}

func afterFunc(d time.Duration, f func()) stopper {
	return time.AfterFunc(d, f)
}

func logError(what string, err error) {
	if err != nil {
		logf("%s: %v", what, err)
	}
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "%s voice: "+format+"\n", append([]any{time.Now().Format(logTime)}, args...)...)
}
