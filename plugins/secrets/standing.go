package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	standingPrefix = "standing/"
	refusedPrefix  = "refused/"

	needsHome   = "secrets"
	needsLabel  = "Secrets"
	needsLead   = "Answer on the Mac · "
	needsText   = "It needs a grant for this job"
	needsTitle  = "%s could not use %s"
	entryTitle  = "%s needs %s"
	whyJob      = "grant of the job “%s”"
	topicCron   = "cron.ready"
	topicTrig   = "triggers.ready"
	jobsEvery   = 5 * time.Minute
	jobsFresh   = 2 * time.Second
	needsRetry  = 10 * time.Second
	grantTarget = "a grant for %s"
)

var (
	errNoJob    = errors.New("this job is gone. Pick another one")
	errPickBoth = errors.New("pick a job and a secret")

	jobKinds = map[string]string{secretsapi.JobCron: "cron job", secretsapi.JobTrigger: "trigger", secretsapi.JobGraph: "graph", secretsapi.JobNight: "night run", secretsapi.JobTest: "test run of a job"}
)

type jobSecret struct {
	Job    string `json:"job"`
	Secret string `json:"secret"`
}

type jobUse struct {
	jobSecret
	Name      string    `json:"name,omitempty"`
	Workspace string    `json:"workspace"`
	At        time.Time `json:"at"`
}

type job struct {
	Key       string
	Name      string
	Workspace string
}

type jobBook struct {
	mu     sync.Mutex
	list   []job
	resend bool
	kick   chan struct{}

	reading sync.Mutex
	read    time.Time
}

type jobRow struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Title   string `json:"title"`
	Command string `json:"command"`
	Gate    bool   `json:"gate"`
	Error   string `json:"error"`
}

type jobSource struct {
	command string
	rows    string
	job     func(jobRow, string) (job, bool)
}

func newJobBook() jobBook { return jobBook{kick: make(chan struct{}, 1), resend: true} }

func (k jobSecret) key() string { return k.Job + "/" + k.Secret }

func jobKey(name, workspace string) string {
	switch {
	case name == "" || strings.HasSuffix(name, ":"):
		return ""
	case name == secretsapi.JobNight || name == secretsapi.JobTest || strings.HasPrefix(name, secretsapi.JobGraph):
		return name + "@" + workspace
	}
	return name
}

func jobKind(key string) string {
	for prefix, word := range jobKinds {
		if strings.HasPrefix(key, prefix) {
			return word
		}
	}
	return "job"
}

func (u jobUse) allowLabel() string {
	if strings.HasPrefix(u.Job, secretsapi.JobTest) {
		return "Allow for test runs of jobs"
	}
	return "Allow for this job"
}

func (u jobUse) name() string { return cmp.Or(u.Name, "A "+jobKind(u.Job)) }

func needID(job, secret string) string {
	sum := sha256.Sum256([]byte(job + "\x00" + secret))
	return "sec_" + hex.EncodeToString(sum[:8])
}

func (u jobUse) id() string { return needID(u.Job, u.Secret) }

func (b *jobBook) wake(resend bool) {
	b.mu.Lock()
	b.resend = b.resend || resend
	b.mu.Unlock()
	select {
	case b.kick <- struct{}{}:
	default:
	}
}

func (b *jobBook) takeResend() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	resend := b.resend
	b.resend = false
	return resend
}

func (b *jobBook) all() []job {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.list)
}

func (b *jobBook) find(key string) (job, bool) {
	list := b.all()
	i := slices.IndexFunc(list, func(j job) bool { return j.Key == key })
	if i < 0 {
		return job{}, false
	}
	return list[i], true
}

func (p *plugin) jobsLoop(ctx context.Context) {
	sent := map[string]string{}
	tick := time.NewTicker(jobsEvery)
	defer tick.Stop()
	for {
		if p.jobs.takeResend() {
			for workspace := range sent {
				sent[workspace] = ""
			}
			p.readJobs(ctx, true)
		} else if p.nameless() {
			p.readJobs(ctx, false)
		}
		var again <-chan time.Time
		if !p.sendNeeds(ctx, sent) {
			again = time.After(needsRetry)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			p.readJobs(ctx, true)
		case <-again:
		case <-p.jobs.kick:
		}
	}
}

func (p *plugin) readJobs(ctx context.Context, force bool) {
	p.jobs.reading.Lock()
	defer p.jobs.reading.Unlock()
	if !force && time.Since(p.jobs.read) < jobsFresh {
		p.nameUses(ctx)
		p.redraw()
		return
	}
	spaces, err := p.h.ListWorkspaces(ctx)
	if err != nil {
		logError("read the workspaces", err)
		return
	}
	old := p.jobs.all()
	lists := make([][]job, len(spaces)*len(jobSources()))
	var wg sync.WaitGroup
	for i, space := range spaces {
		for n, source := range jobSources() {
			wg.Go(func() { lists[i*len(jobSources())+n] = p.jobsOf(ctx, source, space.ID, old) })
		}
	}
	wg.Wait()
	list := slices.Concat(lists...)
	slices.SortStableFunc(list, func(a, b job) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Key, b.Key))
	})
	p.jobs.mu.Lock()
	p.jobs.list = list
	p.jobs.mu.Unlock()
	p.jobs.read = time.Now()
	p.nameUses(ctx)
	p.redraw()
}

