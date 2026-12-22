package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	viaCore = "core"

	pluginSource = "plugin:"
)

var (
	errUserOnly = errors.New("only the user may run this command")
	errNotReady = errors.New("the secrets plugin is still starting, try again")
	errBadArgs  = errors.New("the arguments are not valid")
)

type host interface {
	Call(ctx context.Context, method string, params, result any) error
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageList(ctx context.Context, prefix string) ([]string, error)
	Publish(ctx context.Context, topic string, payload any) (pluginsdk.Event, error)
	Subscribe(ctx context.Context, pattern string, after int64) (string, error)
	Render(ctx context.Context, workspaceID, slot string, n sdui.Node) (int64, error)
	ListWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error)
	RegisterAgentProcess(ctx context.Context, workspaceID string, pid int, label string) (pluginsdk.ProcessRoot, error)
	SetAgentProcessSessions(ctx context.Context, pid int, sessions []string) error
}

type handler func(ctx context.Context, cmd pluginsdk.CommandRun) (any, error)

type plugin struct {
	h      host
	values valueStore
	keys   valueStore
	now    func() time.Time
	ready  chan struct{}

	bg   context.Context
	stop context.CancelFunc

	masks     maskCache
	proxy     proxyServer
	transport *http.Transport
	coins     func(ctx context.Context, network string) (coinBook, error)
	askWait   time.Duration
	cli       string
	environ   func() []string
	auditDir  string
	reportDir string
	leakMu    sync.Mutex
	auditMu   sync.Mutex
	auditSeq  atomic.Int64
	digests   auditDigests

	mu       sync.Mutex
	secrets  map[string]Secret
	profiles map[string]Profile
	names    map[string]*sync.Mutex
	live     liveCallers
	policy   policyState
	jobs     jobBook
	hooks    hookBook
	key      []byte

	voice      voiceKey
	requests   requests
	view       viewState
	trail      trailState
	identities func(ctx context.Context) ([]sdui.Option, error)
}

func main() {
	p := newPlugin(newValueStore(), pluginsdk.StateDir())
	p.keys = newKeyStore(p.values)
	pluginsdk.Main(pluginsdk.Plugin{
		Init: func(ctx context.Context, h *pluginsdk.Host) error { return p.start(ctx, h) },
		Command: func(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
			return p.command(ctx, cmd)
		},
		UIEvent: func(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
			return p.uiEvent(ctx, ev)
		},
		BusEvent: func(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) { p.busEvent(ctx, ev) },
		Shutdown: func(context.Context, *pluginsdk.Host) { p.stop() },
	})
}

func newPlugin(values valueStore, dir string) *plugin {
	bg, stop := context.WithCancel(context.Background())
	p := &plugin{
		values:    values,
		keys:      values,
		now:       time.Now,
		ready:     make(chan struct{}),
		bg:        bg,
		stop:      stop,
		askWait:   askWait,
		transport: newTransport(),
		masks:     newMaskCache(),
		digests:   auditDigests{days: map[string]dayDigest{}},
		cli:       bundledCLI(),
		environ:   os.Environ,
		auditDir:  filepath.Join(dir, "audit"),
		reportDir: filepath.Join(filepath.Dir(filepath.Dir(dir)), "diagnostics"),
		secrets:   map[string]Secret{},
		profiles:  map[string]Profile{},
		names:     map[string]*sync.Mutex{},
		live:      newLiveCallers(),
		policy:    newPolicyState(),
		jobs:      newJobBook(),
		hooks:     newHookBook(),

		voice:      newVoiceKey(),
		view:       newViewState(),
		trail:      newTrailState(),
		identities: macIdentities,
	}
	p.coins = p.readCoins
	return p
}

