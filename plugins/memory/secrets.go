package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const (
	valuesUnknown = -1
	maskTimeout   = 8 * time.Second
)

var errNoMask = errors.New("the secrets plugin did not check the text for stored values, try again")

func (a *app) busEvent(_ context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	var ch secretsapi.Changed
	if ev.Topic == secretsapi.TopicChanged && json.Unmarshal(ev.Payload, &ch) == nil {
		a.secretValues.Store(int64(ch.Values))
	}
}

func (a *app) countSecrets(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, maskTimeout)
	defer cancel()
	var out secretsapi.MaskText
	err := a.h.RunCommand(ctx, cmdid.SecretsMaskText, "", secretsapi.MaskText{}, &out)
	switch {
	case err == nil:
		a.secretValues.CompareAndSwap(valuesUnknown, int64(out.Values))
	case !secretsapi.Down(err):
		logError("count the stored secrets", err)
	}
}

func (a *app) maskTexts(ctx context.Context, texts ...*string) error {
	if a.secretValues.Load() == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, maskTimeout)
	defer cancel()
	masked := make([]string, len(texts))
	for i, text := range texts {
		if *text == "" {
			continue
		}
		var out secretsapi.MaskText
		err := a.h.RunCommand(ctx, cmdid.SecretsMaskText, "", secretsapi.MaskText{Text: *text}, &out)
		if secretsapi.Missing(err) {
			return nil
		}
		if err != nil {
			logError("mask a memory text", err)
			return errNoMask
		}
		masked[i] = out.Text
	}
	for i, text := range texts {
		*text = masked[i]
	}
	return nil
}
