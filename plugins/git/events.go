package main

import (
	"context"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	topicCreated  = "git.worktree.created"
	topicTeardown = "git.worktree.teardown"
	topicLanded   = "git.landed"
	publishWait   = 10 * time.Second
)

type treeEvent struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo"`
	Worktree  string `json:"worktree"`
	Branch    string `json:"branch"`
	Session   string `json:"session,omitempty"`
}

type landedEvent struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo"`
	Branch    string `json:"branch"`
	Into      string `json:"into"`
	Commit    string `json:"commit"`
	Session   string `json:"session,omitempty"`
	Subject   string `json:"subject,omitempty"`
	Default   bool   `json:"default,omitempty"`
}

func publish(ctx context.Context, h *pluginsdk.Host, topic string, payload any) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishWait)
	defer cancel()
	_, err := h.Publish(ctx, topic, payload)
	logError("publish "+topic, err)
}
