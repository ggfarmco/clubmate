package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	topicCardMoved    = "factory.card.moved"
	topicGateWaits    = "factory.gate.waits"
	topicCardDone     = "factory.card.done"
	topicBoardChanged = "factory.board.changed"

	publishTimeout = 5 * time.Second
)

type publisher interface {
	Publish(ctx context.Context, topic string, payload any) (pluginsdk.Event, error)
}

type CardMoved struct {
	Workspace string `json:"workspace"`
	Card      string `json:"card"`
	Number    int    `json:"number"`
	Board     string `json:"board"`
	From      string `json:"from"`
	To        string `json:"to"`
	By        string `json:"by"`
	Back      bool   `json:"back"`
}

type GateWaits struct {
	Workspace string     `json:"workspace"`
	Card      string     `json:"card"`
	Board     string     `json:"board"`
	Step      string     `json:"step"`
	Decider   string     `json:"decider"`
	Deadline  *time.Time `json:"deadline,omitempty"`
}

type CardDone struct {
	Workspace string `json:"workspace"`
	Card      string `json:"card"`
	Board     string `json:"board"`
	Commit    string `json:"commit,omitempty"`
	WontDo    bool   `json:"wontDo"`
}

type BoardChanged struct {
	Workspace string `json:"workspace"`
	Board     string `json:"board"`
	Version   int    `json:"version"`
	Live      bool   `json:"live"`
}

func (a *app) emit(ctx context.Context, topic string, payload any) {
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	if _, err := a.pub.Publish(ctx, topic, payload); err != nil {
		fmt.Fprintf(os.Stderr, "factory: publish %s: %v\n", topic, err)
	}
}