func (p *plugin) start(ctx context.Context, h host) error {
	p.h = h
	if err := p.loadSecrets(ctx); err != nil {
		return err
	}
	if err := p.loadProfiles(ctx); err != nil {
		return err
	}
	if err := p.loadCallers(ctx); err != nil {
		return err
	}
	if err := p.loadPolicy(ctx); err != nil {
		return err
	}
	if err := p.loadHooks(ctx); err != nil {
		return err
	}
	logError("start the proxy", p.startProxy(ctx))
	open := p.openAsks()
	close(p.ready)
	ready, err := h.Publish(ctx, secretsapi.TopicReady, nil)
	if err != nil {
		return err
	}
	for _, topic := range []string{agentsapi.TopicChanged, agentsapi.TopicReady, topicTerminals, topicGitReady, secretsapi.TopicAnswer, topicSuccessor, topicCron, topicTrig, contract.TopicWorkspaceCreated, contract.TopicWorkspaceUpdated} {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	p.publishChanged(ctx)
	go p.observeLoop(p.bg)
	go p.sweepAll(p.bg)
	go p.migrateAtStart(p.bg)
	go p.pruneLoop(p.bg)
	go p.refreshCallers(p.bg, p.readSessions, p.readTerminals)
	go p.dropEndedTests(p.bg)
	go p.checkPolicy(p.bg, open)
	go p.sweepRuns(p.bg)
	go p.renderLoop(p.bg)
	go p.trailLoop(p.bg)
	go p.jobsLoop(p.bg)
	return nil
}

func (p *plugin) busEvent(_ context.Context, ev pluginsdk.Event) {
	if ev.Topic == contract.TopicWorkspaceCreated || ev.Topic == contract.TopicWorkspaceUpdated {
		p.redrawTrails()
		return
	}
	if owner, _, _ := strings.Cut(ev.Topic, "."); ev.Source != pluginSource+owner {
		return
	}
	switch ev.Topic {
	case agentsapi.TopicReady:
		go p.refreshCallers(p.bg, p.readSessions)
		go p.checkPolicy(p.bg, p.openAsks())
		p.jobs.wake(true)
	case topicCron, topicTrig:
		p.jobs.wake(true)
	case secretsapi.TopicAnswer:
		var ans secretsapi.Answer
		if json.Unmarshal(ev.Payload, &ans) == nil {
			go p.answered(p.bg, ans)
		}
	case topicSuccessor:
		var next successorEvent
		if json.Unmarshal(ev.Payload, &next) == nil && next.Old != "" && next.New != "" {
			go p.moveGrants(p.bg, next.Old, next.New)
		}
	case agentsapi.TopicChanged:
		var ch agentsapi.Changed
		if json.Unmarshal(ev.Payload, &ch) == nil {
			if p.sessionChanged(ch) {
				go p.endSessions(p.bg, ch.Workspace, []string{ch.Session})
			}
		}
	case topicTerminals:
		var t terminalsEvent
		if json.Unmarshal(ev.Payload, &t) == nil {
			p.terminalsChanged(t)
		}
	case topicGitReady:
		go p.dropEndedTests(p.bg)
	}
}

func (p *plugin) handlers() map[string]handler {
	return map[string]handler{
		cmdid.SecretsList:        p.listCmd,
		cmdid.SecretsSet:         p.setByUserOrVoice,
		cmdid.SecretsDelete:      p.deleteByUserOrVoice,
		cmdid.SecretsAudit:       p.auditCmd,
		cmdid.SecretsCallerToken: p.tokenCmd,
		cmdid.SecretsCallerEnd:   p.endCmd,
		cmdid.SecretsAuditExport: userOnly(p.exportCmd),
		cmdid.SecretsExportKey:   userOnly(p.exportKeyCmd),
		cmdid.SecretsEnvNames:    p.envNamesCmd,
		cmdid.SecretsFetch:       p.fetchCmd,
		cmdid.SecretsImportEnv:   userOnly(p.importEnvCmd),
		cmdid.SecretsLeakSeen:    p.leakSeenCmd,
		cmdid.SecretsMaskFile:    p.maskFileCmd,
		cmdid.SecretsMaskText:    p.maskTextCmd,
		cmdid.SecretsMaskValues:  p.maskValuesCmd,
		cmdid.SecretsRequest:     p.requestCmd,
		cmdid.SecretsRequestOpen: p.requestOpenCmd,
		cmdid.SecretsRun:         p.runCmd,
		cmdid.SecretsRunBegin:    p.beginCmd,
		cmdid.SecretsRunDotenv:   p.runDotenvCmd,
		cmdid.SecretsRunEnd:      p.runEndCmd,
		cmdid.SecretsSign:        p.signCmd,
	}
}

func (p *plugin) command(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	select {
	case <-p.ready:
	case <-ctx.Done():
		return nil, errNotReady
	}
	fn, ok := p.handlers()[cmd.ID]
	if !ok {
		return nil, fmt.Errorf("unknown command %q", cmd.ID)
	}
	return fn(ctx, cmd)
}

func (p *plugin) publishChanged(ctx context.Context) {
	_, err := p.h.Publish(ctx, secretsapi.TopicChanged, secretsapi.Changed{Values: p.maskedCount()})
	logError("publish "+secretsapi.TopicChanged, err)
	p.jobs.wake(false)
	p.redraw()
}

func (p *plugin) maskedCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, s := range p.secrets {
		if s.masked() {
			n++
		}
	}
	return n
}

func userOnly(fn handler) handler {
	return func(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
		if !isUser(cmd) {
			return nil, errUserOnly
		}
		return fn(ctx, cmd)
	}
}

func isUser(cmd pluginsdk.CommandRun) bool {
	return slices.Contains([]string{"", viaCore}, cmd.Via) && cmd.Caller == "" && !cmd.Agent
}

func decode(raw json.RawMessage, out any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if json.Unmarshal(raw, out) != nil {
		return errBadArgs
	}
	return nil
}

func logError(what string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "secrets: %s: %v\n", what, err)
	}
}