func jobSources() []jobSource {
	started := func(prefix string) func(jobRow, string) (job, bool) {
		return func(r jobRow, workspace string) (job, bool) {
			return job{Key: jobKey(prefix+r.ID, workspace), Name: r.Name, Workspace: workspace}, r.Command == cmdid.AgentsNew
		}
	}
	return []jobSource{
		{command: cmdid.CronList, rows: "jobs", job: started(secretsapi.JobCron)},
		{command: cmdid.TriggersList, rows: "triggers", job: started(secretsapi.JobTrigger)},
		{command: cmdid.AgentsGraphList, rows: "graphs", job: func(r jobRow, workspace string) (job, bool) {
			return job{Key: jobKey(secretsapi.JobGraph+r.Name, workspace), Name: cmp.Or(r.Title, r.Name), Workspace: workspace}, !r.Gate && r.Error == ""
		}},
	}
}

func (p *plugin) jobsOf(ctx context.Context, source jobSource, workspace string, old []job) []job {
	ctx, cancel := context.WithTimeout(ctx, agentsWait)
	defer cancel()
	var reply map[string]json.RawMessage
	var rows []jobRow
	err := p.h.RunCommand(ctx, source.command, workspace, struct{}{}, &reply)
	if err == nil {
		err = json.Unmarshal(reply[source.rows], &rows)
	}
	if err != nil {
		probe, _ := source.job(jobRow{ID: "x", Name: "x"}, workspace)
		return slices.DeleteFunc(slices.Clone(old), func(j job) bool {
			return j.Workspace != workspace || jobKind(j.Key) != jobKind(probe.Key)
		})
	}
	var out []job
	for _, r := range rows {
		if j, ok := source.job(r, workspace); ok && j.Key != "" {
			out = append(out, j)
		}
	}
	return out
}

func (p *plugin) nameless() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, u := range p.policy.refused {
		if u.Name == "" {
			return true
		}
	}
	return false
}

func (p *plugin) nameUses(ctx context.Context) {
	for _, prefix := range []string{standingPrefix, refusedPrefix} {
		for _, u := range p.jobUses(prefix) {
			if j, ok := p.jobs.find(u.Job); ok && j.Name != u.Name {
				p.renameUse(ctx, prefix, u.jobSecret, j.Name)
			}
		}
	}
}

func (p *plugin) renameUse(ctx context.Context, prefix string, k jobSecret, name string) {
	defer p.lockName(prefix + k.key())()
	p.mu.Lock()
	u, ok := p.usesLocked(prefix)[k]
	p.mu.Unlock()
	if !ok {
		return
	}
	u.Name = name
	logError("store the name of a job", p.putUse(ctx, prefix, u))
}

func (p *plugin) usesLocked(prefix string) map[jobSecret]jobUse {
	if prefix == standingPrefix {
		return p.policy.standing
	}
	return p.policy.refused
}

func (p *plugin) jobUses(prefix string) []jobUse {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []jobUse
	for _, u := range p.usesLocked(prefix) {
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b jobUse) int {
		return cmp.Or(strings.Compare(a.name(), b.name()), strings.Compare(a.Secret, b.Secret), strings.Compare(a.Job, b.Job))
	})
	return out
}

func (p *plugin) putUse(ctx context.Context, prefix string, u jobUse) error {
	if err := p.h.StorageSet(ctx, prefix+u.key(), u); err != nil {
		return err
	}
	p.mu.Lock()
	p.usesLocked(prefix)[u.jobSecret] = u
	p.mu.Unlock()
	return nil
}

func (p *plugin) dropUse(ctx context.Context, prefix string, k jobSecret) error {
	defer p.lockName(prefix + k.key())()
	if err := p.h.StorageDelete(ctx, prefix+k.key()); err != nil {
		return err
	}
	p.mu.Lock()
	delete(p.usesLocked(prefix), k)
	p.mu.Unlock()
	return nil
}

func (p *plugin) dropJobUses(ctx context.Context, secret string) {
	for _, prefix := range []string{standingPrefix, refusedPrefix} {
		for _, u := range p.jobUses(prefix) {
			if u.Secret == secret {
				logError("drop the grants of "+secret, p.dropUse(ctx, prefix, u.jobSecret))
			}
		}
	}
}

func (p *plugin) refuseJob(ctx context.Context, lin secretsapi.Lineage, secrets []Secret) {
	key := jobKey(lin.Job, lin.Workspace)
	if key == "" {
		return
	}
	known, _ := p.jobs.find(key)
	for _, s := range secrets {
		u := jobUse{jobSecret: jobSecret{Job: key, Secret: s.Name}, Name: known.Name, Workspace: lin.Workspace, At: p.now()}
		logError("store a refused job", p.noteRefused(ctx, u))
	}
	p.jobs.wake(false)
	p.redraw()
}

