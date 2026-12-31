package main

import (
	"context"
	"fmt"
	"time"

	"clubmate/pkg/cmdid"
)

const (
	roleVoice     = "voice"
	roleDictation = "dictation"
	roleSpoken    = "spoken"

	warmTimeout  = 30 * time.Second
	rolesTimeout = 10 * time.Second
	// The agents plugin ends an unused process after 5 min, so the voice mode asks again within that time.
	keepReadyEvery = time.Minute
)

var (
	replyWriting    = writing{role: roleSpoken, system: speechPrompt, tag: "reply"}
	progressWriting = writing{role: roleSpoken, system: progressPrompt, tag: "message"}
	ackWriting      = writing{role: roleSpoken, system: ackPrompt, tag: "request"}
)

// writing is one kind of short text that an agent writes: the role that picks the agent, the instructions, and the tag around what somebody said.
type writing struct {
	role   string
	system string
	tag    string
}

func (w writing) input(text string) string { return "<" + w.tag + ">" + text + "</" + w.tag + ">" }

type writer interface {
	// Warm starts what the next Write of the same kind needs.
	Warm(ctx context.Context, w writing) error
	Write(ctx context.Context, w writing, text string) (string, error)
}

// agentWriter asks the agents plugin, which knows the agent of each role.
type agentWriter struct {
	v *voice
}

type textArgs struct {
	Role       string `json:"role"`
	System     string `json:"system"`
	Input      string `json:"input,omitempty"`
	DeadlineMs int64  `json:"deadlineMs,omitempty"`
}

func (a agentWriter) Warm(ctx context.Context, w writing) error {
	return a.v.h.RunCommand(ctx, cmdid.AgentsTextWarm, "", textArgs{Role: w.role, System: w.system}, nil)
}

func (a agentWriter) Write(ctx context.Context, w writing, text string) (string, error) {
	args := textArgs{Role: w.role, System: w.system, Input: w.input(text)}
	if at, ok := ctx.Deadline(); ok {
		args.DeadlineMs = max(time.Until(at).Milliseconds(), 1)
	}
	var reply struct {
		Text string `json:"text"`
	}
	err := a.v.h.RunCommand(ctx, cmdid.AgentsText, "", args, &reply)
	return reply.Text, err
}

// draft is a dictation's cleanup. Its agent gets ready while the user still talks.
type draft struct {
	writer writer
	kind   writing
	ready  chan struct{}
}

func (v *voice) draft(w writing) *draft {
	d := &draft{writer: v.texts, kind: w, ready: make(chan struct{})}
	go func() {
		defer close(d.ready)
		v.warm(w)
	}()
	return d
}

// write waits for an agent that still starts: a second start next to it would take longer.
func (d *draft) write(ctx context.Context, text string) (string, error) {
	select {
	case <-d.ready:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return d.writer.Write(ctx, d.kind, text)
}

// tidy gives what was heard back when the agent fails, is late or does something else than the cleanup.
func (d *draft) tidy(ctx context.Context, heard string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cleanTimeout)
	defer cancel()
	text, err := d.write(ctx, heard)
	if err == nil && !plausible(heard, text) {
		err = errCleanRejected
	}
	if err != nil {
		return heard, err
	}
	return text, nil
}

func (v *voice) warm(w writing) {
	ctx, cancel := context.WithTimeout(v.ctx, warmTimeout)
	defer cancel()
	logError("get the agent for "+w.role+" ready", v.texts.Warm(ctx, w))
}

// write makes a text that the voice mode speaks, and gets the agent ready for the next one.
func (v *voice) write(ctx context.Context, w writing, text string) (string, error) {
	out, err := v.texts.Write(ctx, w, text)
	v.keepReady(w)
	return out, err
}

// keepReady does nothing while the mode is off, asleep or silent, so that no agent starts for nobody.
func (v *voice) keepReady(kinds ...writing) {
	c := v.conv
	c.mu.Lock()
	idle := c.rec.Session == "" || c.silent() || c.state.Phase == convAsleep && !c.state.Working
	c.mu.Unlock()
	if idle {
		return
	}
	for _, w := range kinds {
		go v.warm(w)
	}
}

func (v *voice) keepSpokenReady() { v.keepReady(replyWriting, progressWriting, ackWriting) }

// roleNow is who does a role now, as agents.roles says it.
type roleNow struct {
	Agent  string `json:"agent"`
	Label  string `json:"label"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
	// Why is why the agent can't do the role at all. Unready is what it lacks at the moment, after its name.
	Why     string `json:"why"`
	Unready string `json:"unready"`
}

func (v *voice) roleOf(ctx context.Context, role string) (roleNow, error) {
	ctx, cancel := context.WithTimeout(ctx, rolesTimeout)
	defer cancel()
	var reply struct {
		Roles []struct {
			Role string  `json:"role"`
			Now  roleNow `json:"now"`
		} `json:"roles"`
	}
	if err := v.h.RunCommand(ctx, cmdid.AgentsRoles, "", nil, &reply); err != nil {
		return roleNow{}, fmt.Errorf("read the agent roles: %w", err)
	}
	for _, r := range reply.Roles {
		if r.Role == role {
			return r.Now, nil
		}
	}
	return roleNow{}, fmt.Errorf("no agent has the role %s", role)
}

func cleanupHint(now roleNow) string {
	switch {
	case now.Label == "":
		return "No agent edits the text now. " + originalWords
	case now.Why != "":
		return now.Why + ". " + originalWords
	case now.Unready != "":
		return now.Label + " " + now.Unready + ". " + originalWords
	}
	return fmt.Sprintf("%s edits the text. If it takes over %d s, Clubmate inserts the original words.", now.Label, cleanTimeout/time.Second)
}

// rolesMoved draws the settings again when another agent cleans the dictation or the agent got ready.
func (v *voice) rolesMoved() {
	v.roleReads.Go("", func() {
		now, err := v.roleOf(v.ctx, roleDictation)
		if err != nil {
			logError("read who cleans the dictation", err)
			return
		}
		if was := v.cleaner.Swap(&now); was != nil && *was == now {
			return
		}
		logError("draw the settings", v.reloadSettings(v.ctx))
	})
}

// cleanerNow is empty until the agents plugin has told it.
func (v *voice) cleanerNow() roleNow {
	if now := v.cleaner.Load(); now != nil {
		return *now
	}
	return roleNow{}
}
