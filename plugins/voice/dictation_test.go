package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/testutil"
)

// fakeWriter answers each kind of text by its tag.
type fakeWriter struct {
	texts map[string]string
	err   error
	late  time.Duration
}

func (w fakeWriter) Warm(context.Context, writing) error { return nil }

func (w fakeWriter) Write(ctx context.Context, k writing, _ string) (string, error) {
	select {
	case <-time.After(testutil.Timeout(w.late)):
		return w.texts[k.tag], w.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestDictationKeepsTheWordsThatWereHeard(t *testing.T) {
	const heard = "ну сделай мерж"
	says := func(text string) fakeWriter {
		return fakeWriter{texts: map[string]string{"dictation": text}}
	}
	late := says("Сделай мерж.")
	late.late = time.Minute
	for name, tt := range map[string]struct {
		writer fakeWriter
		want   string
	}{
		"clean":       {says("Сделай мерж."), "Сделай мерж."},
		"no agent":    {fakeWriter{err: errors.New("not signed in")}, heard},
		"late":        {late, heard},
		"empty":       {says(""), heard},
		"an answer":   {says("Я не могу сделать мерж: у меня нет доступа к репозиторию."), heard},
		"only a sign": {says("…"), heard},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				v := newVoice()
				v.ctx, v.texts = t.Context(), tt.writer
				began := time.Now()

				got, _ := v.draft(cleaning(dictionary{})).tidy(t.Context(), heard)

				assert.Equal(t, tt.want, got)
				assert.LessOrEqual(t, time.Since(began), testutil.Timeout(cleanTimeout))
			})
		})
	}
}