func (p *plugin) noteRefused(ctx context.Context, u jobUse) error {
	defer p.lockName(refusedPrefix + u.key())()
	p.mu.Lock()
	_, ok := p.policy.refused[u.jobSecret]
	p.mu.Unlock()
	if ok {
		return nil
	}
	return p.putUse(ctx, refusedPrefix, u)
}

func (p *plugin) openRefusals() []jobUse {
	return slices.DeleteFunc(p.jobUses(refusedPrefix), func(u jobUse) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		s, ok := p.secrets[u.Secret]
		_, granted := p.policy.standing[u.jobSecret]
		return !ok || s.Policy == policyAuto || granted
	})
}

func (p *plugin) allowJob(ctx context.Context, u jobUse) error {
	if _, err := p.known([]string{u.Secret}); err != nil {
		return err
	}
	u.At = p.now()
	unlock := p.lockName(standingPrefix + u.key())
	err := p.putUse(ctx, standingPrefix, u)
	unlock()
	if err != nil {
		return fmt.Errorf("store the grant: %w", err)
	}
	p.auditChange(ctx, u.Secret, []string{u.Workspace}, decisionAdded, fmt.Sprintf(grantTarget, u.name()))
	logError("drop a refused job", p.dropUse(ctx, refusedPrefix, u.jobSecret))
	p.jobs.wake(false)
	return nil
}

func (p *plugin) useByID(prefix string, ev pluginsdk.UIEvent) (jobUse, error) {
	_, id, _ := strings.Cut(ev.NodeID, "/")
	list := p.jobUses(prefix)
	i := slices.IndexFunc(list, func(u jobUse) bool { return u.id() == id })
	if i < 0 {
		return jobUse{}, errBadEvent
	}
	return list[i], nil
}

func (p *plugin) allowRefused(ctx context.Context, ev pluginsdk.UIEvent) error {
	u, err := p.useByID(refusedPrefix, ev)
	if err != nil {
		return err
	}
	return p.allowJob(ctx, u)
}

func (p *plugin) dismissRefused(ctx context.Context, ev pluginsdk.UIEvent) error {
	u, err := p.useByID(refusedPrefix, ev)
	if err != nil {
		return err
	}
	defer p.jobs.wake(false)
	return p.dropUse(ctx, refusedPrefix, u.jobSecret)
}

func (p *plugin) removeJob(ctx context.Context, ev pluginsdk.UIEvent) error {
	u, err := p.useByID(standingPrefix, ev)
	if err != nil {
		return err
	}
	if err := p.dropUse(ctx, standingPrefix, u.jobSecret); err != nil {
		return err
	}
	p.auditChange(ctx, u.Secret, []string{u.Workspace}, decisionDeleted, fmt.Sprintf(grantTarget, u.name()))
	return nil
}

func (p *plugin) openJobForm(ctx context.Context, ev pluginsdk.UIEvent) error {
	var in struct {
		Open bool `json:"open"`
	}
	if json.Unmarshal(ev.Value, &in) != nil {
		return errBadEvent
	}
	if in.Open {
		p.readJobs(ctx, false)
	}
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	p.view.jobForm, p.view.jobProblem = in.Open, ""
	return nil
}

func (p *plugin) allowFromForm(ctx context.Context, ev pluginsdk.UIEvent) error {
	var in struct {
		Job    string `json:"job"`
		Secret string `json:"secret"`
	}
	if json.Unmarshal(ev.Value, &in) != nil {
		return errBadEvent
	}
	err := p.allowPicked(ctx, in.Job, in.Secret)
	p.view.mu.Lock()
	defer p.view.mu.Unlock()
	p.view.jobForm, p.view.jobProblem = err != nil, ""
	if err != nil {
		p.view.jobProblem = sentence(err)
	}
	return nil
}

func (p *plugin) allowPicked(ctx context.Context, key, secret string) error {
	if key == "" || secret == "" {
		return errPickBoth
	}
	j, ok := p.jobs.find(key)
	if !ok {
		return errNoJob
	}
	return p.allowJob(ctx, jobUse{jobSecret: jobSecret{Job: key, Secret: secret}, Name: j.Name, Workspace: j.Workspace})
}

func (p *plugin) sendNeeds(ctx context.Context, sent map[string]string) bool {
	lists := map[string][]agentsapi.NeedEntry{}
	for workspace := range sent {
		lists[workspace] = nil
	}
	for _, u := range p.openRefusals() {
		lists[u.Workspace] = append(lists[u.Workspace], agentsapi.NeedEntry{
			ID: u.id(), Title: fmt.Sprintf(entryTitle, u.name(), u.Secret), Label: needsLabel, Text: needsLead + needsText, Since: u.At, Settings: needsHome,
		})
	}
	done := true
	for workspace, entries := range lists {
		raw, err := json.Marshal(entries)
		if err != nil || string(raw) == sent[workspace] {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, agentsWait)
		err = p.h.RunCommand(cctx, cmdid.AgentsNeedsSet, workspace, agentsapi.NeedsSet{Home: needsHome, Entries: entries}, nil)
		cancel()
		if err != nil {
			logError("show the refused jobs of "+workspace, err)
			done = false
			continue
		}
		sent[workspace] = string(raw)
	}
	return done
}
