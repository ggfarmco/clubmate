package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/plugins/internal/secretsapi"
)

const (
	maskMark    = "\x1e"
	maskApart   = "\n" + maskMark + "\n"
	maskBytes   = 512 << 10
	maskTimeout = 15 * time.Second
)

var errNoMask = errors.New("the stored secrets could not be read to take them out of the texts, so nothing is sent")

type hider func(texts []string) ([]string, error)

func (a *app) storedSecrets(ctx context.Context) hider {
	return func(texts []string) ([]string, error) {
		out := make([]string, 0, len(texts))
		for start := 0; start < len(texts); {
			end, size := start, 0
			for end < len(texts) && (end == start || size+len(texts[end]) <= maskBytes) {
				size += len(texts[end])
				end++
			}
			masked, err := a.hideStored(ctx, texts[start:end])
			if err != nil {
				return nil, err
			}
			out = append(out, masked...)
			start = end
		}
		return out, nil
	}
}

func (a *app) hideStored(ctx context.Context, texts []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, maskTimeout)
	defer cancel()
	clean := make([]string, len(texts))
	for i, text := range texts {
		clean[i] = strings.ReplaceAll(text, maskMark, "")
	}
	var got contract.MaskedText
	err := a.host.RunCommand(ctx, cmdid.SecretsMaskText, "", contract.MaskedText{Text: strings.Join(clean, maskApart)}, &got)
	if secretsapi.Missing(err) {
		return clean, nil
	}
	masked := strings.Split(got.Text, maskApart)
	if err == nil && len(masked) != len(clean) {
		err = fmt.Errorf("%d texts came back for %d", len(masked), len(clean))
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: take the stored secrets out: %v\n", err)
		return nil, errNoMask
	}
	return masked, nil
}

func (f *feeds) sendAgain() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, one := range f.all {
		one.mu.Lock()
		one.whole = true
		one.mu.Unlock()
		one.poke()
	}
}
